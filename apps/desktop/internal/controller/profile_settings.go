//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

const (
	methodProfilesGet      = "_protonman/profiles/get"
	methodProfilesSave     = "_protonman/profiles/save"
	profileSettingsTimeout = 15 * time.Second
)

// SubagentProfileSnapshot is the presentation-neutral configuration and
// metadata for one delegatable subagent profile (strength, agility, intelligence).
type SubagentProfileSnapshot struct {
	Profile          string
	ShortLabel       string
	Description      string
	Mutating         bool
	DefaultReasoning string
	Runtime          string
	Provider         string
	Model            string
	ReasoningEffort  string
}

// ProfileSettingsSnapshot is the presentation-neutral Universal + subagent
// profile settings payload exchanged with the ACP runtime.
type ProfileSettingsSnapshot struct {
	SubagentsEnabled bool
	Profile          string
	Runtime          string
	ReasoningEffort  string
	Subagents        []SubagentProfileSnapshot
}

type subagentProfileWire struct {
	Profile          string `json:"profile"`
	ShortLabel       string `json:"shortLabel"`
	Description      string `json:"description"`
	Mutating         bool   `json:"mutating"`
	DefaultReasoning string `json:"defaultReasoning"`
	Runtime          string `json:"runtime,omitempty"`
	Provider         string `json:"provider,omitempty"`
	Model            string `json:"model,omitempty"`
	ReasoningEffort  string `json:"reasoningEffort,omitempty"`
}

type profileSettingsWire struct {
	SubagentsEnabled bool                  `json:"subagentsEnabled"`
	Profile          string                `json:"profile"`
	Runtime          string                `json:"runtime,omitempty"`
	ReasoningEffort  string                `json:"reasoningEffort"`
	Subagents        []subagentProfileWire `json:"subagents"`
}

// DefaultProfileSettings returns canonical defaults and metadata for Universal
// and the three delegatable subagent profiles (STR, AGI, INT).
func DefaultProfileSettings() ProfileSettingsSnapshot {
	return ProfileSettingsSnapshot{
		SubagentsEnabled: true,
		Profile:          "universal",
		Runtime:          ProtonmanAgentID,
		ReasoningEffort:  "auto",
		Subagents: []SubagentProfileSnapshot{
			{
				Profile:          "strength",
				ShortLabel:       "STR",
				Description:      "substantial implementation, fixes, and focused refactors",
				Mutating:         true,
				DefaultReasoning: "medium",
				ReasoningEffort:  "auto",
			},
			{
				Profile:          "agility",
				ShortLabel:       "AGI",
				Description:      "fast read-only exploration, tracing, and focused investigation",
				Mutating:         false,
				DefaultReasoning: "medium",
				ReasoningEffort:  "auto",
			},
			{
				Profile:          "intelligence",
				ShortLabel:       "INT",
				Description:      "deep reasoning, difficult debugging, architecture, and high-risk engineering",
				Mutating:         true,
				DefaultReasoning: "high",
				ReasoningEffort:  "auto",
			},
		},
	}
}

func defaultProfileSettingsSnapshot() ProfileSettingsSnapshot {
	return DefaultProfileSettings()
}

// EnsureProfileDefaults fills missing canonical metadata (ShortLabel,
// Description, Mutating, DefaultReasoning) and keeps canonical STR/AGI/INT order.
func EnsureProfileDefaults(snapshot ProfileSettingsSnapshot) ProfileSettingsSnapshot {
	defaults := DefaultProfileSettings()
	out := ProfileSettingsSnapshot{
		SubagentsEnabled: snapshot.SubagentsEnabled,
		Profile:          strings.ToLower(strings.TrimSpace(snapshot.Profile)),
		Runtime:          strings.ToLower(strings.TrimSpace(snapshot.Runtime)),
		ReasoningEffort:  strings.ToLower(strings.TrimSpace(snapshot.ReasoningEffort)),
		Subagents:        make([]SubagentProfileSnapshot, 0, len(defaults.Subagents)),
	}
	if out.Profile == "" {
		out.Profile = defaults.Profile
	}
	if out.Runtime == "" {
		out.Runtime = ProtonmanAgentID
	}
	if out.ReasoningEffort == "" {
		out.ReasoningEffort = defaults.ReasoningEffort
	}
	byID := make(map[string]SubagentProfileSnapshot, len(snapshot.Subagents))
	for _, item := range snapshot.Subagents {
		key := strings.ToLower(strings.TrimSpace(item.Profile))
		if key != "" {
			byID[key] = item
		}
	}
	for _, def := range defaults.Subagents {
		merged := def
		if existing, ok := byID[def.Profile]; ok {
			if strings.TrimSpace(existing.ShortLabel) != "" {
				merged.ShortLabel = strings.TrimSpace(existing.ShortLabel)
			}
			if strings.TrimSpace(existing.Description) != "" {
				merged.Description = strings.TrimSpace(existing.Description)
				merged.Mutating = existing.Mutating
			}
			if strings.TrimSpace(existing.DefaultReasoning) != "" {
				merged.DefaultReasoning = strings.TrimSpace(existing.DefaultReasoning)
			}
			merged.Runtime = strings.ToLower(strings.TrimSpace(existing.Runtime))
			if merged.Runtime == ProtonmanAgentID {
				merged.Runtime = ""
			}
			merged.Provider = strings.TrimSpace(existing.Provider)
			merged.Model = strings.TrimSpace(existing.Model)
			if eff := strings.ToLower(strings.TrimSpace(existing.ReasoningEffort)); eff != "" {
				merged.ReasoningEffort = eff
			}
		}
		out.Subagents = append(out.Subagents, merged)
	}
	return out
}

