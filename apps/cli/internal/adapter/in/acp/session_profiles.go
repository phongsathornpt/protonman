package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	methodProfilesGet  = "_protonman/profiles/get"
	methodProfilesSave = "_protonman/profiles/save"
)

// SubagentProfileInfo is the wire representation of one delegatable profile
// (strength/agility/intelligence) and its configured overrides.
type SubagentProfileInfo struct {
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

// ProtonmanProfilesResult is the complete Universal + subagent profile
// settings payload exchanged with native clients.
type ProtonmanProfilesResult struct {
	SubagentsEnabled bool                  `json:"subagentsEnabled"`
	Profile          string                `json:"profile"`
	Runtime          string                `json:"runtime,omitempty"`
	ReasoningEffort  string                `json:"reasoningEffort"`
	Subagents        []SubagentProfileInfo `json:"subagents"`
}

// ProfilesControl wires profile settings get/save callbacks into the ACP
// server while keeping config persistence and coordinator ownership in the
// composition root.
type ProfilesControl struct {
	Get  func(ctx context.Context) (ProtonmanProfilesResult, error)
	Save func(ctx context.Context, params ProtonmanProfilesResult) (ProtonmanProfilesResult, error)
}

// WithProfilesControl wires agent profile management capabilities into ACP.
func WithProfilesControl(control ProfilesControl) Option {
	return func(server *Server) {
		server.profilesControl = &control
	}
}

func profilesControlFor(server *Server) (ProfilesControl, bool) {
	if server == nil || server.profilesControl == nil {
		return ProfilesControl{}, false
	}
	return *server.profilesControl, true
}

func (s *Server) dispatchProfiles(ctx context.Context, request RPCRequest) (any, bool, error) {
	switch request.Method {
	case methodProfilesGet:
		control, ok := profilesControlFor(s)
		if !ok || control.Get == nil {
			return nil, true, fmt.Errorf("profile settings are unavailable")
		}
		result, err := control.Get(ctx)
		if err != nil {
			return nil, true, err
		}
		return normalizeProfilesResult(result), true, nil

	case methodProfilesSave:
		control, ok := profilesControlFor(s)
		if !ok || control.Save == nil {
			return nil, true, fmt.Errorf("profile settings are unavailable")
		}
		var params ProtonmanProfilesResult
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodProfilesSave, err))
		}
		result, err := control.Save(ctx, params)
		if err != nil {
			return nil, true, err
		}
		return normalizeProfilesResult(result), true, nil

	default:
		return nil, false, nil
	}
}

func normalizeProfilesResult(result ProtonmanProfilesResult) ProtonmanProfilesResult {
	result.Profile = strings.TrimSpace(result.Profile)
	if result.Profile == "" {
		result.Profile = "universal"
	}
	result.Runtime = strings.ToLower(strings.TrimSpace(result.Runtime))
	if result.Runtime == "" {
		result.Runtime = "protonman"
	}
	result.ReasoningEffort = strings.TrimSpace(result.ReasoningEffort)
	if result.ReasoningEffort == "" {
		result.ReasoningEffort = "auto"
	}
	if result.Subagents == nil {
		result.Subagents = []SubagentProfileInfo{}
	}
	return result
}
