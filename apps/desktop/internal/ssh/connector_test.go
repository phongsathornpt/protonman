package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
)

type testSSHServer struct {
	listener    net.Listener
	config      *gossh.ServerConfig
	mu          sync.Mutex
	execCommand string
}

func startTestSSHServer(t *testing.T) (*testSSHServer, string) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := gossh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	config := &gossh.ServerConfig{
		PasswordCallback: func(meta gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			if meta.User() == "ubuntu" && string(password) == "secret" {
				return &gossh.Permissions{}, nil
			}
			return nil, os.ErrPermission
		},
		PublicKeyCallback: func(meta gossh.ConnMetadata, key gossh.PublicKey) (*gossh.Permissions, error) {
			if meta.User() == "ubuntu" {
				return &gossh.Permissions{}, nil
			}
			return nil, os.ErrPermission
		},
	}
	config.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &testSSHServer{listener: listener, config: config}
	t.Cleanup(func() { _ = listener.Close() })
	go server.acceptLoop()
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{listener.Addr().String()}, hostSigner.PublicKey())
	if err := os.WriteFile(knownHosts, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return server, knownHosts
}

func (s *testSSHServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *testSSHServer) handleConn(conn net.Conn) {
	sshConn, chans, reqs, err := gossh.NewServerConn(conn, s.config)
	if err != nil {
		_ = conn.Close()
		return
	}
	defer sshConn.Close()
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}()
	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(gossh.UnknownChannelType, "unsupported")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(channel, requests)
	}
}

func (s *testSSHServer) handleSession(channel gossh.Channel, requests <-chan *gossh.Request) {
	defer channel.Close()
	for req := range requests {
		switch req.Type {
		case "exec":
			var payload struct{ Command string }
			_ = gossh.Unmarshal(req.Payload, &payload)
			if strings.Contains(payload.Command, `exec "${SHELL:-/bin/sh}"`) {
				if req.WantReply {
					_ = req.Reply(true, nil)
				}
				_, _ = channel.Write([]byte("$ "))
				_, _ = io.Copy(io.Discard, channel)
				return
			}
			s.mu.Lock()
			s.execCommand = payload.Command
			s.mu.Unlock()
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
			_, _ = channel.Write([]byte("pong\n"))
			_, _ = channel.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{Status: 0}))
			return
		case "pty-req":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		case "window-change":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		case "shell":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
			_, _ = channel.Write([]byte("$ "))
			_, _ = io.Copy(io.Discard, channel)
			return
		default:
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}
}

func testSSHProfile(addr string, auth sshconnection.AuthMethod, keyPath string) sshconnection.Profile {
	host, portText, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portText)
	return sshconnection.Profile{
		ID: "test", Name: "test", Host: host, Port: port, User: "ubuntu",
		AuthMethod: auth, PrivateKeyPath: keyPath, RemoteWorkspace: "/srv/app",
	}
}

