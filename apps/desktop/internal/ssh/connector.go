// Package ssh implements the outbound SSH connection boundary using the Go
// SSH client. It owns authentication, OpenSSH config profile resolution,
// ProxyJump/ProxyCommand tunneling, known-host verification, keepalives,
// remote ACP exec streams, and remote PTY sessions.
package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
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
	defaultACPCommand     = "protonman --acp"
	defaultACPLaunchCmd   = `PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH" exec protonman --acp`
	maxPrivateKeyBytes    = 1 << 20
	maxLogLineBytes       = runtimepolicy.SSHMaxLogEntryBytes
)

var defaultIdentityFiles = []string{
	"~/.ssh/id_ed25519",
	"~/.ssh/id_ecdsa",
	"~/.ssh/id_rsa",
}

type Connector struct {
	knownHostsPath    string
	sshConfigPath     string
	homeDir           string
	keepAliveInterval time.Duration
	dialTimeout       time.Duration
	remoteACPCommand  string
}

type Option func(*Connector)

func WithKnownHostsPath(path string) Option {
	return func(c *Connector) { c.knownHostsPath = strings.TrimSpace(path) }
}

func WithSSHConfigPath(path string) Option {
	return func(c *Connector) { c.sshConfigPath = strings.TrimSpace(path) }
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
		remoteACPCommand:  defaultACPCommand,
	}
	for _, option := range options {
		if option != nil {
			option(connector)
		}
	}
	return connector
}

// ListConfigHosts returns concrete Host entries discovered from the user's
// OpenSSH client configuration file (typically ~/.ssh/config).
func (c *Connector) ListConfigHosts() []sshconnection.ConfigHostEntry {
	return listSSHConfigHosts(c.sshConfigFile(), c.home())
}

type preparedAuth struct {
	methods   []gossh.AuthMethod
	cleanup   func()
	label     string
	agentConn net.Conn
	agent     agent.ExtendedAgent
}

func (a *preparedAuth) close() {
	if a != nil && a.cleanup != nil {
		a.cleanup()
	}
}

type resolvedTarget struct {
	alias              string
	host               string
	port               int
	user               string
	hostKeyAddr        string
	knownHostsFiles    []string
	knownHostsNone     bool
	authMethod         sshconnection.AuthMethod
	privateKeyPath     string
	identityFiles      []string
	identitiesOnly     bool
	forwardAgent       bool
	keepAlive          bool
	keepAliveInterval  time.Duration
	dialTimeout        time.Duration
	proxyJump          []string
	proxyCommand       string
	pubkeyAuth         *bool
	passwordAuth       *bool
	kbdInteractiveAuth *bool
	displayTarget      string
}

func (t resolvedTarget) dialAddress() string {
	return net.JoinHostPort(t.host, strconv.Itoa(t.port))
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

func (c *Connector) sshConfigFile() string {
	if c.sshConfigPath != "" {
		return c.sshConfigPath
	}
	return defaultSSHConfigPath(c.home())
}

func (c *Connector) knownHostsFile() string {
	if c.knownHostsPath != "" {
		return c.knownHostsPath
	}
	return filepath.Join(c.home(), ".ssh", "known_hosts")
}

func (c *Connector) resolveProfileTarget(profile sshconnection.Profile) (resolvedTarget, error) {
	home := c.home()
	keepAliveInterval := c.keepAliveInterval
	if keepAliveInterval <= 0 {
		keepAliveInterval = defaultKeepAliveEvery
	}
	dialTimeout := c.dialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}

	if profile.AuthMethod != sshconnection.AuthConfig {
		host := strings.TrimSpace(profile.Host)
		port := profile.Port
		if port <= 0 {
			port = sshconnection.DefaultPort
		}
		user := strings.TrimSpace(profile.User)
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		return resolvedTarget{
			alias:             host,
			host:              host,
			port:              port,
			user:              user,
			hostKeyAddr:       addr,
			knownHostsFiles:   []string{c.knownHostsFile()},
			authMethod:        profile.AuthMethod,
			privateKeyPath:    profile.PrivateKeyPath,
			forwardAgent:      profile.ForwardAgent,
			keepAlive:         profile.KeepAlive,
			keepAliveInterval: keepAliveInterval,
			dialTimeout:       dialTimeout,
			displayTarget:     profile.Target(),
		}, nil
	}

	alias := strings.TrimSpace(profile.ConfigHost)
	if alias == "" {
		alias = strings.TrimSpace(profile.Host)
	}
	cfg, err := resolveSSHConfig(c.sshConfigFile(), home, alias)
	if err != nil {
		return resolvedTarget{}, err
	}
	return c.targetFromResolvedConfig(cfg, profile, true), nil
}

