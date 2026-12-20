//go:build desktop || desktop_gio

package settings

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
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
		OnSave: func(draft PermissionsDraft) error {
			saved = append(saved, draft)
			return nil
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

	// Remove the existing rule.
	for _, btn := range p.RuleRemoveButtons {
		btn.Click()
		break
	}
	render()
	if len(p.draft.Rules) != 0 {
		t.Fatalf("rules after remove = %#v", p.draft.Rules)
	}

	// Add a rule with edit/ask and a pattern.
	p.NewToolEditor.SetText("edit")
	p.NewPatternEditor.SetText("**/.env*")
	p.newActionButton("ask").Click()
	render()
	p.AddRuleButton.Click()
	render()
	if len(p.draft.Rules) != 1 {
		t.Fatalf("rules after add = %#v", p.draft.Rules)
	}
	added := p.draft.Rules[0]
	if added.Action != "ask" || added.Tool != "edit" || added.Pattern != "**/.env*" {
		t.Fatalf("added rule = %#v", added)
	}

	// Add and remove a protected path.
	p.AddProtectedButton.Click()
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

	// Save passes the edited draft and clears dirty state.
	p.SaveButton.Click()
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

	// Make another change, then Cancel restores the last saved draft.
	p.modeButton("ask").Click()
	render()
	if !component.isDirty() {
		t.Fatal("mode change should mark permissions dirty")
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
		OnSave: func(PermissionsDraft) error { return saveErr },
	}
	var router input.Router
	render := func() { component.LayoutPermissions(permissionsTestLayoutContext(&router, 900, 820), pageInput) }
	render()
	p := component.PermissionWidgets()
	p.NewToolEditor.SetText("not-a-tool")
	p.NewPatternEditor.SetText("*")
	render()
	p.AddRuleButton.Click()
	render()
	if p.localError == "" || len(p.draft.Rules) != 0 {
		t.Fatalf("invalid tool error=%q rules=%#v", p.localError, p.draft.Rules)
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
	if p.localError != "permission save failed" {
		t.Fatalf("local error = %q", p.localError)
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