func TestConnectorTestConnectStreamAndTerminal(t *testing.T) {
	server, knownHosts := startTestSSHServer(t)
	connector := NewConnector(WithKnownHostsPath(knownHosts))
	profile := testSSHProfile(server.listener.Addr().String(), sshconnection.AuthPassword, "")
	secrets := sshservice.SSHSecrets{Password: "secret"}

	status, logs, err := connector.Test(context.Background(), profile, secrets)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if status.State != sshconnection.StateConnected || status.AuthMethod != "password" || !strings.HasPrefix(status.HostKey, "SHA256:") {
		t.Fatalf("test status = %#v", status)
	}
	if len(logs) < 3 || !strings.Contains(strings.Join(logLines(logs), "\n"), "Host key verified") {
		t.Fatalf("test logs = %#v", logs)
	}

	var connectLogs []sshconnection.LogEntry
	client, err := connector.Connect(context.Background(), profile, secrets, func(entry sshconnection.LogEntry) {
		connectLogs = append(connectLogs, entry)
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if client.Status().State != sshconnection.StateConnected {
		t.Fatalf("client status = %#v", client.Status())
	}

	stream, err := client.OpenACPStream(context.Background())
	if err != nil {
		t.Fatalf("OpenACPStream: %v", err)
	}
	line := make([]byte, 5)
	if _, err := io.ReadFull(stream, line); err != nil || string(line) != "pong\n" {
		t.Fatalf("stream read = %q err=%v", line, err)
	}
	server.mu.Lock()
	command := server.execCommand
	server.mu.Unlock()
	if !strings.Contains(command, "protonman --acp") {
		t.Fatalf("remote ACP command = %q", command)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}

	terminal, err := client.OpenTerminal(context.Background(), 100, 30, "")
	if err != nil {
		t.Fatalf("OpenTerminal: %v", err)
	}
	prompt := make([]byte, 2)
	if _, err := io.ReadFull(terminal, prompt); err != nil || string(prompt) != "$ " {
		t.Fatalf("terminal prompt = %q err=%v", prompt, err)
	}
	if !strings.HasPrefix(terminal.Command(), "ssh ") {
		t.Fatalf("terminal command = %q", terminal.Command())
	}
	if err := terminal.Resize(120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := terminal.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if len(connectLogs) == 0 {
		t.Fatal("connect logs are empty")
	}
}

func TestConnectorRejectsBadPasswordAndHostKeyMismatch(t *testing.T) {
	server, knownHosts := startTestSSHServer(t)
	connector := NewConnector(WithKnownHostsPath(knownHosts))
	profile := testSSHProfile(server.listener.Addr().String(), sshconnection.AuthPassword, "")
	if _, _, err := connector.Test(context.Background(), profile, sshservice.SSHSecrets{Password: "wrong"}); err == nil {
		t.Fatal("expected authentication failure")
	}

	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := gossh.NewSignerFromKey(otherPriv)
	wrongKnownHosts := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{server.listener.Addr().String()}, otherSigner.PublicKey())
	if err := os.WriteFile(wrongKnownHosts, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mismatchConnector := NewConnector(WithKnownHostsPath(wrongKnownHosts))
	if _, _, err := mismatchConnector.Test(context.Background(), profile, sshservice.SSHSecrets{Password: "secret"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "host") {
		t.Fatalf("expected host key mismatch error, got %v", err)
	}
}

func TestConnectorKeyAuthAndKeepAlive(t *testing.T) {
	server, knownHosts := startTestSSHServer(t)
	_, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := gossh.MarshalPrivateKey(clientPriv, "test")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pemEncode(block), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := testSSHProfile(server.listener.Addr().String(), sshconnection.AuthKey, keyPath)
	profile.KeepAlive = true
	connector := NewConnector(WithKnownHostsPath(knownHosts), WithKeepAliveInterval(time.Millisecond))
	client, err := connector.Connect(context.Background(), profile, sshservice.SSHSecrets{}, nil)
	if err != nil {
		t.Fatalf("Connect with key auth: %v", err)
	}
	if client.Status().AuthMethod != "publickey" {
		t.Fatalf("auth method = %q", client.Status().AuthMethod)
	}
	time.Sleep(5 * time.Millisecond)
	_ = client.Disconnect()
}

func pemEncode(block *pem.Block) []byte {
	return pem.EncodeToMemory(block)
}

func logLines(entries []sshconnection.LogEntry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Text)
	}
	return out
}

func TestReadPrivateKeyFileAndPasswordPromptValidation(t *testing.T) {
	dir := t.TempDir()
	if _, err := readPrivateKeyFile(dir); err == nil {
		t.Fatal("directory must be rejected as private key")
	}
	keyPath := filepath.Join(dir, "id_test")
	if err := os.WriteFile(keyPath, []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if _, err := readPrivateKeyFile(keyPath); err == nil || !strings.Contains(err.Error(), "permissions") {
			t.Fatalf("expected open permissions rejection, got %v", err)
		}
	}
	if err := os.Chmod(keyPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err := readPrivateKeyFile(keyPath); err != nil || string(raw) != "dummy" {
		t.Fatalf("valid 0600 key read = %q err=%v", raw, err)
	}

	if !isPasswordChallengePrompt("ubuntu@host's password:") {
		t.Fatal("standard password prompt must be accepted")
	}
	for _, blocked := range []string{"", "Verification code:", "Enter OTP password:", "MFA passcode:", "2FA token password:"} {
		if isPasswordChallengePrompt(blocked) {
			t.Fatalf("prompt %q must not be answered automatically", blocked)
		}
	}
}

func TestConnectorConnectBySSHConfigProfile(t *testing.T) {
	server, knownHosts := startTestSSHServer(t)
	host, portText, _ := net.SplitHostPort(server.listener.Addr().String())
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := gossh.MarshalPrivateKey(clientPriv, "test")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(sshDir, "id_ed25519_custom")
	if err := os.WriteFile(keyPath, pemEncode(block), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgContent := "Host dev-alias\n" +
		"  HostName " + host + "\n" +
		"  Port " + portText + "\n" +
		"  User ubuntu\n" +
		"  IdentityFile " + keyPath + "\n" +
		"  IdentitiesOnly yes\n" +
		"  UserKnownHostsFile " + knownHosts + "\n"
	cfgPath := filepath.Join(sshDir, "config")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	connector := NewConnector(WithHomeDir(home), WithSSHConfigPath(cfgPath))
	discovered := connector.ListConfigHosts()
	if len(discovered) != 1 || discovered[0].Alias != "dev-alias" || discovered[0].User != "ubuntu" {
		t.Fatalf("ListConfigHosts = %#v", discovered)
	}

	profile := sshconnection.Profile{
		ID:              "cfg-1",
		Name:            "Dev Alias",
		AuthMethod:      sshconnection.AuthConfig,
		ConfigHost:      "dev-alias",
		RemoteWorkspace: "/srv/app",
	}
	normalized, err := sshconnection.NormalizeProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	client, err := connector.Connect(context.Background(), normalized, sshservice.SSHSecrets{}, nil)
	if err != nil {
		t.Fatalf("Connect via SSH config profile: %v", err)
	}
	if client.Status().State != sshconnection.StateConnected || client.Status().AuthMethod != "publickey" {
		t.Fatalf("status = %#v", client.Status())
	}
	// Verify OpenTerminal handles empty target dir gracefully without failing on `cd ''`.
	term, err := client.OpenTerminal(context.Background(), 80, 24, "")
	if err != nil {
		t.Fatalf("OpenTerminal: %v", err)
	}
	_ = term.Close()
	_ = client.Disconnect()
}

func TestConnectorConnectBySSHConfigProxyJump(t *testing.T) {
	// Target and bastion both run inside the test process; verify multi-hop
	// ProxyJump connects through the jump host and cleans up both clients.
	bastionFwd, bastionFwdKH := startForwardingTestSSHServer(t)
	target, targetKH := startTestSSHServer(t)
	bfHost, bfPort, _ := net.SplitHostPort(bastionFwd.listener.Addr().String())
	tHost, tPort, _ := net.SplitHostPort(target.listener.Addr().String())

	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	block, _ := gossh.MarshalPrivateKey(clientPriv, "test")
	keyPath := filepath.Join(sshDir, "id_jump")
	if err := os.WriteFile(keyPath, pemEncode(block), 0o600); err != nil {
		t.Fatal(err)
	}
	combinedKH := filepath.Join(sshDir, "known_hosts")
	bfLine, _ := os.ReadFile(bastionFwdKH)
	tLine, _ := os.ReadFile(targetKH)
	if err := os.WriteFile(combinedKH, append(bfLine, tLine...), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgContent := "Host bastion\n" +
		"  HostName " + bfHost + "\n" +
		"  Port " + bfPort + "\n" +
		"  User ubuntu\n" +
		"  IdentityFile " + keyPath + "\n" +
		"  IdentitiesOnly yes\n" +
		"Host target\n" +
		"  HostName " + tHost + "\n" +
		"  Port " + tPort + "\n" +
		"  User ubuntu\n" +
		"  IdentityFile " + keyPath + "\n" +
		"  IdentitiesOnly yes\n" +
		"  ProxyJump bastion\n"
	cfgPath := filepath.Join(sshDir, "config")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	connector := NewConnector(WithHomeDir(home), WithSSHConfigPath(cfgPath))
	client, err := connector.Connect(context.Background(), sshconnection.Profile{
		ID: "jump-1", Name: "Target via Jump", AuthMethod: sshconnection.AuthConfig,
		ConfigHost: "target", RemoteWorkspace: "/srv/app",
	}, sshservice.SSHSecrets{}, nil)
	if err != nil {
		t.Fatalf("Connect via ProxyJump: %v", err)
	}
	rc := client.(*remoteClient)
	if len(rc.jumpClients) != 1 {
		t.Fatalf("jumpClients = %d, want 1", len(rc.jumpClients))
	}
	if err := client.Disconnect(); err != nil {
		t.Fatal(err)
	}
}

func startForwardingTestSSHServer(t *testing.T) (*testSSHServer, string) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := gossh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	config := &gossh.ServerConfig{
		PublicKeyCallback: func(meta gossh.ConnMetadata, key gossh.PublicKey) (*gossh.Permissions, error) {
			return &gossh.Permissions{}, nil
		},
	}
	config.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sshConn, chans, reqs, err := gossh.NewServerConn(c, config)
				if err != nil {
					_ = c.Close()
					return
				}
				defer sshConn.Close()
				go gossh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "direct-tcpip" {
						_ = newChan.Reject(gossh.UnknownChannelType, "unsupported")
						continue
					}
					var req struct {
						DestAddr string
						DestPort uint32
						OrigAddr string
						OrigPort uint32
					}
					if err := gossh.Unmarshal(newChan.ExtraData(), &req); err != nil {
						_ = newChan.Reject(gossh.ConnectionFailed, "bad payload")
						continue
					}
					dest := net.JoinHostPort(req.DestAddr, strconv.Itoa(int(req.DestPort)))
					upstream, err := net.Dial("tcp", dest)
					if err != nil {
						_ = newChan.Reject(gossh.ConnectionFailed, err.Error())
						continue
					}
					ch, chReqs, err := newChan.Accept()
					if err != nil {
						_ = upstream.Close()
						continue
					}
					go gossh.DiscardRequests(chReqs)
					go func() {
						_, _ = io.Copy(upstream, ch)
						_ = upstream.Close()
					}()
					go func() {
						_, _ = io.Copy(ch, upstream)
						_ = ch.Close()
					}()
				}
			}(conn)
		}
	}()
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{listener.Addr().String()}, hostSigner.PublicKey())
	if err := os.WriteFile(knownHosts, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &testSSHServer{listener: listener, config: config}, knownHosts
}

