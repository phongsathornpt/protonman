// Package ssh implements the outbound SSH connection boundary using the Go
// SSH client. It owns authentication, known-host verification, keepalives,
// remote ACP exec streams, and remote PTY sessions.
package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

const (
	defaultDialTimeout    = runtimepolicy.SSHDialTimeout
	defaultKeepAliveEvery = runtimepolicy.SSHKeepAliveInterval
	maxPrivateKeyBytes    = 1 << 20
	maxLogLineBytes       = runtimepolicy.SSHMaxLogEntryBytes
)

type Connector struct {
	knownHostsPath    string
	homeDir           string
	keepAliveInterval time.Duration
	dialTimeout       time.Duration
	remoteACPCommand  string
}

type Option func(*Connector)

func WithKnownHostsPath(path string) Option {
	return func(c *Connector) { c.knownHostsPath = strings.TrimSpace(path) }
}

func WithHomeDir(home string) Option {
	return func(c *Connector) { c.homeDir = strings.TrimSpace(home) }
}

func WithKeepAliveInterval(interval time.Duration) Option {
	return func(c *Connector) {
		if interval > 0 {
			c.keepAliveInterval = interval
		}
	}
}

func WithRemoteACPCommand(command string) Option {
	return func(c *Connector) {
		if strings.TrimSpace(command) != "" {
			c.remoteACPCommand = strings.TrimSpace(command)
		}
	}
}

func NewConnector(options ...Option) *Connector {
	connector := &Connector{
		keepAliveInterval: defaultKeepAliveEvery,
		dialTimeout:       defaultDialTimeout,
		remoteACPCommand:  "protonman --acp",
	}
	for _, option := range options {
		if option != nil {
			option(connector)
		}
	}
	return connector
}

type preparedAuth struct {
	methods   []gossh.AuthMethod
	cleanup   func()
	label     string
	agentConn net.Conn
	agent     agent.ExtendedAgent
}

func (c *Connector) home() string {
	if c.homeDir != "" {
		return c.homeDir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return os.Getenv("HOME")
}

func (c *Connector) knownHostsFile() string {
	if c.knownHostsPath != "" {
		return c.knownHostsPath
	}
	return filepath.Join(c.home(), ".ssh", "known_hosts")
}

func (c *Connector) prepareAuth(profile sshconnection.Profile, secrets sshservice.SSHSecrets) (preparedAuth, error) {
	cleanup := func() {}
	cleanupAgent := func() {}
	var agentConn net.Conn
	var agentClient agent.ExtendedAgent
	switch profile.AuthMethod {
	case sshconnection.AuthKey:
		path := expandHome(profile.PrivateKeyPath, c.home())
		raw, err := readPrivateKeyFile(path)
		if err != nil {
			return preparedAuth{}, err
		}
		var signer gossh.Signer
		if secrets.Passphrase != "" {
			signer, err = gossh.ParsePrivateKeyWithPassphrase(raw, []byte(secrets.Passphrase))
		} else {
			signer, err = gossh.ParsePrivateKey(raw)
		}
		if err != nil {
			return preparedAuth{}, fmt.Errorf("parse private key %q: %w", path, err)
		}
		return preparedAuth{methods: []gossh.AuthMethod{gossh.PublicKeys(signer)}, cleanup: cleanup, label: "publickey"}, nil
	case sshconnection.AuthAgent:
		socket := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
		if socket == "" {
			return preparedAuth{}, errors.New("SSH agent is unavailable: SSH_AUTH_SOCK is not set")
		}
		conn, err := net.DialTimeout("unix", socket, 5*time.Second)
		if err != nil {
			return preparedAuth{}, fmt.Errorf("connect SSH agent: %w", err)
		}
		agentConn = conn
		agentClient = agent.NewClient(conn)
		cleanupAgent = func() { _ = conn.Close() }
		return preparedAuth{
			methods:   []gossh.AuthMethod{gossh.PublicKeysCallback(agentClient.Signers)},
			cleanup:   cleanupAgent,
			label:     "publickey",
			agentConn: agentConn,
			agent:     agentClient,
		}, nil
	case sshconnection.AuthPassword:
		if secrets.Password == "" {
			return preparedAuth{}, errors.New("SSH password is required")
		}
		password := secrets.Password
		keyboard := gossh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
			if len(questions) == 0 {
				return nil, nil
			}
			answers := make([]string, len(questions))
			for index, question := range questions {
				echo := index < len(echos) && echos[index]
				if echo || !isPasswordChallengePrompt(question) {
					return nil, errors.New("interactive SSH prompt requires manual input and cannot be answered with the saved password")
				}
				answers[index] = password
			}
			return answers, nil
		})
		return preparedAuth{
			methods: []gossh.AuthMethod{gossh.Password(password), keyboard},
			cleanup: cleanup,
			label:   "password",
		}, nil
	default:
		return preparedAuth{}, fmt.Errorf("unsupported SSH authentication method %q", profile.AuthMethod)
	}
}

func readPrivateKeyFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("private key %q: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("private key %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("private key %q is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("private key %q permissions %04o are too open; restrict to 0600", path, info.Mode().Perm())
	}
	if info.Size() > maxPrivateKeyBytes {
		return nil, fmt.Errorf("private key %q exceeds %d bytes", path, maxPrivateKeyBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxPrivateKeyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read private key %q: %w", path, err)
	}
	if len(raw) > maxPrivateKeyBytes {
		return nil, fmt.Errorf("private key %q exceeds %d bytes", path, maxPrivateKeyBytes)
	}
	return raw, nil
}

func isPasswordChallengePrompt(prompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	if lower == "" || !strings.Contains(lower, "password") {
		return false
	}
	for _, blocked := range []string{"otp", "one-time", "verification", "passcode", "token", "mfa", "2fa", "code", "pin"} {
		if strings.Contains(lower, blocked) {
			return false
		}
	}
	return true
}

func expandHome(path, home string) string {
	path = strings.TrimSpace(path)
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") && home != "" {
		return filepath.Join(home, path[2:])
	}
	return path
}

func (c *Connector) connectionConfig(profile sshconnection.Profile, secrets sshservice.SSHSecrets) (gossh.ClientConfig, *preparedAuth, *string, error) {
	knownHostsPath := c.knownHostsFile()
	knownCallback, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return gossh.ClientConfig{}, nil, nil, fmt.Errorf("load known_hosts %q: %w", knownHostsPath, err)
	}
	fingerprint := new(string)
	hostKeyCallback := func(hostname string, remote net.Addr, key gossh.PublicKey) error {
		if err := knownCallback(hostname, remote, key); err != nil {
			return err
		}
		*fingerprint = gossh.FingerprintSHA256(key)
		return nil
	}
	auth, err := c.prepareAuth(profile, secrets)
	if err != nil {
		return gossh.ClientConfig{}, nil, nil, err
	}
	config := gossh.ClientConfig{
		User:            profile.User,
		Auth:            auth.methods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         c.dialTimeout,
	}
	return config, &auth, fingerprint, nil
}

func (c *Connector) dialClient(ctx context.Context, profile sshconnection.Profile, secrets sshservice.SSHSecrets) (*gossh.Client, sshconnection.ConnectionStatus, *preparedAuth, error) {
	config, auth, fingerprint, err := c.connectionConfig(profile, secrets)
	if err != nil {
		return nil, sshconnection.ConnectionStatus{}, nil, err
	}
	address := net.JoinHostPort(profile.Host, strconv.Itoa(profile.Port))
	dialer := net.Dialer{Timeout: c.dialTimeout}
	started := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		if auth != nil {
			auth.cleanup()
		}
		return nil, sshconnection.ConnectionStatus{}, nil, fmt.Errorf("connect %s: %w", address, err)
	}
	deadline := time.Now().Add(c.dialTimeout)
	if existing, ok := ctx.Deadline(); ok && existing.Before(deadline) {
		deadline = existing
	}
	_ = conn.SetDeadline(deadline)
	sshConn, chans, reqs, err := gossh.NewClientConn(conn, address, &config)
	if err != nil {
		_ = conn.Close()
		if auth != nil {
			auth.cleanup()
		}
		return nil, sshconnection.ConnectionStatus{}, nil, fmt.Errorf("SSH handshake %s: %w", address, err)
	}
	_ = conn.SetDeadline(time.Time{})
	client := gossh.NewClient(sshConn, chans, reqs)
	status := sshconnection.ConnectionStatus{
		State:       sshconnection.StateConnected,
		Latency:     time.Since(started),
		AuthMethod:  auth.label,
		HostKey:     *fingerprint,
		ConnectedAt: time.Now().UTC(),
	}
	return client, status, auth, nil
}