func profileSettingsFromWire(wire profileSettingsWire) ProfileSettingsSnapshot {
	snapshot := ProfileSettingsSnapshot{
		SubagentsEnabled: wire.SubagentsEnabled,
		Profile:          strings.TrimSpace(wire.Profile),
		Runtime:          strings.TrimSpace(wire.Runtime),
		ReasoningEffort:  strings.TrimSpace(wire.ReasoningEffort),
		Subagents:        make([]SubagentProfileSnapshot, 0, len(wire.Subagents)),
	}
	for _, item := range wire.Subagents {
		snapshot.Subagents = append(snapshot.Subagents, SubagentProfileSnapshot{
			Profile:          strings.ToLower(strings.TrimSpace(item.Profile)),
			ShortLabel:       strings.TrimSpace(item.ShortLabel),
			Description:      strings.TrimSpace(item.Description),
			Mutating:         item.Mutating,
			DefaultReasoning: strings.TrimSpace(item.DefaultReasoning),
			Runtime:          strings.TrimSpace(item.Runtime),
			Provider:         strings.TrimSpace(item.Provider),
			Model:            strings.TrimSpace(item.Model),
			ReasoningEffort:  strings.TrimSpace(item.ReasoningEffort),
		})
	}
	return EnsureProfileDefaults(snapshot)
}

func profileSettingsToWire(snapshot ProfileSettingsSnapshot) profileSettingsWire {
	profile := strings.TrimSpace(snapshot.Profile)
	if profile == "" {
		profile = "universal"
	}
	effort := strings.TrimSpace(snapshot.ReasoningEffort)
	if effort == "" {
		effort = "auto"
	}
	wire := profileSettingsWire{
		SubagentsEnabled: snapshot.SubagentsEnabled,
		Profile:          profile,
		Runtime:          strings.ToLower(strings.TrimSpace(snapshot.Runtime)),
		ReasoningEffort:  effort,
		Subagents:        make([]subagentProfileWire, 0, len(snapshot.Subagents)),
	}
	if wire.Runtime == "" {
		wire.Runtime = ProtonmanAgentID
	}
	for _, item := range snapshot.Subagents {
		subEffort := strings.TrimSpace(item.ReasoningEffort)
		if subEffort == "" {
			subEffort = "auto"
		}
		wire.Subagents = append(wire.Subagents, subagentProfileWire{
			Profile:          strings.ToLower(strings.TrimSpace(item.Profile)),
			ShortLabel:       item.ShortLabel,
			Description:      item.Description,
			Mutating:         item.Mutating,
			DefaultReasoning: item.DefaultReasoning,
			Runtime:          strings.ToLower(strings.TrimSpace(item.Runtime)),
			Provider:         strings.TrimSpace(item.Provider),
			Model:            strings.TrimSpace(item.Model),
			ReasoningEffort:  subEffort,
		})
	}
	return wire
}

func cloneProfileSettingsSnapshot(snapshot ProfileSettingsSnapshot) ProfileSettingsSnapshot {
	if len(snapshot.Subagents) == 0 {
		snapshot.Subagents = defaultProfileSettingsSnapshot().Subagents
		return snapshot
	}
	snapshot.Subagents = append([]SubagentProfileSnapshot(nil), snapshot.Subagents...)
	return snapshot
}