func (c *Connector) targetFromResolvedConfig(cfg resolvedSSHConfig, profile sshconnection.Profile, applyProfile bool) resolvedTarget {
	home := c.home()
	host := cfg.HostName
	port := cfg.Port
	if port <= 0 {
		port = sshconnection.DefaultPort
	}
	user := cfg.User
	if user == "" {
		user = currentLocalUser()
	}
	forwardAgent := cfg.ForwardAgent
	keepAlive := false
	keepAliveInterval := c.keepAliveInterval
	if keepAliveInterval <= 0 {
		keepAliveInterval = defaultKeepAliveEvery
	}
	if cfg.ServerAliveEvery > 0 {
		keepAliveInterval = cfg.ServerAliveEvery
		keepAlive = true
	}
	dialTimeout := c.dialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	if cfg.ConnectTimeout > 0 && cfg.ConnectTimeout < dialTimeout {
		dialTimeout = cfg.ConnectTimeout
	}
	if applyProfile {
		if profile.Port > 0 {
			port = profile.Port
		}
		if strings.TrimSpace(profile.User) != "" {
			user = strings.TrimSpace(profile.User)
		}
		if profile.ForwardAgent {
			forwardAgent = true
		}
		keepAlive = profile.KeepAlive || keepAlive
	}

	hostKeyHost := host
	if cfg.HostKeyAlias != "" {
		hostKeyHost = cfg.HostKeyAlias
	}
	hostKeyAddr := net.JoinHostPort(hostKeyHost, strconv.Itoa(port))

	var knownFiles []string
	knownNone := false
	if c.knownHostsPath != "" {
		knownFiles = []string{c.knownHostsPath}
	} else if cfg.UserKnownHostsNone {
		knownNone = true
	} else if len(cfg.UserKnownHosts) > 0 {
		knownFiles = cfg.UserKnownHosts
	} else {
		knownFiles = []string{
			filepath.Join(home, ".ssh", "known_hosts"),
			filepath.Join(home, ".ssh", "known_hosts2"),
		}
	}

	displayTarget := fmt.Sprintf("%s@%s", user, net.JoinHostPort(host, strconv.Itoa(port)))
	if cfg.Alias != "" && cfg.Alias != host {
		displayTarget = fmt.Sprintf("%s (%s)", cfg.Alias, displayTarget)
	}

	return resolvedTarget{
		alias:              cfg.Alias,
		host:               host,
		port:               port,
		user:               user,
		hostKeyAddr:        hostKeyAddr,
		knownHostsFiles:    knownFiles,
		knownHostsNone:     knownNone,
		authMethod:         sshconnection.AuthConfig,
		identityFiles:      cfg.IdentityFiles,
		identitiesOnly:     cfg.IdentitiesOnly,
		forwardAgent:       forwardAgent,
		keepAlive:          keepAlive,
		keepAliveInterval:  keepAliveInterval,
		dialTimeout:        dialTimeout,
		proxyJump:          cfg.ProxyJump,
		proxyCommand:       cfg.ProxyCommand,
		pubkeyAuth:         cfg.PubkeyAuth,
		passwordAuth:       cfg.PasswordAuth,
		kbdInteractiveAuth: cfg.KbdInteractiveAuth,
		displayTarget:      displayTarget,
	}
}

