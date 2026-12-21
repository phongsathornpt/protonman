//go:build desktop || desktop_gio

package controller

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
)

const (
	methodPermissionsGet      = "_protonman/permissions/get"
	methodPermissionsSave     = "_protonman/permissions/save"
	permissionSettingsTimeout = 15 * time.Second
)

type PermissionRuleSnapshot struct {
	Action      string
	Tool        string
	Pattern     string
	PatternMode string
}

type PermissionApprovalSnapshot struct {
	SessionGrants          bool
	InteractiveReview      bool
	OutsideWorkspaceWrites bool
}

// PermissionSettingsSnapshot is the presentation-neutral permission settings
// state exchanged with the ACP runtime.
type PermissionSettingsSnapshot struct {
	Mode           string
	DefaultAction  string
	Rules          []PermissionRuleSnapshot
	ProtectedPaths []string
	Approval       PermissionApprovalSnapshot
}

type permissionSettingsWire struct {
	Mode           string                 `json:"mode"`
	DefaultAction  string                 `json:"defaultAction"`
	Rules          []permissionRuleWire   `json:"rules"`
	ProtectedPaths []string               `json:"protectedPaths"`
	Approval       permissionApprovalWire `json:"approval"`
}

type permissionRuleWire struct {
	Action      string `json:"action"`
	Tool        string `json:"tool"`
	Pattern     string `json:"pattern"`
	PatternMode string `json:"patternMode,omitempty"`
}

type permissionApprovalWire struct {
	SessionGrants          bool `json:"sessionGrants"`
	InteractiveReview      bool `json:"interactiveReview"`
	OutsideWorkspaceWrites bool `json:"outsideWorkspaceWrites"`
}

func defaultPermissionSettingsSnapshot() PermissionSettingsSnapshot {
	return PermissionSettingsSnapshot{
		Mode:           "ask",
		DefaultAction:  "ask",
		Rules:          []PermissionRuleSnapshot{},
		ProtectedPaths: []string{},
		Approval: PermissionApprovalSnapshot{
			SessionGrants:          true,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: true,
		},
	}
}

func permissionSettingsFromWire(wire permissionSettingsWire) PermissionSettingsSnapshot {
	snapshot := PermissionSettingsSnapshot{
		Mode:           strings.TrimSpace(wire.Mode),
		DefaultAction:  strings.TrimSpace(wire.DefaultAction),
		Rules:          make([]PermissionRuleSnapshot, 0, len(wire.Rules)),
		ProtectedPaths: append([]string(nil), wire.ProtectedPaths...),
		Approval: PermissionApprovalSnapshot{
			SessionGrants:          wire.Approval.SessionGrants,
			InteractiveReview:      wire.Approval.InteractiveReview,
			OutsideWorkspaceWrites: wire.Approval.OutsideWorkspaceWrites,
		},
	}
	if snapshot.Mode == "" {
		snapshot.Mode = "ask"
	}
	if snapshot.DefaultAction == "" {
		snapshot.DefaultAction = "ask"
	}
	for _, rule := range wire.Rules {
		snapshot.Rules = append(snapshot.Rules, PermissionRuleSnapshot{
			Action:      strings.TrimSpace(rule.Action),
			Tool:        strings.TrimSpace(rule.Tool),
			Pattern:     strings.TrimSpace(rule.Pattern),
			PatternMode: strings.TrimSpace(rule.PatternMode),
		})
	}
	if snapshot.ProtectedPaths == nil {
		snapshot.ProtectedPaths = []string{}
	}
	return snapshot
}

func permissionSettingsToWire(snapshot PermissionSettingsSnapshot) permissionSettingsWire {
	wire := permissionSettingsWire{
		Mode:           strings.TrimSpace(snapshot.Mode),
		DefaultAction:  strings.TrimSpace(snapshot.DefaultAction),
		Rules:          make([]permissionRuleWire, 0, len(snapshot.Rules)),
		ProtectedPaths: append([]string(nil), snapshot.ProtectedPaths...),
		Approval: permissionApprovalWire{
			SessionGrants:          snapshot.Approval.SessionGrants,
			InteractiveReview:      snapshot.Approval.InteractiveReview,
			OutsideWorkspaceWrites: snapshot.Approval.OutsideWorkspaceWrites,
		},
	}
	for _, rule := range snapshot.Rules {
		wire.Rules = append(wire.Rules, permissionRuleWire{
			Action:      rule.Action,
			Tool:        rule.Tool,
			Pattern:     rule.Pattern,
			PatternMode: rule.PatternMode,
		})
	}
	if wire.ProtectedPaths == nil {
		wire.ProtectedPaths = []string{}
	}
	return wire
}

