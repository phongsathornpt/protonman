// Package sshconnection defines the pure SSH connection profile and status
// contracts shared by the desktop UI, application service, and outbound SSH
// adapter. Secrets are intentionally absent from persisted profiles.
package sshconnection

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/shared/secretredact"
)

const (
	DefaultPort      = 22
	ConnectTimeout   = runtimepolicy.SSHConnectTimeout
	LogEntryLimit    = runtimepolicy.SSHMaxLogEntries
	LogEntryMaxBytes = runtimepolicy.SSHMaxLogEntryBytes
	MaxProfiles      = runtimepolicy.SSHMaxProfiles
)

type AuthMethod string

const (
	AuthKey      AuthMethod = "key"
	AuthAgent    AuthMethod = "agent"
	AuthPassword AuthMethod = "password"
	AuthConfig   AuthMethod = "config"
)

func (m AuthMethod) Valid() bool {
	return m == AuthKey || m == AuthAgent || m == AuthPassword || m == AuthConfig
}

type State string

const (
	StateDisconnected State = "disconnected"
	StateConnecting   State = "connecting"
	StateConnected    State = "connected"
	StateFailed       State = "failed"
)

type Profile struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Host            string     `json:"host"`
	Port            int        `json:"port"`
	User            string     `json:"user"`
	AuthMethod      AuthMethod `json:"authMethod"`
	ConfigHost      string     `json:"configHost,omitempty"`
	PrivateKeyPath  string     `json:"privateKeyPath,omitempty"`
	RemoteWorkspace string     `json:"remoteWorkspace"`
	KeepAlive       bool       `json:"keepAlive"`
	ForwardAgent    bool       `json:"forwardAgent"`
}

// ConfigHostEntry describes one concrete Host alias discovered from the user's
// OpenSSH client configuration (typically ~/.ssh/config).
type ConfigHostEntry struct {
	Alias    string `json:"alias"`
	HostName string `json:"hostName,omitempty"`
	User     string `json:"user,omitempty"`
	Port     int    `json:"port,omitempty"`
}

type ConnectionStatus struct {
	State       State
	Latency     time.Duration
	AuthMethod  string
	HostKey     string
	ConnectedAt time.Time
	Error       string
}

type LogEntry struct {
	At   time.Time
	Text string
}

const (
	maxProfileIDBytes    = 128
	maxProfileNameRunes  = 120
	maxHostBytes         = 512
	maxUserBytes         = 256
	maxRemotePathBytes   = 4096
	maxPrivateKeyPathLen = 4096
)

// NormalizeProfile validates and canonicalizes one connection profile. The
// returned profile never contains credential material.
func NormalizeProfile(profile Profile) (Profile, error) {
	profile.ID = strings.TrimSpace(profile.ID)
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Host = strings.TrimSpace(profile.Host)
	profile.User = strings.TrimSpace(profile.User)
	profile.ConfigHost = strings.TrimSpace(profile.ConfigHost)
	profile.PrivateKeyPath = strings.TrimSpace(profile.PrivateKeyPath)
	profile.RemoteWorkspace = strings.TrimSpace(profile.RemoteWorkspace)
	if profile.ID == "" || len(profile.ID) > maxProfileIDBytes || strings.ContainsAny(profile.ID, " \t\r\n") || containsControlChar(profile.ID) {
		return Profile{}, fmt.Errorf("invalid connection id %q", profile.ID)
	}
	if profile.Name == "" || utf8.RuneCountInString(profile.Name) > maxProfileNameRunes || containsControlChar(profile.Name) {
		return Profile{}, fmt.Errorf("connection name must be 1..%d characters", maxProfileNameRunes)
	}
	if !profile.AuthMethod.Valid() {
		return Profile{}, fmt.Errorf("unsupported SSH authentication method %q", profile.AuthMethod)
	}
	if profile.AuthMethod == AuthConfig {
		if profile.ConfigHost == "" {
			profile.ConfigHost = profile.Host
		}
		if profile.ConfigHost == "" || len(profile.ConfigHost) > maxHostBytes || strings.ContainsAny(profile.ConfigHost, " \t\r\n") || containsControlChar(profile.ConfigHost) {
			return Profile{}, fmt.Errorf("invalid SSH config host %q", profile.ConfigHost)
		}
		if profile.Host == "" {
			profile.Host = profile.ConfigHost
		}
		if len(profile.Host) > maxHostBytes || strings.ContainsAny(profile.Host, " \t\r\n") || containsControlChar(profile.Host) {
			return Profile{}, fmt.Errorf("invalid SSH host %q", profile.Host)
		}
		// Keep Port == 0 for AuthConfig so ~/.ssh/config Port is not shadowed by 22.
		if profile.Port < 0 || profile.Port > 65535 {
			return Profile{}, fmt.Errorf("SSH port must be between 1 and 65535")
		}
		if len(profile.User) > maxUserBytes || strings.ContainsAny(profile.User, " \t\r\n") || containsControlChar(profile.User) {
			return Profile{}, fmt.Errorf("invalid SSH user %q", profile.User)
		}
		profile.PrivateKeyPath = ""
	} else {
		profile.ConfigHost = ""
		if profile.Host == "" || len(profile.Host) > maxHostBytes || strings.ContainsAny(profile.Host, " \t\r\n") || containsControlChar(profile.Host) {
			return Profile{}, fmt.Errorf("invalid SSH host %q", profile.Host)
		}
		if profile.Port == 0 {
			profile.Port = DefaultPort
		}
		if profile.Port < 1 || profile.Port > 65535 {
			return Profile{}, fmt.Errorf("SSH port must be between 1 and 65535")
		}
		if profile.User == "" || len(profile.User) > maxUserBytes || strings.ContainsAny(profile.User, " \t\r\n") || containsControlChar(profile.User) {
			return Profile{}, fmt.Errorf("invalid SSH user %q", profile.User)
		}
		if len(profile.PrivateKeyPath) > maxPrivateKeyPathLen || containsControlChar(profile.PrivateKeyPath) {
			return Profile{}, fmt.Errorf("private key path is invalid")
		}
		if profile.AuthMethod == AuthKey && profile.PrivateKeyPath == "" {
			return Profile{}, fmt.Errorf("private key path is required for key authentication")
		}
		if profile.AuthMethod != AuthKey {
			profile.PrivateKeyPath = ""
		}
	}
	if profile.RemoteWorkspace == "" || len(profile.RemoteWorkspace) > maxRemotePathBytes || containsControlChar(profile.RemoteWorkspace) {
		return Profile{}, fmt.Errorf("remote workspace folder is required")
	}
	if !strings.HasPrefix(profile.RemoteWorkspace, "/") {
		return Profile{}, fmt.Errorf("remote workspace folder must be an absolute path")
	}
	profile.RemoteWorkspace = path.Clean(profile.RemoteWorkspace)
	return profile, nil
}