func (c *Connector) openAgent(ctx context.Context) (net.Conn, agent.ExtendedAgent, error) {
	socket := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
	if socket == "" {
		return nil, nil, errors.New("SSH agent is unavailable: SSH_AUTH_SOCK is not set")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, nil, fmt.Errorf("connect SSH agent: %w", err)
	}
	return conn, agent.NewClient(conn), nil
}

func (c *Connector) prepareAuth(ctx context.Context, target resolvedTarget, secrets sshservice.SSHSecrets) (preparedAuth, error) {
	var agentConn net.Conn
	var agentClient agent.ExtendedAgent
	cleanup := func() {
		if agentConn != nil {
			_ = agentConn.Close()
		}
	}
	attachAgentIfNeeded := func() {
		if agentClient != nil || !target.forwardAgent {
			return
		}
		if conn, client, err := c.openAgent(ctx); err == nil {
			agentConn = conn
			agentClient = client
		}
	}

	switch target.authMethod {
	case sshconnection.AuthKey:
		path := expandHome(target.privateKeyPath, c.home())
		signer, err := loadPrivateKeySigner(path, secrets.Passphrase)
		if err != nil {
			return preparedAuth{}, err
		}
		attachAgentIfNeeded()
		return preparedAuth{
			methods:   []gossh.AuthMethod{gossh.PublicKeys(signer)},
			cleanup:   cleanup,
			label:     "publickey",
			agentConn: agentConn,
			agent:     agentClient,
		}, nil

	case sshconnection.AuthAgent:
		conn, client, err := c.openAgent(ctx)
		if err != nil {
			return preparedAuth{}, err
		}
		agentConn = conn
		agentClient = client
		return preparedAuth{
			methods:   []gossh.AuthMethod{gossh.PublicKeysCallback(agentClient.Signers)},
			cleanup:   cleanup,
			label:     "publickey",
			agentConn: agentConn,
			agent:     agentClient,
		}, nil

	case sshconnection.AuthPassword:
		if secrets.Password == "" {
			return preparedAuth{}, errors.New("SSH password is required")
		}
		attachAgentIfNeeded()
		return preparedAuth{
			methods:   passwordAuthMethods(secrets.Password, true, true),
			cleanup:   cleanup,
			label:     "password",
			agentConn: agentConn,
			agent:     agentClient,
		}, nil

	case sshconnection.AuthConfig:
		return c.prepareConfigAuth(ctx, target, secrets)

	default:
		return preparedAuth{}, fmt.Errorf("unsupported SSH authentication method %q", target.authMethod)
	}
}

