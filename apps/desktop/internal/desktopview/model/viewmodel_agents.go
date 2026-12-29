package model

import (
	"fmt"
	"strings"
)

func AgentCode(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "PRO"
	case "antigravity":
		return "AGY"
	case "claude":
		return "CLD"
	case "codex":
		return "CDX"
	default:
		return "ACP"
	}
}

func AgentIconID(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "i-agent-protonman"
	case "antigravity":
		return "i-agent-antigravity"
	case "claude":
		return "i-agent-claude"
	case "codex":
		return "i-agent-codex"
	default:
		return "i-terminal"
	}
}

func AgentToneClass(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "tone-pro"
	case "antigravity":
		return "tone-agy"
	case "claude":
		return "tone-cld"
	case "codex":
		return "tone-cdx"
	default:
		return "tone-custom"
	}
}

func AgentDotClass(state string) string {
	switch state {
	case "connected":
		return "dot-ok"
	case "starting", "auth_required":
		return "dot-warn"
	case "failed":
		return "dot-err"
	default:
		return "dot-off"
	}
}

func AgentStatusChipTone(state string) string {
	switch state {
	case "connected":
		return "ok"
	case "starting", "auth_required":
		return "warn"
	case "failed":
		return "danger"
	default:
		return ""
	}
}

func AgentStateLabel(state string) string {
	switch state {
	case "connected":
		return "Connected"
	case "idle":
		return "Ready"
	case "starting":
		return "Starting…"
	case "auth_required":
		return "Sign in needed"
	case "missing":
		return "Not installed"
	case "failed":
		return "Error"
	default:
		return "Ready"
	}
}

func AgentTransportLabel(transport string) string {
	switch transport {
	case "builtin":
		return "Built-in"
	case "native":
		return "Native ACP"
	case "adapter":
		return "Adapter"
	default:
		return "Custom ACP"
	}
}

func FindAgent(items []AgentView, id string) *AgentView {
	id = strings.ToLower(strings.TrimSpace(id))
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func CanStartSession(vm ViewModel) bool {
	if vm.ActiveProj == nil {
		return false
	}
	if vm.Host.Remote {
		return vm.Host.State == "online"
	}
	sel := FindAgent(vm.Agents, vm.SelectedAgentID)
	if sel == nil || sel.IsProtonman {
		return vm.Host.State == "online"
	}
	return sel.State == "connected"
}

func EnabledAgents(items []AgentView) []AgentView {
	out := make([]AgentView, 0, len(items))
	for _, a := range items {
		if a.Enabled {
			out = append(out, a)
		}
	}
	return out
}

func ReadyAgentSummary(items []AgentView) string {
	label, _ := AgentHealthSummary(items)
	return label
}

func AgentHealthSummary(items []AgentView) (label, tone string) {
	ready := 0
	enabled := 0
	authNeed := 0
	failed := 0
	starting := 0
	for _, a := range items {
		if !a.Enabled {
			continue
		}
		enabled++
		switch a.State {
		case "connected", "idle":
			ready++
		case "auth_required":
			authNeed++
		case "failed":
			failed++
		case "starting":
			starting++
		}
	}
	if failed > 0 {
		return fmt.Sprintf("%d error", failed), "danger"
	}
	if authNeed > 0 {
		return fmt.Sprintf("%d needs sign-in", authNeed), "warn"
	}
	if enabled <= 1 {
		return "Local runtime", "ok"
	}
	if starting > 0 {
		return fmt.Sprintf("%d/%d starting", ready, enabled), "warn"
	}
	return fmt.Sprintf("%d/%d ready", ready, enabled), "ok"
}

func HasActiveSidebarFilter(vm ViewModel) bool {
	return (vm.FilterMode != "" && vm.FilterMode != "all") || strings.TrimSpace(vm.AgentFilter) != ""
}

func ActiveSidebarFilterCount(vm ViewModel) int {
	n := 0
	if vm.FilterMode != "" && vm.FilterMode != "all" {
		n++
	}
	if strings.TrimSpace(vm.AgentFilter) != "" {
		n++
	}
	return n
}

func AgentCapabilityLabels(c AgentCapabilitiesView) []string {
	var out []string
	if c.LoadSession {
		out = append(out, "Load session")
	}
	if c.ListSessions {
		out = append(out, "List sessions")
	}
	if c.Resume {
		out = append(out, "Resume")
	}
	if c.AdditionalDirectories {
		out = append(out, "Additional dirs")
	}
	if c.Images {
		out = append(out, "Images")
	}
	if c.Audio {
		out = append(out, "Audio")
	}
	if c.EmbeddedContext {
		out = append(out, "Embedded context")
	}
	if c.MCPHTTP {
		out = append(out, "MCP HTTP")
	}
	if c.MCPSSE {
		out = append(out, "MCP SSE")
	}
	if c.Logout {
		out = append(out, "Auth logout")
	}
	return out
}
