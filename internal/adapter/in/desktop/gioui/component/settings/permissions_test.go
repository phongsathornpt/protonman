//go:build desktop || desktop_gio

package settings

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func permissionsTestLayoutContext(router *input.Router, width, height int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
}

func TestPermissionsPageRendersAndSavesDraft(t *testing.T) {
	component := New()
	component.Show()
	component.SetActiveTab(PermissionsTab)
	chrome := agentsTestChrome()
	var saved []PermissionsDraft
	pageInput := PermissionsInput{
		Chrome: chrome,
		Draft: PermissionsDraft{
			Mode:           "ask",
			DefaultAction:  "ask",
			Rules:          []PermissionRuleItem{{Action: "deny", Tool: "bash", Pattern: "rm -rf /", PatternMode: "glob"}},
			ProtectedPaths: []string{".env"},
			Approval: PermissionApprovalInput{
				SessionGrants:          true,
				InteractiveReview:      true,
				OutsideWorkspaceWrites: true,
			},
		},
		OnSave: func(draft PermissionsDraft, onDone func(error)) {
			saved = append(saved, draft)
			if onDone != nil {
				onDone(nil)
			}
		},
	}
	var router input.Router
	render := func() {
		component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput)
	}
	render()
	p := component.PermissionWidgets()

	// Choose Plan mode.
	p.modeButton("plan").Click()
	render()
	if p.draft.Mode != "plan" || !component.isDirty() {
		t.Fatalf("mode = %q dirty=%v, want plan and dirty", p.draft.Mode, component.isDirty())
	}

	// Switch to Rules sub-tab to remove the existing rule, Undo, remove again, and add a new rule.
	component.SetPermissionsSubTab(permSubRules)
	render()
	for _, btn := range p.RuleRemoveButtons {
		btn.Click()
		break
	}
	render()
	if len(p.draft.Rules) != 0 || p.undoFn == nil {
		t.Fatalf("rules after remove = %#v undo=%v", p.draft.Rules, p.undoFn != nil)
	}
	p.undoButton.Click()
	render()
	if len(p.draft.Rules) != 1 || p.draft.Rules[0].Pattern != "rm -rf /" {
		t.Fatalf("undo did not restore removed rule: %#v", p.draft.Rules)
	}
	for _, btn := range p.RuleRemoveButtons {
		btn.Click()
		break
	}
	render()
	if len(p.draft.Rules) != 0 {
		t.Fatalf("rules after second remove = %#v", p.draft.Rules)
	}

	// Open Add Rule drawer and add edit/ask rule.
	p.addRuleToggleButton.Click()
	render()
	p.NewToolEditor.SetText("edit")
	p.NewPatternEditor.SetText("**/.env*")
	p.newActionButton("ask").Click()
	render()
	p.AddRuleButton.Click()
	render()
	if len(p.draft.Rules) != 1 || p.showAddRule {
		t.Fatalf("rules after add = %#v showAddRule=%v", p.draft.Rules, p.showAddRule)
	}
	added := p.draft.Rules[0]
	if added.Action != "ask" || added.Tool != "edit" || added.Pattern != "**/.env*" {
		t.Fatalf("added rule = %#v", added)
	}

	// Switch to Safety sub-tab to add and remove a protected path.
	component.SetPermissionsSubTab(permSubSafety)
	render()
	p.ProtectedEditor.SetText("**/*.pem")
	p.ProtectedAddButton.Click()
	render()
	if len(p.draft.ProtectedPaths) != 2 || p.draft.ProtectedPaths[1] != "**/*.pem" {
		t.Fatalf("protected paths = %#v", p.draft.ProtectedPaths)
	}
	p.protectedRemoveButton(".env").Click()
	render()
	if len(p.draft.ProtectedPaths) != 1 || p.draft.ProtectedPaths[0] != "**/*.pem" {
		t.Fatalf("protected paths after remove = %#v", p.draft.ProtectedPaths)
	}
	render()
	if _, stillPresent := p.ProtectedRemoveButtons[".env"]; stillPresent {
		t.Fatal("removed protected path button was not pruned")
	}

	// Toggle approval switches.
	p.switchButton("session_grants").Click()
	render()
	if p.draft.Approval.SessionGrants {
		t.Fatal("Session grants switch did not toggle off")
	}
	p.switchButton("interactive_review").Click()
	render()
	if p.draft.Approval.InteractiveReview {
		t.Fatal("Interactive review switch did not toggle off")
	}

	// Save passes the edited draft, clears dirty state, records Saved status,
	// and updates loadedFingerprint so stale parent snapshots do not overwrite it.
	p.SaveButton.Click()
	render()
	render()
	if len(saved) != 1 {
		t.Fatalf("saved calls = %d, want 1", len(saved))
	}
	if saved[0].Mode != "plan" || len(saved[0].Rules) != 1 || saved[0].Rules[0].Action != "ask" || saved[0].Approval.SessionGrants {
		t.Fatalf("saved draft = %#v", saved[0])
	}
	if component.isDirty() {
		t.Fatal("successful save should clear permissions dirty state")
	}
	if p.saveStatus != "Saved" {
		t.Fatalf("saveStatus = %q, want Saved", p.saveStatus)
	}
	if p.loadedFingerprint != permissionsFingerprint(saved[0]) {
		t.Fatal("loadedFingerprint was not updated after successful save")
	}
	// Re-rendering with the old Draft must keep the saved draft active.
	render()
	if p.draft.Mode != "plan" {
		t.Fatalf("draft reverted to %q after save", p.draft.Mode)
	}

	// Make another change on Policy sub-tab, then Cancel restores the last saved draft.
	component.SetPermissionsSubTab(permSubPolicy)
	render()
	p.modeButton("ask").Click()
	render()
	if !component.isDirty() || p.saveStatus != "" {
		t.Fatalf("mode change should mark dirty and clear Saved status: dirty=%v status=%q", component.isDirty(), p.saveStatus)
	}
	p.CancelButton.Click()
	render()
	if p.draft.Mode != "plan" || component.isDirty() {
		t.Fatalf("after cancel mode=%q dirty=%v, want saved mode and clean", p.draft.Mode, component.isDirty())
	}
}