func (c *Connector) prepareConfigAuth(ctx context.Context, target resolvedTarget, secrets sshservice.SSHSecrets) (preparedAuth, error) {
	home := c.home()
	var agentConn net.Conn
	var agentClient agent.ExtendedAgent
	cleanup := func() {
		if agentConn != nil {
			_ = agentConn.Close()
		}
	}

	allowPubkey := target.pubkeyAuth == nil || *target.pubkeyAuth
	allowPassword := target.passwordAuth == nil || *target.passwordAuth
	allowKbd := target.kbdInteractiveAuth == nil || *target.kbdInteractiveAuth

	if conn, client, err := c.openAgent(ctx); err == nil {
		agentConn = conn
		agentClient = client
	}

	var methods []gossh.AuthMethod
	var labels []string
	var passphraseNeeded error
	var keyErrors []error

	if allowPubkey {
		candidateFiles := target.identityFiles
		explicitFiles := len(candidateFiles) > 0
		if !explicitFiles && !target.identitiesOnly {
			for _, rel := range defaultIdentityFiles {
				candidateFiles = append(candidateFiles, expandHome(rel, home))
			}
		}

		var fileSigners []gossh.Signer
		var allowedPubKeys map[string]struct{}
		if target.identitiesOnly && explicitFiles {
			allowedPubKeys = make(map[string]struct{}, len(candidateFiles))
		}
		for _, path := range candidateFiles {
			if allowedPubKeys != nil {
				if pubKey, ok := readPublicKeyFile(path + ".pub"); ok {
					allowedPubKeys[string(pubKey.Marshal())] = struct{}{}
				}
			}
			signer, err := loadPrivateKeySigner(path, secrets.Passphrase)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) && !explicitFiles {
					continue
				}
				var ppErr *gossh.PassphraseMissingError
				if errors.As(err, &ppErr) {
					if passphraseNeeded == nil {
						passphraseNeeded = fmt.Errorf("private key %q requires a passphrase", path)
					}
					continue
				}
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				keyErrors = append(keyErrors, err)
				continue
			}
			if allowedPubKeys != nil {
				allowedPubKeys[string(signer.PublicKey().Marshal())] = struct{}{}
			}
			fileSigners = append(fileSigners, signer)
		}

		// Combine agent signers and file signers into a single PublicKeysCallback
		// because golang.org/x/crypto/ssh tries only the first "publickey"
		// AuthMethod in ClientConfig.Auth.
		var agentSigners []gossh.Signer
		if agentClient != nil && (!target.identitiesOnly || allowedPubKeys != nil) {
			restrictToAllowed := target.identitiesOnly && allowedPubKeys != nil
			if all, err := agentClient.Signers(); err == nil {
				for _, s := range all {
					if restrictToAllowed {
						if _, ok := allowedPubKeys[string(s.PublicKey().Marshal())]; !ok {
							continue
						}
					}
					agentSigners = append(agentSigners, s)
				}
			}
		}
		if len(agentSigners) > 0 || len(fileSigners) > 0 {
			var combined []gossh.Signer
			seen := make(map[string]struct{}, len(agentSigners)+len(fileSigners))
			add := func(s gossh.Signer) {
				if s == nil {
					return
				}
				key := string(s.PublicKey().Marshal())
				if _, dup := seen[key]; dup {
					return
				}
				seen[key] = struct{}{}
				combined = append(combined, s)
			}
			for _, s := range agentSigners {
				add(s)
			}
			for _, s := range fileSigners {
				add(s)
			}
			methods = append(methods, gossh.PublicKeys(combined...))
			labels = append(labels, "publickey")
		}
	}

	if secrets.Password != "" && (allowPassword || allowKbd) {
		methods = append(methods, passwordAuthMethods(secrets.Password, allowPassword, allowKbd)...)
		labels = append(labels, "password")
	}

	if len(methods) == 0 {
		cleanup()
		if passphraseNeeded != nil {
			return preparedAuth{}, passphraseNeeded
		}
		if len(keyErrors) > 0 {
			return preparedAuth{}, keyErrors[0]
		}
		if allowPassword && secrets.Password == "" {
			return preparedAuth{}, fmt.Errorf("no usable SSH key found for %q; unlock ssh-agent, configure IdentityFile in ~/.ssh/config, or provide a password", target.alias)
		}
		return preparedAuth{}, fmt.Errorf("no usable SSH authentication method available for %q", target.alias)
	}

	return preparedAuth{
		methods:   methods,
		cleanup:   cleanup,
		label:     strings.Join(labels, "/"),
		agentConn: agentConn,
		agent:     agentClient,
	}, nil
}

func passwordAuthMethods(password string, allowPassword, allowKbd bool) []gossh.AuthMethod {
	var methods []gossh.AuthMethod
	if allowPassword {
		methods = append(methods, gossh.Password(password))
	}
	if allowKbd {
		methods = append(methods, gossh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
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
		}))
	}
	return methods
}

