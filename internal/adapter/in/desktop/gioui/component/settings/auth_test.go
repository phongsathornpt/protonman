//go:build desktop || desktop_gio

package settings

import "testing"

func authenticationTestInput() AuthenticationInput {
	return AuthenticationInput{
		State:           "unauthenticated",
		StatusSupported: true,
		LogoutSupported: true,
		Chrome:          agentsTestChrome(),
		Methods: []AuthMethodItem{
			{ID: "login", Name: "Sign in with Acme", Type: "agent", Description: "Browser sign-in"},
			{ID: "terminal-login", Name: "Terminal sign in", Type: "terminal"},
		},
		Accounts: []AuthAccountItem{{
			Label: "Work", Description: "API key", Name: "Dev", Email: "dev@example.com",
			Organization: "Acme", Active: true, HasActive: true,
		}},
	}
}

func TestAuthenticationLayoutRendersStatesAndDrivesActions(t *testing.T) {
	component := New()
	var authenticated string
	refreshes := 0
	logouts := 0
	input := authenticationTestInput()
	input.OnAuthenticate = func(id string) { authenticated = id }
	input.OnRefresh = func() { refreshes++ }
	input.OnLogout = func() { logouts++ }

	component.LayoutAuthentication(providersTestContext(1), input)

	component.AuthMethodButton("login").Click()
	component.LayoutAuthentication(providersTestContext(2), input)
	component.LayoutAuthentication(providersTestContext(3), input)
	if authenticated != "login" {
		t.Fatalf("authenticated method = %q, want login", authenticated)
	}

	component.AuthMethodButton("terminal-login").Click()
	component.LayoutAuthentication(providersTestContext(4), input)
	component.LayoutAuthentication(providersTestContext(5), input)
	if authenticated != "terminal-login" {
		t.Fatalf("authenticated method = %q, want terminal-login", authenticated)
	}

	component.AuthRefreshButton().Click()
	component.LayoutAuthentication(providersTestContext(6), input)
	component.LayoutAuthentication(providersTestContext(7), input)
	if refreshes != 1 {
		t.Fatalf("refresh action count = %d, want 1", refreshes)
	}

	input.State = "authenticated"
	component.LayoutAuthentication(providersTestContext(8), input)
	component.AuthLogoutButton().Click()
	component.LayoutAuthentication(providersTestContext(9), input)
	component.LayoutAuthentication(providersTestContext(10), input)
	if logouts != 1 {
		t.Fatalf("logout action count = %d, want 1", logouts)
	}

	// Remaining presentations must render without panicking.
	for _, state := range []string{"authenticated", "not_required", "unknown", "", "future"} {
		stateInput := input
		stateInput.State = state
		if dims := component.LayoutAuthentication(providersTestContext(11), stateInput); dims.Size.X <= 0 {
			t.Fatalf("state %q rendered zero width", state)
		}
	}
	unsupported := input
	unsupported.State = ""
	unsupported.StatusSupported = false
	unsupported.Methods = nil
	component.LayoutAuthentication(providersTestContext(12), unsupported)
	busy := input
	busy.Busy = true
	busy.Progress = "Signing in with Acme…"
	busy.Error = "Sign in failed · test"
	component.LayoutAuthentication(providersTestContext(13), busy)
}

func TestAuthenticationLayoutActionsInertWhileBusy(t *testing.T) {
	component := New()
	called := false
	input := authenticationTestInput()
	input.State = "authenticated"
	input.Busy = true
	input.OnAuthenticate = func(string) { called = true }
	input.OnRefresh = func() { called = true }
	input.OnLogout = func() { called = true }

	component.LayoutAuthentication(providersTestContext(1), input)
	component.AuthMethodButton("login").Click()
	component.AuthRefreshButton().Click()
	component.AuthLogoutButton().Click()
	component.LayoutAuthentication(providersTestContext(2), input)
	component.LayoutAuthentication(providersTestContext(3), input)
	if called {
		t.Fatal("busy authentication view fired an action")
	}
}
