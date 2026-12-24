package ssh

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
)

const (
	maxSSHConfigBytes        = 1 << 20
	maxSSHConfigIncludeDepth = 16
	maxSSHConfigFiles        = 64
	maxProxyJumpHops         = 5
)

// resolvedSSHConfig holds the effective OpenSSH client options for one target
// alias after applying Include, Host/Match precedence, and token expansion.
type resolvedSSHConfig struct {
	Alias              string
	HostName           string
	User               string
	Port               int
	IdentityFiles      []string
	IdentitiesOnly     bool
	ForwardAgent       bool
	HostKeyAlias       string
	UserKnownHosts     []string
	UserKnownHostsNone bool
	ProxyJump          []string
	ProxyCommand       string
	PubkeyAuth         *bool
	PasswordAuth       *bool
	KbdInteractiveAuth *bool
	ConnectTimeout     time.Duration
	ServerAliveEvery   time.Duration

	setHostName           bool
	setUser               bool
	setPort               bool
	setIdentitiesOnly     bool
	setForwardAgent       bool
	setHostKeyAlias       bool
	setProxyJump          bool
	setProxyCommand       bool
	setPubkeyAuth         bool
	setPasswordAuth       bool
	setKbdInteractiveAuth bool
	setConnectTimeout     bool
	setServerAliveEvery   bool
	identityNone          bool
	knownHostsSet         bool
}

type configParseState struct {
	home     string
	baseDir  string
	files    int
	seenPath map[string]int // recursion stack count for cycle detection
}

func defaultSSHConfigPath(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

func currentLocalUser() string {
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.Username) != "" {
		return strings.TrimSpace(u.Username)
	}
	return strings.TrimSpace(os.Getenv("USER"))
}

// resolveSSHConfig loads and resolves OpenSSH client configuration for alias.
// Missing config files are not an error and yield default empty options with
// HostName set to alias.
func resolveSSHConfig(configPath, home, alias string) (resolvedSSHConfig, error) {
	alias = strings.TrimSpace(alias)
	cfg := resolvedSSHConfig{
		Alias:    alias,
		HostName: alias,
	}
	if alias == "" {
		return cfg, fmt.Errorf("SSH config host alias is required")
	}
	if strings.TrimSpace(configPath) == "" {
		configPath = defaultSSHConfigPath(home)
	}
	if configPath == "" {
		return cfg, nil
	}
	state := &configParseState{
		home:     home,
		baseDir:  filepath.Dir(configPath),
		seenPath: make(map[string]int),
	}
	active := true
	if err := parseSSHConfigFile(configPath, alias, state, &active, &cfg, 0); err != nil {
		return resolvedSSHConfig{}, err
	}
	localUser := currentLocalUser()
	if cfg.HostName == "" {
		cfg.HostName = alias
	} else {
		cfg.HostName = expandSSHTokens(cfg.HostName, alias, alias, cfg.Port, cfg.User, localUser, home)
	}
	if cfg.Port <= 0 {
		cfg.Port = sshconnection.DefaultPort
	}
	if cfg.User == "" {
		cfg.User = localUser
	}
	if cfg.HostKeyAlias != "" {
		cfg.HostKeyAlias = expandSSHTokens(cfg.HostKeyAlias, alias, cfg.HostName, cfg.Port, cfg.User, localUser, home)
	}
	if len(cfg.IdentityFiles) > 0 {
		expanded := make([]string, 0, len(cfg.IdentityFiles))
		for _, raw := range cfg.IdentityFiles {
			val := expandSSHTokens(raw, alias, cfg.HostName, cfg.Port, cfg.User, localUser, home)
			val = expandHome(val, home)
			if val != "" {
				expanded = append(expanded, val)
			}
		}
		cfg.IdentityFiles = expanded
	}
	if len(cfg.UserKnownHosts) > 0 {
		expanded := make([]string, 0, len(cfg.UserKnownHosts))
		for _, raw := range cfg.UserKnownHosts {
			val := expandSSHTokens(raw, alias, cfg.HostName, cfg.Port, cfg.User, localUser, home)
			val = expandHome(val, home)
			if val != "" {
				expanded = append(expanded, val)
			}
		}
		cfg.UserKnownHosts = expanded
	}
	if cfg.ProxyCommand != "" {
		cfg.ProxyCommand = expandSSHTokens(cfg.ProxyCommand, alias, cfg.HostName, cfg.Port, cfg.User, localUser, home)
	}
	return cfg, nil
}

