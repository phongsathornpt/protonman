package ssh

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestSSHConfigResolveIncludeWildcardsAndTokens(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	confDir := filepath.Join(sshDir, "conf.d")
	if err := os.MkdirAll(confDir, 0o700); err != nil {
		t.Fatal(err)
	}
	extra := `
Host prod-*
    User deploy
    Port 2222
    IdentityFile ~/.ssh/prod_%h
    IdentitiesOnly yes
    ForwardAgent yes
    ProxyJump bastion1,bastion2
    ServerAliveInterval 15
    ConnectTimeout 7
    HostKeyAlias prod-key-alias
    UserKnownHostsFile ~/.ssh/known_hosts_prod

Match exec "echo unsafe"
    Port 9999

Host prod-web
    HostName 10.20.30.40
    Port 3333
`
	if err := os.WriteFile(filepath.Join(confDir, "10-prod.conf"), []byte(extra), 0o600); err != nil {
		t.Fatal(err)
	}
	mainCfg := `
Include conf.d/*.conf

Host bastion1
    HostName jump.example.com
    User jumpuser

Host !prod-secret prod-*
    User fallback

Host *
    User defaultuser
    Port 2200
`
	cfgPath := filepath.Join(sshDir, "config")
	if err := os.WriteFile(cfgPath, []byte(mainCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	resolved, err := resolveSSHConfig(cfgPath, home, "prod-web")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.HostName != "10.20.30.40" {
		t.Fatalf("HostName = %q", resolved.HostName)
	}
	// First match wins: prod-* in 10-prod.conf sets User=deploy and Port=2222 before prod-web and Host *.
	if resolved.User != "deploy" || resolved.Port != 2222 {
		t.Fatalf("User/Port = %q/%d, want deploy/2222", resolved.User, resolved.Port)
	}
	if !resolved.IdentitiesOnly || !resolved.ForwardAgent {
		t.Fatalf("IdentitiesOnly=%v ForwardAgent=%v", resolved.IdentitiesOnly, resolved.ForwardAgent)
	}
	wantKey := filepath.Join(home, ".ssh", "prod_10.20.30.40")
	if !reflect.DeepEqual(resolved.IdentityFiles, []string{wantKey}) {
		t.Fatalf("IdentityFiles = %#v, want [%q]", resolved.IdentityFiles, wantKey)
	}
	if !reflect.DeepEqual(resolved.ProxyJump, []string{"bastion1", "bastion2"}) {
		t.Fatalf("ProxyJump = %#v", resolved.ProxyJump)
	}
	if resolved.HostKeyAlias != "prod-key-alias" {
		t.Fatalf("HostKeyAlias = %q", resolved.HostKeyAlias)
	}
	if resolved.ServerAliveEvery != 15*time.Second || resolved.ConnectTimeout != 7*time.Second {
		t.Fatalf("intervals = %v / %v", resolved.ServerAliveEvery, resolved.ConnectTimeout)
	}
	wantKH := filepath.Join(home, ".ssh", "known_hosts_prod")
	if !reflect.DeepEqual(resolved.UserKnownHosts, []string{wantKH}) {
		t.Fatalf("UserKnownHosts = %#v", resolved.UserKnownHosts)
	}

	hosts := listSSHConfigHosts(cfgPath, home)
	var aliases []string
	for _, h := range hosts {
		aliases = append(aliases, h.Alias)
	}
	if !reflect.DeepEqual(aliases, []string{"prod-web", "bastion1"}) {
		t.Fatalf("aliases = %#v, want [prod-web bastion1]", aliases)
	}
}

func TestSSHConfigIncludeCycleTerminates(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(sshDir, "config")
	bPath := filepath.Join(sshDir, "b.conf")
	_ = os.WriteFile(aPath, []byte("Include b.conf\nHost app\n  HostName 127.0.0.1\n"), 0o600)
	_ = os.WriteFile(bPath, []byte("Include config\n"), 0o600)

	resolved, err := resolveSSHConfig(aPath, home, "app")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.HostName != "127.0.0.1" {
		t.Fatalf("HostName = %q", resolved.HostName)
	}
}

func TestSSHConfigMatchBoundaryPreventsLeak(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(sshDir, "config")
	content := `
Host mybox
    HostName 10.0.0.1
Match host otherbox
    Port 9999
    User wrong
`
	_ = os.WriteFile(cfgPath, []byte(content), 0o600)
	resolved, err := resolveSSHConfig(cfgPath, home, "mybox")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Port != 22 || resolved.User == "wrong" {
		t.Fatalf("Match block leaked into previous Host block: %#v", resolved)
	}
}

func TestParseProxyJumpSpec(t *testing.T) {
	for _, tc := range []struct {
		spec     string
		wantUser string
		wantHost string
		wantPort int
	}{
		{"bastion", "", "bastion", 0},
		{"alice@bastion.internal:2222", "alice", "bastion.internal", 2222},
		{"alice@[::1]:2200", "alice", "::1", 2200},
		{"[::1]", "", "::1", 0},
	} {
		u, h, p := parseProxyJumpSpec(tc.spec)
		if u != tc.wantUser || h != tc.wantHost || p != tc.wantPort {
			t.Errorf("parseProxyJumpSpec(%q) = (%q,%q,%d), want (%q,%q,%d)", tc.spec, u, h, p, tc.wantUser, tc.wantHost, tc.wantPort)
		}
	}
}

func TestSSHConfigSpacedEqualsSeparator(t *testing.T) {
	key, args := parseSSHConfigLine("Host = spaced-alias")
	if key != "host" || !reflect.DeepEqual(args, []string{"spaced-alias"}) {
		t.Fatalf("parseSSHConfigLine = (%q, %#v)", key, args)
	}
	key, args = parseSSHConfigLine("Port = 2222")
	if key != "port" || !reflect.DeepEqual(args, []string{"2222"}) {
		t.Fatalf("parseSSHConfigLine = (%q, %#v)", key, args)
	}
}