// RefreshProfileSettings loads Universal + subagent profile settings from the
// connected ACP runtime. It is a no-op when unavailable or unsupported.
func (c *controller) RefreshProfileSettings() {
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
	ctx, cancel := context.WithTimeout(c.context(), profileSettingsTimeout)
	defer cancel()
	var wire profileSettingsWire
	if err := client.Call(ctx, methodProfilesGet, map[string]any{}, &wire); err != nil {
		if isACPMethodNotFound(err) {
			c.mu.Lock()
			c.profileSettingsLoaded = false
			c.profileSettingsUnsupported = true
			c.profileSettingsError = ""
			c.revision++
			c.mu.Unlock()
			c.notify()
			return
		}
		c.setProfileSettingsError(err)
		return
	}
	next := profileSettingsFromWire(wire)
	c.mu.Lock()
	c.profileSettings = next
	c.profileSettingsLoaded = true
	c.profileSettingsUnsupported = false
	c.profileSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// RefreshProfileSettingsAsync loads profile settings without blocking the UI thread.
func (c *controller) RefreshProfileSettingsAsync() {
	if c == nil {
		return
	}
	c.spawn(c.RefreshProfileSettings)
}

// SaveProfileSettingsAsync saves profile settings on a background goroutine.
func (c *controller) SaveProfileSettingsAsync(settings ProfileSettingsSnapshot, onDone func(error)) {
	if c == nil {
		if onDone != nil {
			onDone(errors.New("desktop controller is unavailable"))
		}
		return
	}
	c.mu.Lock()
	if c.profileSettingsSaving {
		c.mu.Unlock()
		if onDone != nil {
			onDone(errors.New("profile settings save already in progress"))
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
	c.profileSettingsSaving = true
	c.profileSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		err := c.saveProfileSettingsWithClient(client, settings)
		c.mu.Lock()
		c.profileSettingsSaving = false
		c.revision++
		c.mu.Unlock()
		c.notify()
		if onDone != nil {
			onDone(err)
		}
	})
}

// SaveProfileSettings sends edited profile settings to the ACP runtime.
func (c *controller) SaveProfileSettings(settings ProfileSettingsSnapshot) error {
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
	return c.saveProfileSettingsWithClient(client, settings)
}

func (c *controller) saveProfileSettingsWithClient(client *acpclient.Client, settings ProfileSettingsSnapshot) error {
	ctx, cancel := context.WithTimeout(c.context(), profileSettingsTimeout)
	defer cancel()
	var wire profileSettingsWire
	if err := client.Call(ctx, methodProfilesSave, profileSettingsToWire(settings), &wire); err != nil {
		c.setProfileSettingsError(err)
		return err
	}
	next := profileSettingsFromWire(wire)
	c.mu.Lock()
	c.profileSettings = next
	c.profileSettingsLoaded = true
	c.profileSettingsUnsupported = false
	c.profileSettingsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) setProfileSettingsError(err error) {
	c.mu.Lock()
	c.profileSettingsError = compactError(err)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// SetAgentDefaultModel persists the preferred default model for an ACP runtime
// (empty model clears the preference) and invalidates cached snapshots.
func (c *controller) SetAgentDefaultModel(agentID, model string) {
	if c == nil {
		return
	}
	agentID = strings.ToLower(strings.TrimSpace(agentID))
	model = strings.TrimSpace(model)
	if agentID == "" {
		return
	}
	c.mu.Lock()
	if model == "" {
		delete(c.agentDefaultModels, agentID)
	} else {
		if c.agentDefaultModels == nil {
			c.agentDefaultModels = make(map[string]string)
		}
		c.agentDefaultModels[agentID] = model
	}
	prefs := c.preferences
	c.revision++
	c.mu.Unlock()
	if prefs != nil {
		c.persistPreference(func(ctx context.Context) error {
			return prefs.SetAgentDefaultModel(ctx, agentID, model)
		})
	}
	c.notify()
}

// SetAgentProfileModel persists the preferred model override for a subagent
// profile routed to an external ACP runtime (empty model clears the override).
func (c *controller) SetAgentProfileModel(profile, model string) {
	if c == nil {
		return
	}
	profile = strings.ToLower(strings.TrimSpace(profile))
	model = strings.TrimSpace(model)
	if profile == "" {
		return
	}
	c.mu.Lock()
	if model == "" {
		delete(c.agentProfileModels, profile)
	} else {
		if c.agentProfileModels == nil {
			c.agentProfileModels = make(map[string]string)
		}
		c.agentProfileModels[profile] = model
	}
	prefs := c.preferences
	c.revision++
	c.mu.Unlock()
	if prefs != nil {
		c.persistPreference(func(ctx context.Context) error {
			return prefs.SetAgentProfileModel(ctx, profile, model)
		})
	}
	c.notify()
}