// listSSHConfigHosts discovers concrete (non-wildcard, non-negated) Host
// aliases from configPath and any Included files, returning each entry with
// its resolved HostName, User, and Port.
func listSSHConfigHosts(configPath, home string) []sshconnection.ConfigHostEntry {
	if strings.TrimSpace(configPath) == "" {
		configPath = defaultSSHConfigPath(home)
	}
	if configPath == "" {
		return nil
	}
	var aliases []string
	seenAlias := make(map[string]struct{})
	state := &configParseState{
		home:     home,
		baseDir:  filepath.Dir(configPath),
		seenPath: make(map[string]int),
	}
	collectSSHConfigAliases(configPath, state, 0, &aliases, seenAlias)
	if len(aliases) == 0 {
		return nil
	}
	out := make([]sshconnection.ConfigHostEntry, 0, len(aliases))
	for _, alias := range aliases {
		resolved, err := resolveSSHConfig(configPath, home, alias)
		if err != nil {
			out = append(out, sshconnection.ConfigHostEntry{Alias: alias})
			continue
		}
		out = append(out, sshconnection.ConfigHostEntry{
			Alias:    alias,
			HostName: resolved.HostName,
			User:     resolved.User,
			Port:     resolved.Port,
		})
	}
	return out
}

func readSSHConfigFile(path string) ([]byte, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("open SSH config %q: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("stat SSH config %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, nil
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxSSHConfigBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("read SSH config %q: %w", path, err)
	}
	if len(raw) > maxSSHConfigBytes {
		return nil, false, fmt.Errorf("SSH config %q exceeds %d bytes", path, maxSSHConfigBytes)
	}
	return raw, true, nil
}

func parseSSHConfigFile(path, alias string, state *configParseState, active *bool, cfg *resolvedSSHConfig, depth int) error {
	if depth > maxSSHConfigIncludeDepth || state.files >= maxSSHConfigFiles {
		return fmt.Errorf("SSH config include limit exceeded at %q", path)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	if state.seenPath[absPath] > 0 {
		return nil
	}
	raw, exists, err := readSSHConfigFile(absPath)
	if err != nil || !exists {
		return err
	}
	state.files++
	state.seenPath[absPath]++
	defer func() {
		state.seenPath[absPath]--
		if state.seenPath[absPath] == 0 {
			delete(state.seenPath, absPath)
		}
	}()

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		key, args := parseSSHConfigLine(scanner.Text())
		if key == "" {
			continue
		}
		switch key {
		case "include":
			for _, pattern := range args {
				for _, incPath := range expandSSHIncludePattern(pattern, state.baseDir, state.home) {
					if err := parseSSHConfigFile(incPath, alias, state, active, cfg, depth+1); err != nil {
						return err
					}
				}
			}
		case "host":
			*active = matchSSHHostPatterns(alias, args)
		case "match":
			*active = matchSSHCriteria(alias, cfg, args)
		default:
			if !*active {
				continue
			}
			applySSHConfigDirective(cfg, key, args)
		}
	}
	return scanner.Err()
}

func collectSSHConfigAliases(path string, state *configParseState, depth int, aliases *[]string, seen map[string]struct{}) {
	if depth > maxSSHConfigIncludeDepth || state.files >= maxSSHConfigFiles {
		return
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	if state.seenPath[absPath] > 0 {
		return
	}
	raw, exists, err := readSSHConfigFile(absPath)
	if err != nil || !exists {
		return
	}
	state.files++
	state.seenPath[absPath]++
	defer func() {
		state.seenPath[absPath]--
		if state.seenPath[absPath] == 0 {
			delete(state.seenPath, absPath)
		}
	}()

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		key, args := parseSSHConfigLine(scanner.Text())
		switch key {
		case "include":
			for _, pattern := range args {
				for _, incPath := range expandSSHIncludePattern(pattern, state.baseDir, state.home) {
					collectSSHConfigAliases(incPath, state, depth+1, aliases, seen)
				}
			}
		case "host":
			for _, pat := range args {
				if isConcreteSSHHostAlias(pat) {
					if _, dup := seen[pat]; !dup {
						seen[pat] = struct{}{}
						*aliases = append(*aliases, pat)
					}
				}
			}
		}
	}
}

func isConcreteSSHHostAlias(pattern string) bool {
	if pattern == "" || strings.HasPrefix(pattern, "!") {
		return false
	}
	if strings.ContainsAny(pattern, "*? \t\r\n") {
		return false
	}
	return true
}

