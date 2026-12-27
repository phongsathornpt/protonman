//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
)

const (
	AntigravityAgentID = "antigravity"
	ClaudeAgentID      = "claude"
	CodexAgentID       = "codex"
)

// CLIAgentSnapshot is the immutable projection of one local ACP agent (builtin
// Protonman, built-in third-party CLI agent, or custom ACP agent) for UI views.
type CLIAgentSnapshot struct {
	ID                  string
	DisplayName         string
	Kind                string // "builtin" | "cli"
	Transport           string // "builtin" | "native" | "adapter" | "custom"
	Command             string
	Args                []string
	Env                 []string
	ResolvedPath        string
	Installed           bool
	InstallCmd          string
	Enabled             bool
	AutoStart           bool
	Custom              bool
	PreferredAuthMethod string
	State               string // "connected" | "idle" | "starting" | "auth_required" | "missing" | "failed"
	Status              string
	Error               string
	Version             string
	ProtocolVersion     int
	AuthState           string
	AuthAccounts        []ACPAuthAccount
	AuthMethods         []ACPAuthMethod
	AuthStatusSupported bool
	LogoutSupported     bool
	AuthBusy            bool
	AuthProgress        string
	AuthError           string
	PendingAuth         bool
	Features            acpAgentFeatures
}

type cliAgentRuntime struct {
	profile         ACPAgentProfile
	resolvedPath    string
	installed       bool
	state           string
	status          string
	errText         string
	version         string
	protocolVersion int
	authState       string
	authAccounts    []ACPAuthAccount
	authBusy        bool
	authProgress    string
	authError       string
	authSeq         uint64
	pendingAuth     bool
	gen             uint64
	cancel          context.CancelFunc
}

func resetCLIAgentAuthLocked(rt *cliAgentRuntime) {
	if rt == nil {
		return
	}
	rt.authState = ""
	rt.authAccounts = nil
	rt.authBusy = false
	rt.authProgress = ""
	rt.authError = ""
	rt.pendingAuth = false
	rt.authSeq++
}

func builtInCLIAgentCatalog() []ACPAgentProfile {
	return []ACPAgentProfile{
		DefaultACPAgentProfile(),
		{
			ID:          AntigravityAgentID,
			DisplayName: "Antigravity",
			Kind:        "cli",
			Transport:   "native",
			Command:     "agy",
			Args:        []string{"acp"},
			Enabled:     false,
			AutoStart:   false,
		},
		{
			ID:          ClaudeAgentID,
			DisplayName: "Claude Code",
			Kind:        "cli",
			Transport:   "adapter",
			Command:     "claude-agent-acp",
			Args:        []string{},
			InstallCmd:  "npm install -g @agentclientprotocol/claude-agent-acp",
			Enabled:     false,
			AutoStart:   false,
		},
		{
			ID:          CodexAgentID,
			DisplayName: "Codex",
			Kind:        "cli",
			Transport:   "native",
			Command:     "codex",
			Args:        []string{"app-server", "--listen", "stdio://"},
			InstallCmd:  "npm install -g @openai/codex",
			Enabled:     false,
			AutoStart:   false,
		},
	}
}

func usesNativeCodexAppServer(profile ACPAgentProfile) bool {
	if normalizeAgentID(profile.ID) != CodexAgentID {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.TrimSpace(profile.Command)))
	if base == "codex-acp" {
		return false
	}
	return profile.Transport == "native" || (base == "codex" && slices.Contains(profile.Args, "app-server"))
}

func isProtonmanAgent(agentID string) bool {
	id := strings.TrimSpace(agentID)
	return id == "" || id == ProtonmanAgentID || isSSHAgent(id)
}

func isCLIAgent(agentID string) bool {
	id := strings.TrimSpace(agentID)
	return id != "" && id != ProtonmanAgentID && !isSSHAgent(id)
}