func loadPrivateKeySigner(path, passphrase string) (gossh.Signer, error) {
	raw, err := readPrivateKeyFile(path)
	if err != nil {
		return nil, err
	}
	var signer gossh.Signer
	if passphrase != "" {
		signer, err = gossh.ParsePrivateKeyWithPassphrase(raw, []byte(passphrase))
	} else {
		signer, err = gossh.ParsePrivateKey(raw)
	}
	if err != nil {
		return nil, fmt.Errorf("parse private key %q: %w", path, err)
	}
	return signer, nil
}

func readPublicKeyFile(path string) (gossh.PublicKey, bool) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > maxPrivateKeyBytes {
		return nil, false
	}
	pub, _, _, _, err := gossh.ParseAuthorizedKey(raw)
	if err != nil {
		return nil, false
	}
	return pub, true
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

func loadKnownHostsCallback(target resolvedTarget) (gossh.HostKeyCallback, *string, error) {
	if target.knownHostsNone {
		return nil, nil, errors.New("known_hosts verification cannot be disabled (UserKnownHostsFile none)")
	}
	existing := make([]string, 0, len(target.knownHostsFiles))
	for _, p := range target.knownHostsFiles {
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		existing = append(existing, p)
	}
	if len(existing) == 0 {
		return nil, nil, fmt.Errorf("load known_hosts: no readable known_hosts file found (checked %s)", strings.Join(target.knownHostsFiles, ", "))
	}
	knownCallback, err := knownhosts.New(existing...)
	if err != nil {
		return nil, nil, fmt.Errorf("load known_hosts %q: %w", strings.Join(existing, ", "), err)
	}
	fingerprint := new(string)
	callback := func(hostname string, remote net.Addr, key gossh.PublicKey) error {
		if err := knownCallback(hostname, remote, key); err != nil {
			return fmt.Errorf("host key verification failed for %s: %w", hostname, err)
		}
		*fingerprint = gossh.FingerprintSHA256(key)
		return nil
	}
	return callback, fingerprint, nil
}

func (c *Connector) connectionConfig(ctx context.Context, target resolvedTarget, secrets sshservice.SSHSecrets) (gossh.ClientConfig, *preparedAuth, *string, error) {
	hostKeyCallback, fingerprint, err := loadKnownHostsCallback(target)
	if err != nil {
		return gossh.ClientConfig{}, nil, nil, err
	}
	auth, err := c.prepareAuth(ctx, target, secrets)
	if err != nil {
		return gossh.ClientConfig{}, nil, nil, err
	}
	config := gossh.ClientConfig{
		User:            target.user,
		Auth:            auth.methods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         target.dialTimeout,
	}
	return config, &auth, fingerprint, nil
}

