//go:build desktop_mygo

package mygoui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

func buildCommandItems(st *appStore) []command.Item {
	vm := st.vm.Get()
	items := []command.Item{
		{ID: "new-session", Title: "New Conversation", Detail: "Start a new chat", Keywords: "chat new conversation", Shortcut: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyN}},
		{ID: "go-home", Title: "Go Home", Detail: "Overview and recent sessions", Keywords: "home overview"},
		{ID: "search-sessions", Title: "Search Conversations", Detail: "Open sidebar search", Keywords: "search find filter", Shortcut: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyF}},
		{ID: "toggle-sidebar", Title: "Toggle Sidebar", Detail: "Show or hide left rail", Keywords: "sidebar rail collapse", Shortcut: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB}},
		{ID: "toggle-rightbar", Title: "Toggle Workspace Pane", Detail: "Show or hide right pane", Keywords: "rightbar terminal overview inspect", Shortcut: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyI}},
		{ID: "settings-general", Title: "Settings: General", Detail: "Theme and preferences", Keywords: "settings preferences", Shortcut: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
		{ID: "settings-agents", Title: "Settings: Agents (Runtimes)", Detail: "Manage ACP runtimes", Keywords: "agents runtimes acp"},
		{ID: "settings-profiles", Title: "Settings: Agents (Profiles)", Detail: "Delegation and subagent profiles", Keywords: "profiles subagents str agi int"},
		{ID: "settings-auth", Title: "Settings: Authentication", Detail: "Sign in and accounts", Keywords: "auth login sign in account"},
		{ID: "settings-providers", Title: "Settings: Model Providers", Detail: "API keys and base URLs", Keywords: "providers models api key"},
		{ID: "settings-mcp", Title: "Settings: MCP Integrations", Detail: "Model Context Protocol servers", Keywords: "mcp tools integrations"},
		{ID: "settings-permissions", Title: "Settings: Permissions", Detail: "Approval rules and policy", Keywords: "permissions security rules"},
		{ID: "settings-about", Title: "Settings: About & Updates", Detail: "Version and updater", Keywords: "about version updates"},
		{ID: "theme-mocha", Title: "Theme: Catppuccin Mocha", Detail: "Dark palette", Keywords: "theme dark mocha"},
		{ID: "theme-macchiato", Title: "Theme: Catppuccin Macchiato", Detail: "Dark palette", Keywords: "theme dark macchiato"},
		{ID: "theme-frappe", Title: "Theme: Catppuccin Frappe", Detail: "Dark palette", Keywords: "theme dark frappe"},
		{ID: "theme-latte", Title: "Theme: Catppuccin Latte", Detail: "Light palette", Keywords: "theme light latte"},
		{ID: "theme-system", Title: "Theme: Follow System", Detail: "Latte light / Mocha dark", Keywords: "theme auto system"},
	}
	if vm.ActiveSession != nil {
		items = append(items, command.Item{
			ID:       "rename-session",
			Title:    "Rename Active Conversation",
			Detail:   vm.ActiveSession.Title,
			Keywords: "rename title",
			Shortcut: ui.KeyShortcut{Key: ui.KeyF2},
		})
	}
	for _, proj := range vm.Host.Projects {
		items = append(items, command.Item{
			ID:       "proj-settings:" + proj.ID,
			Title:    "Project Settings: " + proj.DisplayName,
			Detail:   proj.Path,
			Keywords: "project folder settings " + proj.DisplayName,
		})
	}
	for _, ag := range vm.Agents {
		if ag.IsProtonman || ag.Enabled {
			items = append(items, command.Item{
				ID:       "agent-open:" + ag.ID,
				Title:    "Agent: " + ag.DisplayName,
				Detail:   ag.StateLabel,
				Keywords: "agent runtime " + ag.ID + " " + ag.DisplayName,
			})
		}
	}
	return items
}

func runCommandItem(st *appStore, id string) {
	switch {
	case id == "new-session":
		st.newSession()
	case id == "go-home":
		st.goHome()
	case id == "search-sessions":
		st.searchOpen.Set(true)
		st.searchFocusPending.Set(true)
		st.sidebarCollapsed.Set(false)
		st.syncNow()
	case id == "toggle-sidebar":
		st.sidebarCollapsed.Update(func(v bool) bool { return !v })
		st.syncNow()
	case id == "toggle-rightbar":
		st.toggleRightBar()
	case id == "rename-session":
		if vm := st.vm.Peek(); vm.ActiveSession != nil {
			st.renamingSessionID.Set(vm.ActiveSession.ID)
			st.renamingDraft.Set(vm.ActiveSession.Title)
			st.syncNow()
		}
	case id == "settings-general":
		st.openSettings("general")
	case id == "settings-agents":
		st.openSettings("agents")
		st.applyAgentsSubTab("runtimes")
	case id == "settings-profiles":
		st.openSettings("profiles")
	case id == "settings-auth":
		st.openSettings("auth")
	case id == "settings-providers":
		st.openSettings("providers")
	case id == "settings-mcp":
		st.openSettings("mcp")
	case id == "settings-permissions":
		st.openSettings("permissions")
	case id == "settings-about":
		st.openSettings("about")
	case strings.HasPrefix(id, "theme-"):
		st.setTheme(strings.TrimPrefix(id, "theme-"))
	case strings.HasPrefix(id, "proj-settings:"):
		st.openProjectModal(strings.TrimPrefix(id, "proj-settings:"))
	case strings.HasPrefix(id, "agent-open:"):
		st.openAgentDetail(strings.TrimPrefix(id, "agent-open:"))
	}
}

func renderCommandPalette(st *appStore) {
	command.Palette(st.cmdPalette, func() []command.Item {
		return buildCommandItems(st)
	}, func(id string) {
		runCommandItem(st, id)
	})
}