func TestPermissionsPageRejectsUnknownToolAndShowsSaveError(t *testing.T) {
	component := New()
	component.SetActiveTab(PermissionsTab)
	chrome := agentsTestChrome()
	saveErr := error(nil)
	pageInput := PermissionsInput{
		Chrome: chrome,
		Draft: PermissionsDraft{
			Mode: "ask", DefaultAction: "ask",
			Approval: PermissionApprovalInput{SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true},
		},
		OnSave: func(_ PermissionsDraft, onDone func(error)) {
			if onDone != nil {
				onDone(saveErr)
			}
		},
	}
	var router input.Router
	render := func() { component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput) }
	render()
	p := component.PermissionWidgets()
	component.SetPermissionsSubTab(permSubRules)
	render()
	p.addRuleToggleButton.Click()
	render()
	p.NewToolEditor.SetText("not-a-tool")
	p.NewPatternEditor.SetText("*")
	render()
	p.AddRuleButton.Click()
	render()
	if p.localError == "" || p.ruleFieldError == "" || len(p.draft.Rules) != 0 {
		t.Fatalf("invalid tool error=%q field=%q rules=%#v", p.localError, p.ruleFieldError, p.draft.Rules)
	}
	p.NewToolEditor.SetText("bash")
	p.NewPatternEditor.SetText("*")
	render()
	p.AddRuleButton.Click()
	render()
	if len(p.draft.Rules) != 1 {
		t.Fatalf("rules = %#v", p.draft.Rules)
	}
	saveErr = assertError("permission save failed")
	p.SaveButton.Click()
	render()
	render()
	if p.localError != "permission save failed" {
		t.Fatalf("local error = %q", p.localError)
	}
	// Editing dismisses a stale upstream error.
	component.SetPermissionsSubTab(permSubPolicy)
	render()
	pageInput.Error = "stale backend error"
	p.modeButton("plan").Click()
	render()
	if p.dismissedError != "stale backend error" {
		t.Fatalf("dismissedError = %q, want stale backend error", p.dismissedError)
	}
	// Pending unadded input blocks silent-drop save.
	p.NewPatternEditor.SetText("git push*")
	p.SaveButton.Click()
	render()
	if p.localError == "" || !p.dirty {
		t.Fatalf("pending input save should error and keep dirty: err=%q dirty=%v", p.localError, p.dirty)
	}
	p.NewPatternEditor.SetText("")
	// Client-side protected path validation rejects ~/ and absolute paths.
	p.ShowAddProtected = true
	p.ProtectedEditor.SetText("~/.ssh/**")
	if component.addProtectedPath() {
		t.Fatal("addProtectedPath must reject ~/.ssh/**")
	}
	p.ProtectedEditor.SetText("/etc/passwd")
	if component.addProtectedPath() {
		t.Fatal("addProtectedPath must reject absolute paths")
	}
}