func containsControlChar(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// NormalizeProfiles validates, deduplicates by id, and returns defensive copies.
func NormalizeProfiles(profiles []Profile) ([]Profile, error) {
	if len(profiles) > runtimepolicy.SSHMaxProfiles {
		return nil, fmt.Errorf("too many SSH connections (max %d)", runtimepolicy.SSHMaxProfiles)
	}
	seen := make(map[string]struct{}, len(profiles))
	out := make([]Profile, 0, len(profiles))
	for _, raw := range profiles {
		profile, err := NormalizeProfile(raw)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[profile.ID]; duplicate {
			return nil, fmt.Errorf("duplicate SSH connection id %q", profile.ID)
		}
		seen[profile.ID] = struct{}{}
		out = append(out, profile)
	}
	return out, nil
}

func CloneProfile(profile Profile) Profile { return profile }

func CloneProfiles(profiles []Profile) []Profile {
	if len(profiles) == 0 {
		return []Profile{}
	}
	return slices.Clone(profiles)
}

// RedactText scrubs recognized credential patterns and explicit secret values
// from connection logs before they are retained or rendered.
func RedactText(text string, secrets ...string) string {
	text = secretredact.Redact(text)
	for _, secret := range secrets {
		if strings.TrimSpace(secret) == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, secretredact.Marker)
	}
	return text
}

// TransportEqual reports whether two profiles describe the same underlying SSH
// transport and authentication parameters. Display-only changes (such as Name)
// return true so live sessions are preserved.
func TransportEqual(a, b Profile) bool {
	return a.Host == b.Host &&
		a.Port == b.Port &&
		a.User == b.User &&
		a.AuthMethod == b.AuthMethod &&
		a.ConfigHost == b.ConfigHost &&
		a.PrivateKeyPath == b.PrivateKeyPath &&
		a.KeepAlive == b.KeepAlive &&
		a.ForwardAgent == b.ForwardAgent
}

// Target formats the connection target for display and logs.
func (p Profile) Target() string {
	if p.AuthMethod == AuthConfig {
		alias := strings.TrimSpace(p.ConfigHost)
		if alias == "" {
			alias = strings.TrimSpace(p.Host)
		}
		if strings.Contains(alias, ":") && !strings.HasPrefix(alias, "[") {
			alias = "[" + alias + "]"
		}
		if p.User != "" && p.Port > 0 {
			return fmt.Sprintf("%s@%s:%d", p.User, alias, p.Port)
		}
		if p.User != "" {
			return p.User + "@" + alias
		}
		if p.Port > 0 {
			return fmt.Sprintf("%s:%d", alias, p.Port)
		}
		return alias
	}
	host := p.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	port := p.Port
	if port == 0 {
		port = DefaultPort
	}
	return fmt.Sprintf("%s@%s:%d", p.User, host, port)
}