func normalizeAgentID(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func isValidCLIAgentID(id string) bool {
	if id == "" || len(id) > 64 || strings.HasPrefix(id, sshAgentPrefix) {
		return false
	}
	for _, r := range id {
		isLetter := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'
		if !isLetter && !isDigit && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func resolveCLIAgentExecutable(command string) (string, bool) {
	command = strings.TrimSpace(command)
	if command == "" || strings.ContainsRune(command, 0) {
		return "", false
	}
	if filepath.IsAbs(command) || strings.ContainsRune(command, os.PathSeparator) {
		found, err := exec.LookPath(command)
		if err == nil || errors.Is(err, exec.ErrDot) {
			return found, true
		}
		return "", false
	}
	base := filepath.Base(command)
	if base != command || base == "." || base == ".." || strings.ContainsAny(command, `/\`) {
		return "", false
	}
	if found, err := exec.LookPath(base); err == nil {
		return found, true
	}
	home, _ := os.UserHomeDir()
	for _, dir := range candidateAgentBinDirs(home) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Name() != base {
				continue
			}
			full := filepath.Join(dir, entry.Name())
			info, statErr := os.Stat(full)
			if statErr == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				return full, true
			}
		}
	}
	return "", false
}

func candidateAgentBinDirs(home string) []string {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if strings.TrimSpace(home) == "" {
		return dirs
	}
	dirs = append([]string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".volta", "bin"),
		filepath.Join(home, ".local", "share", "pnpm"),
	}, dirs...)
	nvmDir := filepath.Join(home, ".nvm", "versions", "node")
	if entries, err := os.ReadDir(nvmDir); err == nil {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		for _, name := range names {
			dirs = append(dirs, filepath.Join(nvmDir, name, "bin"))
		}
	}
	return dirs
}

func (c *controller) ensureCLIAgentsLocked() {
	if c.cliAgents == nil {
		c.cliAgents = make(map[string]*cliAgentRuntime)
	}
	if len(c.cliAgentOrder) == 0 {
		for _, preset := range builtInCLIAgentCatalog() {
			rt := newCLIAgentRuntime(preset)
			c.cliAgents[preset.ID] = rt
			c.cliAgentOrder = append(c.cliAgentOrder, preset.ID)
		}
	}
	if strings.TrimSpace(c.selectedAgentID) == "" {
		c.selectedAgentID = ProtonmanAgentID
	}
}

func newCLIAgentRuntime(profile ACPAgentProfile) *cliAgentRuntime {
	resolved, installed := resolveCLIAgentExecutable(profile.Command)
	state := "idle"
	status := "Ready"
	if profile.ID == ProtonmanAgentID {
		state = "starting"
		status = "Starting Protonman…"
	} else if !installed {
		state = "missing"
		status = "Not installed"
	}
	return &cliAgentRuntime{
		profile:      CloneACPAgentProfile(profile),
		resolvedPath: resolved,
		installed:    installed,
		state:        state,
		status:       status,
	}
}

func (c *controller) applyAgentConfigsLocked(configs []preferences.ACPAgentConfig) {
	c.ensureCLIAgentsLocked()
	defaults := make(map[string]ACPAgentProfile)
	for _, p := range builtInCLIAgentCatalog() {
		defaults[p.ID] = p
	}
	for _, cfg := range configs {
		id := normalizeAgentID(cfg.ID)
		if !isValidCLIAgentID(id) {
			continue
		}
		if rt, exists := c.cliAgents[id]; exists {
			if id == ProtonmanAgentID {
				// Built-in Protonman stays enabled & auto-started; only preserve preferred auth.
				rt.profile.PreferredAuthMethod = strings.TrimSpace(cfg.PreferredAuthMethod)
				continue
			}
			rt.profile.Enabled = cfg.Enabled
			rt.profile.AutoStart = cfg.AutoStart
			rt.profile.PreferredAuthMethod = strings.TrimSpace(cfg.PreferredAuthMethod)
			if cmd := strings.TrimSpace(cfg.Command); cmd != "" {
				rt.profile.Command = cmd
			}
			if cfg.Args != nil {
				rt.profile.Args = slices.Clone(cfg.Args)
			}
			if cfg.Env != nil {
				rt.profile.Env = slices.Clone(cfg.Env)
			}
			if name := strings.TrimSpace(cfg.DisplayName); name != "" && rt.profile.Custom {
				rt.profile.DisplayName = name
			}
			if id == CodexAgentID {
				base := strings.ToLower(filepath.Base(strings.TrimSpace(rt.profile.Command)))
				if base == "codex-acp" {
					rt.profile.Transport = "adapter"
				} else if base == "codex" && slices.Contains(rt.profile.Args, "app-server") {
					rt.profile.Transport = "native"
				}
			}
			rt.resolvedPath, rt.installed = resolveCLIAgentExecutable(rt.profile.Command)
			if !rt.installed {
				rt.state = "missing"
				rt.status = "Not installed"
			} else if rt.state == "missing" {
				rt.state = "idle"
				rt.status = "Ready"
			}
			continue
		}
		if cfg.Command == "" {
			continue
		}
		name := strings.TrimSpace(cfg.DisplayName)
		if name == "" {
			name = id
		}
		profile := ACPAgentProfile{
			ID:                  id,
			DisplayName:         name,
			Kind:                "cli",
			Transport:           "custom",
			Command:             strings.TrimSpace(cfg.Command),
			Args:                slices.Clone(cfg.Args),
			Env:                 slices.Clone(cfg.Env),
			Enabled:             cfg.Enabled,
			AutoStart:           cfg.AutoStart,
			PreferredAuthMethod: strings.TrimSpace(cfg.PreferredAuthMethod),
			Custom:              true,
		}
		if _, isBuiltin := defaults[id]; isBuiltin {
			profile.Custom = false
		}
		c.cliAgents[id] = newCLIAgentRuntime(profile)
		c.cliAgentOrder = append(c.cliAgentOrder, id)
	}
}

func (c *controller) applyEnvACPAgentsLocked() {
	raw := strings.TrimSpace(os.Getenv("PROTONMAN_ACP_AGENTS_JSON"))
	if raw == "" {
		return
	}
	var rawItems []struct {
		preferences.ACPAgentConfig
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(raw), &rawItems); err != nil {
		log.Printf("desktop controller: ignoring invalid PROTONMAN_ACP_AGENTS_JSON: %v", err)
		return
	}
	items := make([]preferences.ACPAgentConfig, 0, len(rawItems))
	for _, entry := range rawItems {
		cfg := entry.ACPAgentConfig
		if entry.Enabled != nil {
			cfg.Enabled = *entry.Enabled
		} else {
			cfg.Enabled = true
		}
		items = append(items, cfg)
	}
	c.applyAgentConfigsLocked(items)
}

func (c *controller) exportAgentConfigsLocked() []preferences.ACPAgentConfig {
	out := make([]preferences.ACPAgentConfig, 0, len(c.cliAgentOrder))
	for _, id := range c.cliAgentOrder {
		rt := c.cliAgents[id]
		if rt == nil {
			continue
		}
		p := rt.profile
		if id == ProtonmanAgentID && p.PreferredAuthMethod == "" {
			continue
		}
		out = append(out, preferences.ACPAgentConfig{
			ID:                  p.ID,
			DisplayName:         p.DisplayName,
			Command:             p.Command,
			Args:                slices.Clone(p.Args),
			Env:                 slices.Clone(p.Env),
			Enabled:             p.Enabled,
			AutoStart:           p.AutoStart,
			PreferredAuthMethod: p.PreferredAuthMethod,
			Custom:              p.Custom,
		})
	}
	return out
}

func (c *controller) persistAgentsLocked() {
	if c.preferences == nil {
		return
	}
	configs := c.exportAgentConfigsLocked()
	c.persistPreference(func(ctx context.Context) error {
		return c.preferences.SetACPAgents(ctx, configs)
	})
}

func (c *controller) cliAgentSnapshotsLocked() []CLIAgentSnapshot {
	c.ensureCLIAgentsLocked()
	out := make([]CLIAgentSnapshot, 0, len(c.cliAgentOrder))
	for _, id := range c.cliAgentOrder {
		rt := c.cliAgents[id]
		if rt == nil {
			continue
		}
		snap := CLIAgentSnapshot{
			ID:                  rt.profile.ID,
			DisplayName:         rt.profile.DisplayName,
			Kind:                rt.profile.Kind,
			Transport:           rt.profile.Transport,
			Command:             rt.profile.Command,
			Args:                slices.Clone(rt.profile.Args),
			Env:                 slices.Clone(rt.profile.Env),
			ResolvedPath:        rt.resolvedPath,
			Installed:           rt.installed,
			InstallCmd:          rt.profile.InstallCmd,
			Enabled:             rt.profile.Enabled,
			AutoStart:           rt.profile.AutoStart,
			Custom:              rt.profile.Custom,
			PreferredAuthMethod: rt.profile.PreferredAuthMethod,
			State:               rt.state,
			Status:              rt.status,
			Error:               rt.errText,
			Version:             rt.version,
			ProtocolVersion:     rt.protocolVersion,
			AuthState:           rt.authState,
			AuthAccounts:        append([]ACPAuthAccount(nil), rt.authAccounts...),
			AuthBusy:            rt.authBusy,
			AuthProgress:        rt.authProgress,
			AuthError:           rt.authError,
			PendingAuth:         rt.pendingAuth,
		}
		if id == ProtonmanAgentID {
			features := c.features
			snap.Features = features
			snap.AuthMethods = cloneACPAuthMethods(features.AuthMethods)
			snap.AuthStatusSupported = features.SupportsAuthStatus
			snap.LogoutSupported = features.SupportsLogout
			snap.AuthState = c.authState
			snap.AuthAccounts = append([]ACPAuthAccount(nil), c.authAccounts...)
			snap.AuthBusy = c.authBusy
			snap.AuthProgress = c.authProgress
			snap.AuthError = c.authError
			switch c.connection {
			case ConnectionConnected:
				snap.State = "connected"
				snap.Status = c.status
			case ConnectionConnecting:
				snap.State = "starting"
				snap.Status = c.status
			default:
				snap.State = "failed"
				snap.Status = c.status
			}
			snap.Installed = true
			snap.ResolvedPath = rt.profile.Command
		} else {
			features := c.featuresForAgentLocked(id)
			snap.Features = features
			snap.AuthMethods = cloneACPAuthMethods(features.AuthMethods)
			snap.AuthStatusSupported = features.SupportsAuthStatus
			snap.LogoutSupported = features.SupportsLogout
		}
		out = append(out, snap)
	}
	return out
}

func (c *controller) startAutoStartCLIAgents() {
	c.mu.RLock()
	var ids []string
	for _, id := range c.cliAgentOrder {
		if id == ProtonmanAgentID {
			continue
		}
		if rt := c.cliAgents[id]; rt != nil && rt.profile.Enabled && rt.profile.AutoStart && rt.installed {
			ids = append(ids, id)
		}
	}
	c.mu.RUnlock()
	for _, id := range ids {
		_ = c.ConnectAgent(id)
	}
}

func (c *controller) SetSelectedAgent(agentID string) {
	id := normalizeAgentID(agentID)
	if id == "" {
		id = ProtonmanAgentID
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, ok := c.cliAgents[id]
	if !ok || (id != ProtonmanAgentID && !rt.profile.Enabled) {
		c.mu.Unlock()
		return
	}
	c.selectedAgentID = id
	shouldConnect := id != ProtonmanAgentID && rt.installed && rt.state == "idle" && c.clientForAgentLocked(id) == nil
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	if shouldConnect {
		_ = c.ConnectAgent(id)
	}
}

func (c *controller) SetAgentEnabled(agentID string, enabled bool) error {
	id := normalizeAgentID(agentID)
	if id == ProtonmanAgentID {
		return errors.New("Protonman built-in agent cannot be disabled")
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, ok := c.cliAgents[id]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("unknown agent %q", agentID)
	}
	rt.profile.Enabled = enabled
	var cancel context.CancelFunc
	var staleClient agentTransport
	if !enabled {
		cancel = rt.cancel
		rt.cancel = nil
		rt.gen++
		staleClient = c.clientForAgentLocked(id)
		rt.pendingAuth = false
		rt.errText = ""
		if rt.installed {
			rt.state = "idle"
			rt.status = "Ready"
		} else {
			rt.state = "missing"
			rt.status = "Not installed"
		}
		if c.selectedAgentID == id {
			c.selectedAgentID = ProtonmanAgentID
		}
	}
	c.persistAgentsLocked()
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if staleClient != nil {
		_ = staleClient.Close()
	}
	c.notify()
	return nil
}

func (c *controller) RecheckAgents() {
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	for _, id := range c.cliAgentOrder {
		if id == ProtonmanAgentID {
			continue
		}
		rt := c.cliAgents[id]
		if rt == nil {
			continue
		}
		rt.resolvedPath, rt.installed = resolveCLIAgentExecutable(rt.profile.Command)
		if !rt.installed && c.clientForAgentLocked(id) == nil {
			rt.state = "missing"
			rt.status = "Not installed"
		} else if rt.installed && rt.state == "missing" {
			rt.state = "idle"
			rt.status = "Ready"
			rt.errText = ""
		}
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) ConnectAgent(agentID string) error {
	id := normalizeAgentID(agentID)
	if id == "" || id == ProtonmanAgentID {
		return nil
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, ok := c.cliAgents[id]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("unknown agent %q", agentID)
	}
	if !rt.profile.Enabled {
		c.mu.Unlock()
		return fmt.Errorf("enable %s before connecting", rt.profile.DisplayName)
	}
	rt.resolvedPath, rt.installed = resolveCLIAgentExecutable(rt.profile.Command)
	if !rt.installed {
		rt.state = "missing"
		rt.status = "Not installed"
		rt.errText = fmt.Sprintf("Executable %q not found", rt.profile.Command)
		c.revision++
		c.snapshotCache = SnapshotCache{}
		c.mu.Unlock()
		c.notify()
		return errors.New(rt.errText)
	}
	if c.clientForAgentLocked(id) != nil || rt.cancel != nil {
		c.mu.Unlock()
		return nil
	}
	rt.gen++
	gen := rt.gen
	agentCtx, cancel := context.WithCancel(c.context())
	rt.cancel = cancel
	rt.state = "starting"
	rt.status = "Starting " + rt.profile.DisplayName + "…"
	rt.errText = ""
	profile := CloneACPAgentProfile(rt.profile)
	profile.Command = rt.resolvedPath
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		c.superviseCLIAgent(agentCtx, id, gen, profile)
	})
	return nil
}

func (c *controller) DisconnectAgent(agentID string) error {
	id := normalizeAgentID(agentID)
	if id == ProtonmanAgentID {
		return errors.New("Protonman built-in agent cannot be disconnected")
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, ok := c.cliAgents[id]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("unknown agent %q", agentID)
	}
	cancel := rt.cancel
	rt.cancel = nil
	rt.gen++
	client := c.clientForAgentLocked(id)
	resetCLIAgentAuthLocked(rt)
	if rt.installed {
		rt.state = "idle"
		rt.status = "Ready"
	} else {
		rt.state = "missing"
		rt.status = "Not installed"
	}
	rt.errText = ""
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if client != nil {
		_ = client.Close()
	}
	c.notify()
	return nil
}

func (c *controller) SaveAgentConfig(cfg preferences.ACPAgentConfig) error {
	id := normalizeAgentID(cfg.ID)
	if !isValidCLIAgentID(id) {
		return fmt.Errorf("invalid agent id %q", cfg.ID)
	}
	if id != ProtonmanAgentID && strings.TrimSpace(cfg.Command) == "" {
		return errors.New("command is required")
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, exists := c.cliAgents[id]
	restart := false
	var prevCancel context.CancelFunc
	var prevClient agentTransport
	if !exists {
		name := strings.TrimSpace(cfg.DisplayName)
		if name == "" {
			name = id
		}
		profile := ACPAgentProfile{
			ID:                  id,
			DisplayName:         name,
			Kind:                "cli",
			Transport:           "custom",
			Command:             strings.TrimSpace(cfg.Command),
			Args:                slices.Clone(cfg.Args),
			Env:                 slices.Clone(cfg.Env),
			Enabled:             cfg.Enabled,
			AutoStart:           cfg.AutoStart,
			PreferredAuthMethod: strings.TrimSpace(cfg.PreferredAuthMethod),
			Custom:              true,
		}
		rt = newCLIAgentRuntime(profile)
		c.cliAgents[id] = rt
		c.cliAgentOrder = append(c.cliAgentOrder, id)
	} else {
		oldCmd := rt.profile.Command
		oldArgs := slices.Clone(rt.profile.Args)
		oldEnv := slices.Clone(rt.profile.Env)
		if id != ProtonmanAgentID {
			rt.profile.Command = strings.TrimSpace(cfg.Command)
			rt.profile.Args = slices.Clone(cfg.Args)
			rt.profile.Env = slices.Clone(cfg.Env)
			rt.profile.Enabled = cfg.Enabled
			rt.profile.AutoStart = cfg.AutoStart
			if rt.profile.Custom && strings.TrimSpace(cfg.DisplayName) != "" {
				rt.profile.DisplayName = strings.TrimSpace(cfg.DisplayName)
			}
			if id == CodexAgentID {
				base := strings.ToLower(filepath.Base(strings.TrimSpace(rt.profile.Command)))
				if base == "codex-acp" {
					rt.profile.Transport = "adapter"
				} else if base == "codex" && slices.Contains(rt.profile.Args, "app-server") {
					rt.profile.Transport = "native"
				}
			}
			rt.resolvedPath, rt.installed = resolveCLIAgentExecutable(rt.profile.Command)
			changedTransport := oldCmd != rt.profile.Command || !slices.Equal(oldArgs, rt.profile.Args) || !slices.Equal(oldEnv, rt.profile.Env)
			if changedTransport && (rt.cancel != nil || c.clientForAgentLocked(id) != nil) {
				restart = true
				prevCancel = rt.cancel
				rt.cancel = nil
				rt.gen++
				prevClient = c.clientForAgentLocked(id)
			}
			if !rt.installed {
				rt.state = "missing"
				rt.status = "Not installed"
			} else if rt.state == "missing" || restart {
				rt.state = "idle"
				rt.status = "Ready"
				rt.errText = ""
			}
		}
		rt.profile.PreferredAuthMethod = strings.TrimSpace(cfg.PreferredAuthMethod)
	}
	c.persistAgentsLocked()
	c.revision++
	c.snapshotCache = SnapshotCache{}
	enabled := rt.profile.Enabled
	installed := rt.installed
	c.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	if prevClient != nil {
		_ = prevClient.Close()
	}
	c.notify()
	if restart && enabled && installed {
		_ = c.ConnectAgent(id)
	}
	return nil
}

func (c *controller) ResetOrDeleteAgent(agentID string) error {
	id := normalizeAgentID(agentID)
	if id == ProtonmanAgentID {
		return errors.New("Protonman built-in agent cannot be removed")
	}
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt, ok := c.cliAgents[id]
	if !ok {
		c.mu.Unlock()
		return nil
	}
	cancel := rt.cancel
	rt.cancel = nil
	rt.gen++
	client := c.clientForAgentLocked(id)
	var builtin *ACPAgentProfile
	for _, preset := range builtInCLIAgentCatalog() {
		if preset.ID == id {
			cp := CloneACPAgentProfile(preset)
			builtin = &cp
			break
		}
	}
	if builtin != nil {
		c.cliAgents[id] = newCLIAgentRuntime(*builtin)
	} else {
		delete(c.cliAgents, id)
		c.cliAgentOrder = slices.DeleteFunc(c.cliAgentOrder, func(item string) bool { return item == id })
	}
	if c.selectedAgentID == id {
		c.selectedAgentID = ProtonmanAgentID
	}
	c.persistAgentsLocked()
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if client != nil {
		_ = client.Close()
	}
	c.notify()
	return nil
}