func clonePermissionSettingsSnapshot(snapshot PermissionSettingsSnapshot) PermissionSettingsSnapshot {
	snapshot.Rules = append([]PermissionRuleSnapshot(nil), snapshot.Rules...)
	snapshot.ProtectedPaths = append([]string(nil), snapshot.ProtectedPaths...)
	return snapshot
}

// RefreshPermissionSettings loads permission settings from the connected ACP
// runtime. It is a no-op when the runtime is unavailable or does not support
// the extension.
func (c *controller) RefreshPermissionSettings() {
	if c == nil {
		return
	}
	c.mu.RLock()
	client := c.client
	connected := c.connection == ConnectionConnected && client != nil
	c.mu.RUnlock()
	if !connected {
		return
	}
	ctx, cancel := context.WithTimeout(c.context(), permissionSettingsTimeout)
	defer cancel()
	var wire permissionSettingsWire
	if err := client.Call(ctx, methodPermissionsGet, map[string]any{}, &wire); err != nil {
		if isACPMethodNotFound(err) {
			c.mu.Lock()
			c.permissionSettingsLoaded = false
			c.permissionSettingsUnsupported = true
			c.permissionSettingsError = ""
			c.revision++
			c.mu.Unlock()
			c.notify()
			return
		}
		c.setPermissionSettingsError(err)
		return
	}
	next := permissionSettingsFromWire(wire)
	c.mu.Lock()
	c.permissionSettings = next
	c.permissionSettingsLoaded = true
	c.permissionSettingsUnsupported = false
	c.permissionSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// RefreshPermissionSettingsAsync loads permission settings without blocking the UI thread.
func (c *controller) RefreshPermissionSettingsAsync() {
	if c == nil {
		return
	}
	c.spawn(c.RefreshPermissionSettings)
}

// SavePermissionSettingsAsync sends permission settings on a background
// goroutine and invokes onDone with the result so the Gio UI thread never blocks.
func (c *controller) SavePermissionSettingsAsync(settings PermissionSettingsSnapshot, onDone func(error)) {
	if c == nil {
		if onDone != nil {
			onDone(errors.New("desktop controller is unavailable"))
		}
		return
	}
	c.mu.Lock()
	if c.permissionSettingsSaving {
		c.mu.Unlock()
		if onDone != nil {
			onDone(errors.New("permission settings save already in progress"))
		}
		return
	}
	client := c.client
	connected := c.connection == ConnectionConnected && client != nil
	if !connected {
		c.mu.Unlock()
		if onDone != nil {
			onDone(errors.New("the ACP runtime is unavailable"))
		}
		return
	}
	c.permissionSettingsSaving = true
	c.permissionSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		err := c.savePermissionSettingsWithClient(client, settings)
		c.mu.Lock()
		c.permissionSettingsSaving = false
		c.revision++
		c.mu.Unlock()
		c.notify()
		if onDone != nil {
			onDone(err)
		}
	})
}

// SavePermissionSettings sends the edited permission settings to the ACP
// runtime, which persists and applies them live.
func (c *controller) SavePermissionSettings(settings PermissionSettingsSnapshot) error {
	if c == nil {
		return errors.New("desktop controller is unavailable")
	}
	c.mu.RLock()
	client := c.client
	connected := c.connection == ConnectionConnected && client != nil
	c.mu.RUnlock()
	if !connected {
		return errors.New("the ACP runtime is unavailable")
	}
	return c.savePermissionSettingsWithClient(client, settings)
}

func (c *controller) savePermissionSettingsWithClient(client *acpclient.Client, settings PermissionSettingsSnapshot) error {
	ctx, cancel := context.WithTimeout(c.context(), permissionSettingsTimeout)
	defer cancel()
	var wire permissionSettingsWire
	if err := client.Call(ctx, methodPermissionsSave, permissionSettingsToWire(settings), &wire); err != nil {
		c.setPermissionSettingsError(err)
		return err
	}
	next := permissionSettingsFromWire(wire)
	c.mu.Lock()
	c.permissionSettings = next
	c.permissionSettingsLoaded = true
	c.permissionSettingsUnsupported = false
	c.permissionSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) setPermissionSettingsError(err error) {
	c.mu.Lock()
	c.permissionSettingsError = compactError(err)
	c.revision++
	c.mu.Unlock()
	c.notify()
}