func (c *Connector) dialTarget(
	ctx context.Context,
	target resolvedTarget,
	secrets sshservice.SSHSecrets,
	parentClient *gossh.Client,
	visited map[string]struct{},
	depth int,
) (*gossh.Client, sshconnection.ConnectionStatus, *preparedAuth, []*gossh.Client, error) {
	if depth > maxProxyJumpHops {
		return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("ProxyJump depth limit (%d) exceeded", maxProxyJumpHops)
	}
	var jumpClients []*gossh.Client
	closeJumps := func() {
		for i := len(jumpClients) - 1; i >= 0; i-- {
			_ = jumpClients[i].Close()
		}
	}

	if parentClient == nil && len(target.proxyJump) > 0 {
		nextVisited := make(map[string]struct{}, len(visited)+1)
		for k, v := range visited {
			nextVisited[k] = v
		}
		nextVisited[strings.ToLower(target.alias)] = struct{}{}
		for _, hopSpec := range target.proxyJump {
			hopUser, hopHost, hopPort := parseProxyJumpSpec(hopSpec)
			if hopHost == "" {
				closeJumps()
				return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("invalid ProxyJump host %q", hopSpec)
			}
			if _, cycle := nextVisited[strings.ToLower(hopHost)]; cycle {
				closeJumps()
				return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("ProxyJump cycle detected at %q", hopHost)
			}
			hopCfg, err := resolveSSHConfig(c.sshConfigFile(), c.home(), hopHost)
			if err != nil {
				closeJumps()
				return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("resolve ProxyJump %q: %w", hopHost, err)
			}
			if hopUser != "" {
				hopCfg.User = hopUser
			}
			if hopPort > 0 {
				hopCfg.Port = hopPort
			}
			hopTarget := c.targetFromResolvedConfig(hopCfg, sshconnection.Profile{}, false)
			// Jump hops use agent/key auth only; never leak the target password to a bastion.
			hopClient, _, hopAuth, nestedJumps, err := c.dialTarget(ctx, hopTarget, sshservice.SSHSecrets{}, parentClient, nextVisited, depth+1)
			if hopAuth != nil {
				hopAuth.close()
			}
			if err != nil {
				closeJumps()
				return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("ProxyJump %q: %w", hopSpec, err)
			}
			jumpClients = append(jumpClients, nestedJumps...)
			jumpClients = append(jumpClients, hopClient)
			parentClient = hopClient
			nextVisited[strings.ToLower(hopHost)] = struct{}{}
		}
	}

	config, auth, fingerprint, err := c.connectionConfig(ctx, target, secrets)
	if err != nil {
		closeJumps()
		return nil, sshconnection.ConnectionStatus{}, nil, nil, err
	}

	address := target.dialAddress()
	started := time.Now()
	var conn net.Conn
	switch {
	case parentClient != nil:
		conn, err = dialViaSSHClient(ctx, parentClient, address, target.dialTimeout)
	case target.proxyCommand != "":
		conn, err = dialViaProxyCommand(ctx, target.proxyCommand)
	default:
		dialer := net.Dialer{Timeout: target.dialTimeout}
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		auth.close()
		closeJumps()
		return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("connect %s: %w", address, err)
	}

	deadline := time.Now().Add(target.dialTimeout)
	if existing, ok := ctx.Deadline(); ok && existing.Before(deadline) {
		deadline = existing
	}
	_ = conn.SetDeadline(deadline)
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	sshConn, chans, reqs, err := gossh.NewClientConn(conn, target.hostKeyAddr, &config)
	stopCancel()
	if err != nil {
		_ = conn.Close()
		auth.close()
		closeJumps()
		return nil, sshconnection.ConnectionStatus{}, nil, nil, fmt.Errorf("SSH handshake %s: %w", address, err)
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
	return client, status, auth, jumpClients, nil
}

func dialViaSSHClient(ctx context.Context, parent *gossh.Client, address string, timeout time.Duration) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type dialRes struct {
		conn net.Conn
		err  error
	}
	ch := make(chan dialRes, 1)
	go func() {
		conn, err := parent.Dial("tcp", address)
		ch <- dialRes{conn: conn, err: err}
	}()
	select {
	case res := <-ch:
		return res.conn, res.err
	case <-dialCtx.Done():
		go func() {
			if res := <-ch; res.conn != nil {
				_ = res.conn.Close()
			}
		}()
		return nil, dialCtx.Err()
	}
}

func dialViaProxyCommand(ctx context.Context, command string) (net.Conn, error) {
	shell := "/bin/sh"
	args := []string{"-c", command}
	if runtime.GOOS == "windows" {
		shell = "cmd"
		args = []string{"/C", command}
	}
	cmd := exec.CommandContext(ctx, shell, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("ProxyCommand stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("ProxyCommand stdout: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("ProxyCommand stderr: %w", err)
	}
	stderrLW := &limitedWriter{buf: &bytes.Buffer{}, limit: maxLogLineBytes}
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		return nil, fmt.Errorf("start ProxyCommand: %w", err)
	}
	_ = stderrW.Close()
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		defer func() { _ = stderrR.Close() }()
		_, _ = io.Copy(stderrLW, stderrR)
	}()
	return &proxyCommandConn{
		cmd:          cmd,
		stdin:        stdin,
		stdout:       stdout,
		stderr:       stderrLW,
		stderrReader: stderrR,
		stderrDone:   stderrDone,
	}, nil
}