type assertError string

func (e assertError) Error() string { return string(e) }

func TestPermissionsTabDirtyGuardIntegration(t *testing.T) {
	component := New()
	component.Show()
	component.SetActiveTab(PermissionsTab)
	chrome := agentsTestChrome()
	pageInput := PermissionsInput{
		Chrome: chrome,
		Draft: PermissionsDraft{
			Mode: "ask", DefaultAction: "ask",
			Approval: PermissionApprovalInput{SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true},
		},
	}
	var router input.Router
	component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput)
	p := component.PermissionWidgets()
	p.modeButton("always-approve").Click()
	component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput)
	if !component.isDirty() {
		t.Fatal("permissions edits should participate in modal dirty guard")
	}
	component.discardDirty()
	if component.isDirty() || component.permissions.draft.Mode != "ask" {
		t.Fatalf("discardDirty did not reset permissions: dirty=%v mode=%q", component.isDirty(), component.permissions.draft.Mode)
	}
}

func TestPermissionsSaveButtonRespondsToPointerClick(t *testing.T) {
	component := New()
	component.SetActiveTab(PermissionsTab)
	saved := 0
	pageInput := PermissionsInput{
		Chrome: agentsTestChrome(),
		Draft: PermissionsDraft{
			Mode: "ask", DefaultAction: "ask",
			Approval: PermissionApprovalInput{SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true},
		},
		OnSave: func(_ PermissionsDraft, onDone func(error)) {
			saved++
			if onDone != nil {
				onDone(nil)
			}
		},
	}
	var router input.Router
	var ops op.Ops
	render := func() {
		ops.Reset()
		gtx := permissionsTestLayoutContext(&router, 900, 820)
		gtx.Ops = &ops
		component.LayoutPermissions(gtx, pageInput)
		router.Frame(gtx.Ops)
	}
	render()
	// Make a change so Save permissions is enabled.
	component.PermissionWidgets().modeButton("plan").Click()
	render()
	// Sweep full width/height with pointer move to find SaveButton's real hit box.
	found := false
	for y := 0; y < 820 && !found; y += 8 {
		for x := 0; x < 900 && !found; x += 10 {
			pos := f32.Pt(float32(x), float32(y))
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pos})
			render()
			if component.permissions.SaveButton.Hovered() {
				t.Logf("hit Save permissions at (%d,%d)", x, y)
				router.Queue(pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Position: pos})
				render()
				router.Queue(pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Position: pos})
				render()
				render()
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("Save permissions never hovered anywhere in (0..900, 0..820)")
	}
	if saved != 1 || component.permissions.saveStatus != "Saved" {
		t.Fatalf("pointer click on Save permissions called OnSave %d times status=%q, want 1 and Saved", saved, component.permissions.saveStatus)
	}
}

func TestPermissionsUnsupportedBlocksSaveAndRendersScopeStates(t *testing.T) {
	component := New()
	component.SetActiveTab(PermissionsTab)
	saved := 0
	pageInput := PermissionsInput{
		Chrome:      agentsTestChrome(),
		Unsupported: true,
		Draft: PermissionsDraft{
			Mode:           "ask",
			DefaultAction:  "ask",
			ProtectedPaths: []string{".git/**", "secrets/**", "config/private/**", "certs/**/*.pem", "deploy/**/*.key", "keys/internal/**"},
			Approval:       PermissionApprovalInput{SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true},
		},
		OnSave: func(_ PermissionsDraft, onDone func(error)) {
			saved++
			if onDone != nil {
				onDone(nil)
			}
		},
	}
	var router input.Router
	render := func() {
		component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput)
	}
	render()
	p := component.PermissionWidgets()
	p.modeButton("plan").Click()
	render()
	if !component.isDirty() {
		t.Fatal("expected draft to become dirty")
	}
	p.SaveButton.Click()
	render()
	if saved != 0 {
		t.Fatalf("unsupported runtime must block OnSave, got %d calls", saved)
	}
	component.submitPermissionSave(pageInput)
	if saved != 0 {
		t.Fatalf("submitPermissionSave must ignore unsupported runtime, got %d calls", saved)
	}

	// Render remaining states cleanly (remote banner, loading, saving, error, pending input).
	var openRemoteClicks int
	pageInput.Unsupported = false
	pageInput.RemoteSessionActive = true
	pageInput.OnOpenRemote = func() { openRemoteClicks++ }
	pageInput.Loading = true
	pageInput.Error = "backend validation rejected pattern"
	render()
	p.openRemoteButton.Click()
	render()
	if openRemoteClicks != 1 {
		t.Fatalf("Open Remote button clicks = %d, want 1", openRemoteClicks)
	}
	pageInput.Loading = false
	pageInput.Saving = true
	p.NewPatternEditor.SetText("docker compose *")
	render()
}