func applySSHConfigDirective(cfg *resolvedSSHConfig, key string, args []string) {
	if len(args) == 0 {
		return
	}
	first := args[0]
	switch key {
	case "hostname":
		if !cfg.setHostName {
			cfg.setHostName = true
			cfg.HostName = first
		}
	case "user":
		if !cfg.setUser {
			cfg.setUser = true
			cfg.User = first
		}
	case "port":
		if !cfg.setPort {
			if port, err := strconv.Atoi(first); err == nil && port >= 1 && port <= 65535 {
				cfg.setPort = true
				cfg.Port = port
			}
		}
	case "identityfile":
		if cfg.identityNone {
			return
		}
		if strings.EqualFold(first, "none") {
			cfg.identityNone = true
			cfg.IdentityFiles = nil
			return
		}
		cfg.IdentityFiles = append(cfg.IdentityFiles, strings.Join(args, " "))
	case "identitiesonly":
		if !cfg.setIdentitiesOnly {
			if v, ok := parseSSHBool(first); ok {
				cfg.setIdentitiesOnly = true
				cfg.IdentitiesOnly = v
			}
		}
	case "forwardagent":
		if !cfg.setForwardAgent {
			if v, ok := parseSSHBool(first); ok {
				cfg.setForwardAgent = true
				cfg.ForwardAgent = v
			}
		}
	case "hostkeyalias":
		if !cfg.setHostKeyAlias {
			cfg.setHostKeyAlias = true
			if !strings.EqualFold(first, "none") {
				cfg.HostKeyAlias = first
			}
		}
	case "userknownhostsfile":
		if cfg.knownHostsSet {
			return
		}
		cfg.knownHostsSet = true
		if len(args) == 1 && strings.EqualFold(first, "none") {
			cfg.UserKnownHostsNone = true
			return
		}
		cfg.UserKnownHosts = append(cfg.UserKnownHosts, args...)
	case "proxyjump":
		if !cfg.setProxyJump {
			cfg.setProxyJump = true
			joined := strings.Join(args, ",")
			if strings.EqualFold(strings.TrimSpace(joined), "none") {
				cfg.ProxyJump = nil
				return
			}
			for _, part := range strings.Split(joined, ",") {
				if hop := strings.TrimSpace(part); hop != "" {
					cfg.ProxyJump = append(cfg.ProxyJump, hop)
				}
			}
		}
	case "proxycommand":
		if !cfg.setProxyCommand {
			cfg.setProxyCommand = true
			joined := strings.Join(args, " ")
			if strings.EqualFold(strings.TrimSpace(joined), "none") {
				cfg.ProxyCommand = ""
			} else {
				cfg.ProxyCommand = joined
			}
		}
	case "pubkeyauthentication":
		if !cfg.setPubkeyAuth {
			if v, ok := parseSSHBool(first); ok {
				cfg.setPubkeyAuth = true
				cfg.PubkeyAuth = &v
			}
		}
	case "passwordauthentication":
		if !cfg.setPasswordAuth {
			if v, ok := parseSSHBool(first); ok {
				cfg.setPasswordAuth = true
				cfg.PasswordAuth = &v
			}
		}
	case "kbdinteractiveauthentication", "challengeresponseauthentication":
		if !cfg.setKbdInteractiveAuth {
			if v, ok := parseSSHBool(first); ok {
				cfg.setKbdInteractiveAuth = true
				cfg.KbdInteractiveAuth = &v
			}
		}
	case "connecttimeout":
		if !cfg.setConnectTimeout {
			if sec, err := strconv.Atoi(first); err == nil && sec > 0 {
				cfg.setConnectTimeout = true
				cfg.ConnectTimeout = time.Duration(sec) * time.Second
			}
		}
	case "serveraliveinterval":
		if !cfg.setServerAliveEvery {
			if sec, err := strconv.Atoi(first); err == nil && sec >= 0 {
				cfg.setServerAliveEvery = true
				cfg.ServerAliveEvery = time.Duration(sec) * time.Second
			}
		}
	}
}

func parseSSHBool(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true", "on":
		return true, true
	case "no", "false", "off":
		return false, true
	default:
		return false, false
	}
}

// matchSSHCriteria evaluates conservative Match criteria so unsupported
// criteria (such as Match exec) safely evaluate to false instead of leaking
// options into unrelated Host blocks.
func matchSSHCriteria(alias string, cfg *resolvedSSHConfig, args []string) bool {
	if len(args) == 0 {
		return false
	}
	i := 0
	if strings.EqualFold(args[i], "final") {
		i++
	}
	if i >= len(args) {
		return false
	}
	for i < len(args) {
		crit := strings.ToLower(args[i])
		i++
		switch crit {
		case "all":
			continue
		case "host", "originalhost":
			if i >= len(args) {
				return false
			}
			patterns := strings.Split(args[i], ",")
			i++
			target := alias
			if crit == "host" && cfg.HostName != "" {
				target = cfg.HostName
			}
			if !matchSSHHostPatterns(target, patterns) {
				return false
			}
		case "user":
			if i >= len(args) {
				return false
			}
			patterns := strings.Split(args[i], ",")
			i++
			effectiveUser := cfg.User
			if effectiveUser == "" {
				effectiveUser = currentLocalUser()
			}
			if !matchSSHHostPatterns(effectiveUser, patterns) {
				return false
			}
		default:
			// Unsupported criterion (e.g. exec, localnetwork, tagged): fail closed to non-matching.
			return false
		}
	}
	return true
}