func (c *Connector) Test(ctx context.Context, profile sshconnection.Profile, secrets sshservice.SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client, status, auth, err := c.dialClient(ctx, profile, secrets)
	if err != nil {
		return sshconnection.ConnectionStatus{State: sshconnection.StateFailed, Error: err.Error()}, nil, err
	}
	if auth != nil {
		auth.cleanup()
	}
	defer client.Close()
	logs := []sshconnection.LogEntry{
		{At: time.Now().UTC(), Text: "Connected to " + profile.Target()},
		{At: time.Now().UTC(), Text: "Host key verified (" + status.HostKey + ")"},
		{At: time.Now().UTC(), Text: "Authenticated with " + status.AuthMethod},
	}
	if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		return sshconnection.ConnectionStatus{State: sshconnection.StateFailed, Error: err.Error()}, logs, fmt.Errorf("SSH keepalive: %w", err)
	}
	return status, logs, nil
}

func (c *Connector) Connect(ctx context.Context, profile sshconnection.Profile, secrets sshservice.SSHSecrets, onLog func(sshconnection.LogEntry)) (sshservice.SSHRemoteClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client, status, auth, err := c.dialClient(ctx, profile, secrets)
	if err != nil {
		return nil, err
	}
	logEntry := func(text string) {
		if onLog != nil {
			redacted := sshconnection.RedactText(text, secrets.Password, secrets.Passphrase)
			onLog(sshconnection.LogEntry{At: time.Now().UTC(), Text: strutil.TruncateBytes(redacted, maxLogLineBytes, "")})
		}
	}
	logEntry("Connected to " + profile.Target())
	logEntry("Host key verified (" + status.HostKey + ")")
	logEntry("Authenticated with " + status.AuthMethod)

	remote := &remoteClient{
		client:            client,
		profile:           profile,
		status:            status,
		onLog:             onLog,
		stop:              make(chan struct{}),
		auth:              auth,
		commandString:     c.remoteACPCommand,
		keepAliveInterval: c.keepAliveInterval,
	}
	if auth != nil && auth.agent != nil && profile.ForwardAgent {
		if err := agent.ForwardToAgent(client, auth.agent); err != nil {
			logEntry("Agent forwarding unavailable: " + err.Error())
		}
	}
	if profile.KeepAlive {
		go remote.keepAlive()
	}
	return remote, nil
}

type remoteClient struct {
	client            *gossh.Client
	profile           sshconnection.Profile
	status            sshconnection.ConnectionStatus
	onLog             func(sshconnection.LogEntry)
	stop              chan struct{}
	auth              *preparedAuth
	commandString     string
	keepAliveInterval time.Duration
	once              sync.Once
}

func (r *remoteClient) Status() sshconnection.ConnectionStatus {
	return r.status
}

func (r *remoteClient) keepAlive() {
	interval := r.keepAliveInterval
	if interval <= 0 {
		interval = defaultKeepAliveEvery
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-ticker.C:
			if _, _, err := r.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				r.log("SSH connection lost: " + err.Error())
				return
			}
		}
	}
}

func (r *remoteClient) log(text string) {
	if r.onLog == nil {
		return
	}
	redacted := sshconnection.RedactText(text)
	r.onLog(sshconnection.LogEntry{At: time.Now().UTC(), Text: strutil.TruncateBytes(redacted, maxLogLineBytes, "")})
}

func (r *remoteClient) Disconnect() error {
	var err error
	r.once.Do(func() {
		close(r.stop)
		err = r.client.Close()
		if r.auth != nil && r.auth.cleanup != nil {
			r.auth.cleanup()
		}
	})
	return err
}

