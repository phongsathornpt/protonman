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
	if command != "protonman --acp" {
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