func TestProxyCommandStderrConcurrentReadNoRace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test")
	}
	conn, err := dialViaProxyCommand(context.Background(), "echo boom >&2; exit 1")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	buf := make([]byte, 64)
	_, readErr := conn.Read(buf)
	if readErr == nil || !strings.Contains(readErr.Error(), "boom") {
		t.Fatalf("expected stderr detail in ProxyCommand error, got %v", readErr)
	}
}

func TestPrepareConfigAuthSurfacesPassphraseWithEmptyAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket agent test")
	}
	// Start an in-process empty ssh-agent listening on a temp Unix socket.
	sockDir, err := os.MkdirTemp("", "pm-agent-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "agent.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	keyring := agent.NewKeyring()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = agent.ServeAgent(keyring, c)
			}()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sockPath)

	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := gossh.MarshalPrivateKeyWithPassphrase(priv, "comment", []byte("secret-pass"))
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(sshDir, "id_enc")
	if err := os.WriteFile(keyPath, pemEncode(block), 0o600); err != nil {
		t.Fatal(err)
	}
	connector := NewConnector(WithHomeDir(home))
	target := resolvedTarget{
		alias:          "enc-box",
		authMethod:     sshconnection.AuthConfig,
		identityFiles:  []string{keyPath},
		identitiesOnly: true,
	}
	_, err = connector.prepareConfigAuth(context.Background(), target, sshservice.SSHSecrets{})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "passphrase") {
		t.Fatalf("expected passphrase-required error with empty ssh-agent, got %v", err)
	}
}