func (r *remoteClient) OpenACPStream(ctx context.Context) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := r.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open SSH session: %w", err)
	}
	command := r.command()
	if r.profile.ForwardAgent {
		_ = agent.RequestAgentForwarding(session)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open remote stdin: %w", err)
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open remote stdout: %w", err)
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open remote stderr: %w", err)
	}
	if err := session.Start(command); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("start remote ACP command %q: %w", command, err)
	}
	go drainRemoteStderr(stderr, r.log)
	stream := &acpStream{stdin: stdin, stdout: stdout, session: session}
	go func() {
		_ = session.Wait()
		_ = stream.Close()
	}()
	return stream, nil
}

func (r *remoteClient) command() string {
	command := strings.TrimSpace(r.commandString)
	if command != "" {
		return command
	}
	return "protonman --acp"
}

type acpStream struct {
	stdin   io.WriteCloser
	stdout  io.Reader
	session *gossh.Session
	once    sync.Once
}

func (s *acpStream) Read(p []byte) (int, error)  { return s.stdout.Read(p) }
func (s *acpStream) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *acpStream) Close() error {
	s.once.Do(func() {
		_ = s.stdin.Close()
		_ = s.session.Close()
	})
	return nil
}

func (r *remoteClient) OpenTerminal(ctx context.Context, cols, rows int, cwd string) (terminalservice.TerminalProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	session, err := r.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open SSH terminal session: %w", err)
	}
	modes := gossh.TerminalModes{
		gossh.ECHO:          1,
		gossh.TTY_OP_ISPEED: 14400,
		gossh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("request remote PTY: %w", err)
	}
	if r.profile.ForwardAgent {
		_ = agent.RequestAgentForwarding(session)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open terminal stdin: %w", err)
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open terminal stdout: %w", err)
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open terminal stderr: %w", err)
	}
	targetDir := strings.TrimSpace(cwd)
	if targetDir == "" {
		targetDir = r.profile.RemoteWorkspace
	}
	remoteCommand := "cd " + shellSingleQuote(targetDir) + " && exec \"${SHELL:-/bin/sh}\" -l"
	if err := session.Start(remoteCommand); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("start remote shell: %w", err)
	}
	go drainRemoteStderr(stderr, r.log)
	return &remoteTerminal{session: session, stdin: stdin, stdout: stdout, command: "ssh " + r.profile.Target()}, nil
}

type remoteTerminal struct {
	session *gossh.Session
	stdin   io.WriteCloser
	stdout  io.Reader
	command string
	once    sync.Once
}

func (t *remoteTerminal) Read(p []byte) (int, error)  { return t.stdout.Read(p) }
func (t *remoteTerminal) Write(p []byte) (int, error) { return t.stdin.Write(p) }
func (t *remoteTerminal) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return t.session.WindowChange(rows, cols)
}
func (t *remoteTerminal) Kill() error {
	var err error
	t.once.Do(func() {
		_ = t.session.Signal(gossh.SIGTERM)
		_ = t.stdin.Close()
		err = t.session.Close()
	})
	return err
}
func (t *remoteTerminal) Close() error {
	var err error
	t.once.Do(func() {
		_ = t.stdin.Close()
		err = t.session.Close()
	})
	return err
}
func (t *remoteTerminal) Wait() (int, error) {
	err := t.session.Wait()
	if err == nil {
		return 0, nil
	}
	var exitErr *gossh.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitStatus(), nil
	}
	return -1, err
}
func (t *remoteTerminal) Command() string { return t.command }

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func drainRemoteStderr(reader io.Reader, log func(string)) {
	buf := make([]byte, 4096)
	var partial string
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			partial += string(buf[:n])
			for {
				index := strings.IndexAny(partial, "\r\n")
				if index < 0 {
					break
				}
				line := strings.TrimSpace(partial[:index])
				if line != "" {
					log(line)
				}
				partial = partial[index+1:]
			}
			if len(partial) > maxLogLineBytes {
				cut := len(partial) - maxLogLineBytes
				for cut < len(partial) && !utf8.RuneStart(partial[cut]) {
					cut++
				}
				partial = partial[cut:]
			}
		}
		if err != nil {
			if partial = strings.TrimSpace(partial); partial != "" {
				log(partial)
			}
			return
		}
	}
}

var _ sshservice.SSHConnector = (*Connector)(nil)
var _ sshservice.SSHRemoteClient = (*remoteClient)(nil)
var _ terminalservice.TerminalProcess = (*remoteTerminal)(nil)