type limitedWriter struct {
	mu    sync.Mutex
	buf   *bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	rem := w.limit - w.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = w.buf.Write(p[:rem])
		} else {
			_, _ = w.buf.Write(p)
		}
	}
	return len(p), nil
}

func (w *limitedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(w.buf.String())
}

type proxyCommandConn struct {
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	stdout       io.ReadCloser
	stderr       *limitedWriter
	stderrReader *os.File
	stderrDone   chan struct{}
	once         sync.Once
}

func (c *proxyCommandConn) Read(p []byte) (int, error) {
	n, err := c.stdout.Read(p)
	if err != nil && errors.Is(err, io.EOF) && c.stderr != nil {
		if c.stderrDone != nil {
			select {
			case <-c.stderrDone:
			case <-time.After(2 * time.Second):
			}
		}
		if msg := c.stderr.String(); msg != "" {
			return n, fmt.Errorf("ProxyCommand closed: %s", msg)
		}
	}
	return n, err
}

func (c *proxyCommandConn) Write(p []byte) (int, error) { return c.stdin.Write(p) }
func (c *proxyCommandConn) Close() error {
	c.once.Do(func() {
		_ = c.stdin.Close()
		_ = c.stdout.Close()
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
			_ = c.cmd.Wait()
		}
		if c.stderrReader != nil {
			_ = c.stderrReader.Close()
		}
		if c.stderrDone != nil {
			<-c.stderrDone
		}
	})
	return nil
}
func (c *proxyCommandConn) LocalAddr() net.Addr                { return proxyAddr("local") }
func (c *proxyCommandConn) RemoteAddr() net.Addr               { return proxyAddr("proxy-command") }
func (c *proxyCommandConn) SetDeadline(t time.Time) error      { return nil }
func (c *proxyCommandConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *proxyCommandConn) SetWriteDeadline(t time.Time) error { return nil }

type proxyAddr string

func (a proxyAddr) Network() string { return string(a) }
func (a proxyAddr) String() string  { return string(a) }

