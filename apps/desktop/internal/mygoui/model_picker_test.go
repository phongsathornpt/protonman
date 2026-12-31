//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type recordingModelController struct {
	*fakeController
	setProvider string
	setModel    string
	calls       int
}

func (r *recordingModelController) SetRuntimeModel(provider, model string) {
	r.mu.Lock()
	r.setProvider = provider
	r.setModel = model
	r.calls++
	r.snap.ActiveProvider = provider
	r.snap.ActiveModel = model
	if len(r.snap.State.Sessions) > 0 {
		r.snap.State.Sessions[0].Runtime.Provider = provider
		r.snap.State.Sessions[0].Runtime.Model = model
	}
	r.mu.Unlock()
}

func TestBuildModelGroupsOrdersActiveProviderAndFilters(t *testing.T) {
	groups, flat := buildModelGroups("anthropic", "claude-sonnet-4", []string{
		"openai/gpt-5",
		"openai/o3-mini",
		"anthropic/claude-sonnet-4",
		"anthropic/claude-opus-4",
	}, "", true)
	if len(groups) != 2 || groups[0].Provider != "anthropic" || groups[1].Provider != "openai" {
		t.Fatalf("expected active provider anthropic first, got %+v", groups)
	}
	if len(flat) != 4 || !flat[0].Active || flat[0].Name != "claude-sonnet-4" {
		t.Fatalf("expected active model flagged first, got %+v", flat)
	}
	filteredGroups, filtered := buildModelGroups("anthropic", "claude-sonnet-4", []string{
		"openai/gpt-5",
		"anthropic/claude-sonnet-4",
		"anthropic/claude-opus-4",
	}, "opus", true)
	if len(filteredGroups) != 1 || len(filtered) != 1 || filtered[0].Full != "anthropic/claude-opus-4" {
		t.Fatalf("unexpected filter result: groups=%+v flat=%+v", filteredGroups, filtered)
	}

	// External agents keep exact advertised IDs distinct even when sharing suffixes.
	_, extFlat := buildModelGroups("", "vendor/chat-v1", []string{
		"vendor/chat-v1",
		"chat-v1",
	}, "", false)
	if len(extFlat) != 2 {
		t.Fatalf("expected external exact model IDs preserved separately, got %+v", extFlat)
	}
	if !extFlat[0].Active || extFlat[1].Active {
		t.Fatalf("expected only exact vendor/chat-v1 active, got %+v", extFlat)
	}
}

func TestComposerModelPickerSelectAndFilter(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.ActiveProvider = "anthropic"
	base.snap.ActiveModel = "claude-sonnet-4"
	base.snap.State.Sessions[0].Runtime.Provider = "anthropic"
	base.snap.State.Sessions[0].Runtime.Model = "claude-sonnet-4"
	base.snap.State.Sessions[0].AvailableModels = []string{
		"anthropic/claude-sonnet-4",
		"anthropic/claude-opus-4",
		"openai/gpt-5",
		"openai/o3-mini",
		"google/gemini-2.5-pro",
	}
	rc := &recordingModelController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(st.tokens.Get().Surface), style.Justify(style.End)).Children(func() {
			renderComposer(st)
		})
	}, 900, 480)
	tt.SetScale(2)
	tt.Frame()

	// Open model picker popover above composer.
	if err := tt.Click("Model: anthropic/claude-sonnet-4"); err != nil {
		t.Fatalf("click model trigger: %v", err)
	}
	tt.Frame()
	if !st.modelPickerOpen.Peek() {
		t.Fatal("expected model picker popover open")
	}
	if !tt.HasText("ANTHROPIC") || !tt.HasText("OPENAI") || !tt.HasText("GOOGLE") {
		t.Fatalf("expected provider group headers, texts=%v", tt.Texts())
	}
	if !tt.HasText("5 models") {
		t.Fatalf("expected deduplicated count '5 models', texts=%v", tt.Texts())
	}

	if out := os.Getenv("PROTONMAN_CAPTURE_MODEL_PICKER"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Filter and select a model.
	st.modelPickerQuery.Set("gpt-5")
	tt.Frame()
	if err := tt.Click("openai/gpt-5"); err != nil {
		t.Fatalf("click filtered model: %v", err)
	}
	tt.Frame()

	if st.modelPickerOpen.Peek() {
		t.Fatal("expected model picker closed after selection")
	}
	rc.mu.Lock()
	gotP, gotM, gotCalls := rc.setProvider, rc.setModel, rc.calls
	rc.mu.Unlock()
	if gotCalls != 1 || gotP != "openai" || gotM != "gpt-5" {
		t.Fatalf("expected SetRuntimeModel(openai, gpt-5), got calls=%d %s/%s", gotCalls, gotP, gotM)
	}
}

func TestResolveCurrentModelAndSingleRowComposerToolbar(t *testing.T) {
	full, short := resolveCurrentModel("protonman", "deepseek/deepseek-v4.1-flash", true)
	if full != "deepseek/deepseek-v4.1-flash" || short != "deepseek-v4.1-flash" {
		t.Fatalf("expected short deepseek-v4.1-flash, got full=%q short=%q", full, short)
	}
	full2, short2 := resolveCurrentModel("openrouter", "openrouter/deepseek/deepseek-v4.1-flash", true)
	if full2 != "openrouter/deepseek/deepseek-v4.1-flash" || short2 != "deepseek-v4.1-flash" {
		t.Fatalf("expected nested slash trimmed cleanly, got full=%q short=%q", full2, short2)
	}

	base := newFakeController(t.TempDir())
	base.snap.ActiveProvider = "protonman"
	base.snap.ActiveModel = "deepseek/deepseek-v4.1-flash"
	sess := &base.snap.State.Sessions[0]
	sess.Runtime.Provider = "protonman"
	sess.Runtime.Model = "deepseek/deepseek-v4.1-flash"
	sess.Runtime.Reasoning = "high"
	sess.Runtime.PermissionMode = "always-approve"
	sess.AvailableModels = []string{"deepseek/deepseek-v4.1-flash", "openai/gpt-5"}
	sess.Usage = desktopstate.UsageState{Used: 15000, Size: 128000}
	sess.Skills = []desktopstate.SkillState{{Name: "ui-ux-pro-max", Active: true}}

	st := newAppStore(base, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(st.tokens.Get().Surface), style.Justify(style.End)).Children(func() {
			renderComposer(st)
		})
	}, 860, 240)
	tt.SetScale(2)
	tt.Frame()

	modelRect, ok := tt.Find("Model: deepseek/deepseek-v4.1-flash")
	if !ok {
		t.Fatalf("model trigger missing, texts=%v", tt.Texts())
	}
	reasonRect, ok := tt.Find("Reasoning")
	if !ok {
		t.Fatal("reasoning select missing")
	}
	permRect, ok := tt.Find("Permission mode")
	if !ok {
		t.Fatal("permission select missing")
	}
	skillsRect, ok := tt.Find("Skills (1)")
	if !ok {
		t.Fatal("skills pill missing")
	}
	if reasonRect.W >= 120 {
		t.Fatalf("expected Reasoning select to hug label without 140px min-width, got w=%.1f", reasonRect.W)
	}
	if permRect.W >= 138 {
		t.Fatalf("expected Permission mode select to hug label without 140px min-width, got w=%.1f", permRect.W)
	}
	if skillsRect.Y != modelRect.Y {
		t.Fatalf("expected Skills (1) on same row as model pill, got model.Y=%.1f skills.Y=%.1f", modelRect.Y, skillsRect.Y)
	}
}