func matchSSHHostPatterns(host string, patterns []string) bool {
	lowerHost := strings.ToLower(host)
	matched := false
	for _, raw := range patterns {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		if strings.HasPrefix(pat, "!") {
			if matchSSHGlob(pat[1:], lowerHost) {
				return false
			}
			continue
		}
		if matchSSHGlob(pat, lowerHost) {
			matched = true
		}
	}
	return matched
}

// matchSSHGlob matches OpenSSH '*' (zero or more chars) and '?' (single char)
// patterns against s.
func matchSSHGlob(pattern, s string) bool {
	pi, si := 0, 0
	starIdx := -1
	matchIdx := 0
	for si < len(s) {
		if pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == s[si]) {
			pi++
			si++
		} else if pi < len(pattern) && pattern[pi] == '*' {
			starIdx = pi
			matchIdx = si
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func expandSSHIncludePattern(pattern, baseDir, home string) []string {
	pattern = expandHome(pattern, home)
	if !filepath.IsAbs(pattern) && baseDir != "" {
		pattern = filepath.Join(baseDir, pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}
	sort.Strings(matches)
	return matches
}

// parseSSHConfigLine splits an OpenSSH config line into lowercase directive
// keyword and argument tokens, respecting quotes, '=' separators, and '#'
// comments.
func parseSSHConfigLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	var tokens []string
	var buf strings.Builder
	inQuote := byte(0)
	tokenStarted := false
	flush := func() {
		if tokenStarted {
			tokens = append(tokens, buf.String())
			buf.Reset()
			tokenStarted = false
		}
	}
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
				continue
			}
			if ch == '\\' && i+1 < len(line) && (line[i+1] == inQuote || line[i+1] == '\\') {
				i++
				buf.WriteByte(line[i])
				continue
			}
			buf.WriteByte(ch)
			continue
		}
		if ch == '#' && !tokenStarted {
			break
		}
		if ch == '#' && len(tokens) > 0 {
			// Inline comments start only when preceded by whitespace; we handle that below.
			buf.WriteByte(ch)
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			tokenStarted = true
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			flush()
			continue
		}
		if ch == '=' && (len(tokens) == 0 && tokenStarted || len(tokens) == 1 && !tokenStarted) {
			flush()
			continue
		}
		buf.WriteByte(ch)
		tokenStarted = true
	}
	flush()
	if len(tokens) < 2 {
		return "", nil
	}
	return strings.ToLower(tokens[0]), tokens[1:]
}

func expandSSHTokens(value, origHost, hostName string, port int, remoteUser, localUser, home string) string {
	if !strings.ContainsRune(value, '%') {
		return value
	}
	if port <= 0 {
		port = sshconnection.DefaultPort
	}
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] != '%' || i+1 >= len(value) {
			b.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case '%':
			b.WriteByte('%')
		case 'n':
			b.WriteString(origHost)
		case 'h':
			b.WriteString(hostName)
		case 'p':
			b.WriteString(strconv.Itoa(port))
		case 'r':
			b.WriteString(remoteUser)
		case 'u':
			b.WriteString(localUser)
		case 'd':
			b.WriteString(home)
		default:
			b.WriteByte('%')
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// parseProxyJumpSpec parses one OpenSSH ProxyJump hop ("[user@]host[:port]").
func parseProxyJumpSpec(spec string) (user, host string, port int) {
	spec = strings.TrimSpace(spec)
	if at := strings.LastIndex(spec, "@"); at >= 0 {
		user = spec[:at]
		spec = spec[at+1:]
	}
	if strings.HasPrefix(spec, "[") {
		if closeIdx := strings.Index(spec, "]"); closeIdx > 0 {
			host = spec[1:closeIdx]
			rest := spec[closeIdx+1:]
			if strings.HasPrefix(rest, ":") {
				if p, err := strconv.Atoi(rest[1:]); err == nil && p >= 1 && p <= 65535 {
					port = p
				}
			}
			return user, host, port
		}
	}
	if strings.Count(spec, ":") == 1 {
		h, pStr, ok := strings.Cut(spec, ":")
		if ok {
			if p, err := strconv.Atoi(pStr); err == nil && p >= 1 && p <= 65535 {
				return user, h, p
			}
		}
	}
	return user, spec, 0
}