func (c *Connector) Test(ctx context.Context, profile sshconnection.Profile, secrets sshservice.SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target, err := c.resolveProfileTarget(profile)
	if err != nil {
		return sshconnection.ConnectionStatus{State: sshconnection.StateFailed, Error: err.Error()}, nil, err
	}
	client, status, auth, jumpClients, err := c.dialTarget(ctx, target, secrets, nil, nil, 0)
	if err != nil {
		return sshconnection.ConnectionStatus{State: sshconnection.StateFailed, Error: err.Error()}, nil, err
	}
	defer func() {
		_ = client.Close()
		for i := len(jumpClients) - 1; i >= 0; i-- {
			_ = jumpClients[i].Close()
		}
		auth.close()
	}()
	logs := []sshconnection.LogEntry{
		{At: time.Now().UTC(), Text: "Connected to " + target.displayTarget},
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
	target, err := c.resolveProfileTarget(profile)
	if err != nil {
		return nil, err
	}
	client, status, auth, jumpClients, err := c.dialTarget(ctx, target, secrets, nil, nil, 0)
	if err != nil {
		return nil, err
	}
	logEntry := func(text string) {
		if onLog != nil {
			redacted := sshconnection.RedactText(text, secrets.Password, secrets.Passphrase)
			onLog(sshconnection.LogEntry{At: time.Now().UTC(), Text: strutil.TruncateBytes(redacted, maxLogLineBytes, "")})
		}
	}
	logEntry("Connected to " + target.displayTarget)
	logEntry("Host key verified (" + status.HostKey + ")")
	logEntry("Authenticated with " + status.AuthMethod)

	remote := &remoteClient{
		client:            client,
		jumpClients:       jumpClients,
		profile:           profile,
		target:            target,
		status:            status,
		onLog:             onLog,
		stop:              make(chan struct{}),
		auth:              auth,
		commandString:     c.remoteACPCommand,
		keepAliveInterval: target.keepAliveInterval,
	}
	if target.forwardAgent {
		if auth != nil && auth.agent != nil {
			if err := agent.ForwardToAgent(client, auth.agent); err != nil {
				logEntry("Agent forwarding unavailable: " + err.Error())
			} else {
				remote.forwardAgentReady = true
			}
		} else {
			logEntry("Agent forwarding unavailable: SSH_AUTH_SOCK is not accessible")
		}
	}
	if target.keepAlive {
		go remote.keepAlive()
	}
	return remote, nil
}

type remoteClient struct {
	client            *gossh.Client
	jumpClients       []*gossh.Client
	profile           sshconnection.Profile
	target            resolvedTarget
	statusMu          sync.RWMutex
	status            sshconnection.ConnectionStatus
	onLog             func(sshconnection.LogEntry)
	onDisconnect      func(error)
	stop              chan struct{}
	auth              *preparedAuth
	commandString     string
	keepAliveInterval time.Duration
	forwardAgentReady bool
	once              sync.Once
}

func (r *remoteClient) SetOnDisconnect(fn func(error)) {
	r.statusMu.Lock()
	r.onDisconnect = fn
	r.statusMu.Unlock()
}

func (r *remoteClient) Status() sshconnection.ConnectionStatus {
	r.statusMu.RLock()
	defer r.statusMu.RUnlock()
	return r.status
}

func (r *remoteClient) sendKeepAlive(timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := r.client.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-r.stop:
		return nil
	case <-timer.C:
		return fmt.Errorf("keepalive timed out after %s", timeout)
	}
}

func (r *remoteClient) keepAlive() {
	interval := r.keepAliveInterval
	if interval <= 0 {
		interval = defaultKeepAliveEvery
	}
	timeout := min(max(interval, 5*time.Second), 15*time.Second)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-ticker.C:
			if err := r.sendKeepAlive(timeout); err != nil {
				r.log("SSH connection lost: " + err.Error())
				r.statusMu.Lock()
				r.status.State = sshconnection.StateDisconnected
				r.status.Error = err.Error()
				cb := r.onDisconnect
				r.statusMu.Unlock()
				_ = r.Disconnect()
				if cb != nil {
					cb(err)
				}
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
		r.statusMu.Lock()
		r.status.State = sshconnection.StateDisconnected
		r.statusMu.Unlock()
		err = r.client.Close()
		for i := len(r.jumpClients) - 1; i >= 0; i-- {
			_ = r.jumpClients[i].Close()
		}
		r.auth.close()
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
	if r.forwardAgentReady {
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
	if command == "" || command == defaultACPCommand {
		return defaultACPLaunchCmd
	}
	return command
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
	if r.forwardAgentReady {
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
		targetDir = strings.TrimSpace(r.profile.RemoteWorkspace)
	}
	remoteCommand := `exec "${SHELL:-/bin/sh}" -l`
	if targetDir != "" {
		remoteCommand = "cd " + shellSingleQuote(targetDir) + ` && exec "${SHELL:-/bin/sh}" -l`
	}
	if err := session.Start(remoteCommand); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("start remote shell: %w", err)
	}
	go drainRemoteStderr(stderr, r.log)
	return &remoteTerminal{session: session, stdin: stdin, stdout: stdout, command: "ssh " + r.target.displayTarget}, nil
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
		if errors.Is(err, io.EOF) {
			err = nil
		}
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
var _ sshservice.SSHDisconnectNotifier = (*remoteClient)(nil)
var _ sshservice.SSHConfigHostLister = (*Connector)(nil)
var _ terminalservice.TerminalProcess = (*remoteTerminal)(nil)