func TestPermissionsEvaluateTesterFiltersAndResetDangerZone(t *testing.T) {
	draft := PermissionsDraft{
		Mode: "ask",
		Rules: []PermissionRuleItem{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf*"},
			{Action: "ask", Tool: "bash", Pattern: "git push*"},
			{Action: "allow", Tool: "read", Pattern: "**/*.md"},
		},
		ProtectedPaths: []string{"secrets/**", "*.pem"},
	}
	if eff, _, _ := evaluatePermissionCall(draft, "read", "secrets/prod.env"); eff != "deny" {
		t.Fatalf("protected path read = %q, want deny", eff)
	}
	if eff, _, _ := evaluatePermissionCall(draft, "bash", "rm -rf dist"); eff != "deny" {
		t.Fatalf("deny rule bash = %q, want deny", eff)
	}
	if eff, _, _ := evaluatePermissionCall(draft, "bash", "git push origin main"); eff != "ask" {
		t.Fatalf("ask rule bash = %q, want ask", eff)
	}
	if eff, _, _ := evaluatePermissionCall(draft, "read", "docs/README.md"); eff != "allow" {
		t.Fatalf("allow rule read = %q, want allow", eff)
	}
	draft.Mode = "plan"
	if eff, _, _ := evaluatePermissionCall(draft, "bash", "ls"); eff != "deny" {
		t.Fatalf("plan mode bash = %q, want deny", eff)
	}
	draft.Mode = "always-approve"
	if eff, _, _ := evaluatePermissionCall(draft, "edit", "app.go"); eff != "allow" {
		t.Fatalf("always-approve unmatched edit = %q, want allow", eff)
	}
	if eff, _, _ := evaluatePermissionCall(draft, "edit", "secrets/prod.env"); eff != "deny" {
		t.Fatalf("always-approve protected path edit = %q, want deny", eff)
	}

	component := New()
	component.SetActiveTab(PermissionsTab)
	in := PermissionsInput{Chrome: agentsTestChrome(), Draft: draft}
	var router input.Router
	render := func() { component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 760), in) }
	render()
	p := component.PermissionWidgets()

	// Always Approve caution banner button jumps to Rules filtered to Deny.
	p.reviewDenyButton.Click()
	render()
	if p.activeSubTab != permSubRules || p.effectFilter != "deny" {
		t.Fatalf("Review Deny rules state: sub=%d filter=%q", p.activeSubTab, p.effectFilter)
	}
	// Search with no match renders Clear filters button.
	p.ruleSearchEditor.SetText("nonexistent")
	render()
	p.clearFilterButton.Click()
	render()
	if p.effectFilter != "all" || p.ruleSearchEditor.Text() != "" {
		t.Fatalf("Clear filters failed: filter=%q search=%q", p.effectFilter, p.ruleSearchEditor.Text())
	}
	// Policy Tester expands cleanly and runs sample.
	component.SetPermissionsSubTab(permSubPolicy)
	render()
	p.testerToggleButton.Click()
	render()
	if !p.testerExpanded {
		t.Fatal("tester did not expand")
	}
	p.testerSampleButtons[2].Click()
	render()
	if p.testerTool != "read" || p.testerInputEditor.Text() != "secrets/prod.env" {
		t.Fatalf("tester sample failed: tool=%q input=%q", p.testerTool, p.testerInputEditor.Text())
	}
	// Safety Reset Danger Zone requires 2-step confirmation.
	component.SetPermissionsSubTab(permSubSafety)
	render()
	p.resetAskButton.Click()
	render()
	if !p.confirmReset {
		t.Fatal("resetAskButton did not arm confirmReset")
	}
	p.resetConfirmButton.Click()
	render()
	if p.confirmReset || p.draft.Mode != "ask" || len(p.draft.Rules) != 0 || !p.dirty {
		t.Fatalf("resetConfirm failed: confirm=%v mode=%q rules=%d dirty=%v", p.confirmReset, p.draft.Mode, len(p.draft.Rules), p.dirty)
	}
}
