//go:build desktop || desktop_gio

package settings

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func mcpTestChrome() Chrome {
	button := func(gtx layout.Context, target *widget.Clickable, _ string, enabled bool, action func()) layout.Dimensions {
		if enabled && target.Clicked(gtx) && action != nil {
			action()
		}
		return target.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
	}
	return Chrome{
		Material: testTheme,
		Label: func(layout.Context, string, unit.Sp, font.Weight, color.NRGBA, int) layout.Dimensions {
			return layout.Dimensions{}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _, _ color.NRGBA, _ int, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		Inset: func(gtx layout.Context, inset layout.Inset, child layout.Widget) layout.Dimensions {
			return inset.Layout(gtx, child)
		},
		Divider:    func(layout.Context) layout.Dimensions { return layout.Dimensions{} },
		PanelTitle: func(layout.Context, string) layout.Dimensions { return layout.Dimensions{} },
		Editor: func(layout.Context, string, *widget.Editor, bool) layout.Dimensions {
			return layout.Dimensions{}
		},
		MiniIconButton: func(gtx layout.Context, target *widget.Clickable, _ string, _ color.NRGBA) layout.Dimensions {
			return target.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
		},
		ActionIcon: func(layout.Context, uikit.Icon, unit.Dp, color.NRGBA) layout.Dimensions {
			return layout.Dimensions{}
		},
		Button:        button,
		PrimaryButton: button,
		DangerButton:  button,
		CloseButton: func(gtx layout.Context, target *widget.Clickable, close func()) layout.Dimensions {
			if target.Clicked(gtx) && close != nil {
				close()
			}
			return target.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
		},
	}
}

func mcpTestContext(ops *op.Ops) layout.Context {
	return layout.Context{
		Ops:         ops,
		Constraints: layout.Exact(image.Pt(600, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
}

// The MCP panel must lay out at a usable width with a saved integration present,
// and the quick presets must fill the form rather than leaving it blank.
func TestMCPIntegrationsPanelAndPresetsLayout(t *testing.T) {
	component := New()
	chrome := mcpTestChrome()
	input := MCPInput{
		Integrations: []MCPIntegration{
			{Name: "github", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}, Env: []string{"GITHUB_TOKEN"}},
		},
		Chrome: chrome,
	}

	ops := new(op.Ops)
	if dims := component.LayoutMCP(mcpTestContext(ops), input); dims.Size.X == 0 {
		t.Fatal("LayoutMCP returned 0 width")
	}

	// Open the form for a new integration, then apply each quick preset.
	component.mcp.FormVisible = true
	component.mcp.SelectedName = ""
	component.ClearMCPIntegrationEditors()

	presets := []struct {
		name       string
		button     func() *widget.Clickable
		wantName   string
		wantArgSub string
	}{
		{"github", func() *widget.Clickable { return &component.mcp.PresetGitHubButton }, "github", "server-github"},
		{"memory", func() *widget.Clickable { return &component.mcp.PresetMemoryButton }, "memory", "server-memory"},
	}
	for _, preset := range presets {
		// A Clickable only reports Clicked on the frame after the click, so the
		// first pass primes the widget and the second one applies the preset.
		preset.button().Click()
		component.LayoutMCPPresets(mcpTestContext(new(op.Ops)), true, chrome)
		component.LayoutMCPPresets(mcpTestContext(new(op.Ops)), true, chrome)
		name := component.mcp.NameEditor.Text()
		command := component.mcp.CommandEditor.Text()
		args := component.mcp.ArgsEditor.Text()
		if name != preset.wantName || command != "npx" || !strings.Contains(args, preset.wantArgSub) {
			t.Fatalf("%s preset = name:%q command:%q args:%q, want name:%q command:npx args containing %q",
				preset.name, name, command, args, preset.wantName, preset.wantArgSub)
		}
	}
}

// Selecting an integration row clears EditorKey; the next sync must populate
// the editor even though the snapshot revision has not changed, otherwise the
// edit form opens blank.
func TestSyncMCPIntegrationEditorsPopulatesSelectedRowAtSameRevision(t *testing.T) {
	component := New()
	items := []MCPIntegration{{
		Name: "docs", Command: "docs-server", Args: []string{"--stdio"}, Env: []string{"DOCS_TOKEN"},
	}}
	component.SyncMCPIntegrationEditors(1, items)

	component.mcp.SelectedName = "docs"
	component.mcp.EditorKey = ""
	component.mcp.FormVisible = true
	component.SyncMCPIntegrationEditors(1, items)

	if got := component.mcp.NameEditor.Text(); got != "docs" {
		t.Fatalf("name editor = %q, want docs", got)
	}
	if got := component.mcp.CommandEditor.Text(); got != "docs-server" {
		t.Fatalf("command editor = %q, want docs-server", got)
	}
	if got := component.mcp.ArgsEditor.Text(); got != "--stdio" {
		t.Fatalf("args editor = %q, want --stdio", got)
	}
	if got := component.mcp.EnvEditor.Text(); got != "DOCS_TOKEN" {
		t.Fatalf("env editor = %q, want DOCS_TOKEN", got)
	}

	// Subsequent syncs at the same revision must preserve an in-progress draft.
	component.mcp.NameEditor.SetText("docs-draft")
	component.SyncMCPIntegrationEditors(1, items)
	if got := component.mcp.NameEditor.Text(); got != "docs-draft" {
		t.Fatalf("draft overwritten at same revision: %q", got)
	}
}

func TestMCPArgsEnvParsingAndFieldConversion(t *testing.T) {
	args := parseMCPArgLines("-y\n@modelcontextprotocol/server-github\n\n--flag value")
	wantArgs := []string{"-y", "@modelcontextprotocol/server-github", "--flag value"}
	if len(args) != len(wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
	for i := range args {
		if args[i] != wantArgs[i] {
			t.Fatalf("args[%d] = %q, want %q", i, args[i], wantArgs[i])
		}
	}
	env := parseMCPEnvLines("GITHUB_TOKEN\nOTHER_KEY, GITHUB_TOKEN  THIRD_KEY")
	if len(env) != 3 || env[0] != "GITHUB_TOKEN" || env[1] != "OTHER_KEY" || env[2] != "THIRD_KEY" {
		t.Fatalf("env = %#v", env)
	}
	if got := encodeMCPList(args); got != `["-y","@modelcontextprotocol/server-github","--flag value"]` {
		t.Fatalf("encoded args = %q", got)
	}
	if got := encodeMCPList(nil); got != "[]" {
		t.Fatalf("encoded empty = %q, want []", got)
	}
}

func TestMCPHumanizedFormSavesJSONAndValidates(t *testing.T) {
	component := New()
	component.mcp.FormVisible = true
	component.mcp.SelectedName = ""
	component.ClearMCPIntegrationEditors()
	chrome := mcpTestChrome()
	input := MCPInput{Chrome: chrome, OnSave: nil}

	var savedName, savedCommand, savedArgs, savedEnv string
	saves := 0
	input.OnSave = func(name, command, args, env string) {
		saves++
		savedName, savedCommand, savedArgs, savedEnv = name, command, args, env
	}
	gtx := mcpTestContext(new(op.Ops))
	component.LayoutMCP(gtx, input)
	component.mcp.SaveButton.Click()
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	if saves != 0 || !component.mcp.ShowValidation {
		t.Fatalf("blank MCP form saves=%d validation=%v, want 0 and true", saves, component.mcp.ShowValidation)
	}
	if !component.mcp.FormVisible {
		t.Fatal("invalid form should stay open")
	}

	component.mcp.NameEditor.SetText("github")
	component.mcp.CommandEditor.SetText("npx")
	component.mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-github")
	component.mcp.EnvEditor.SetText("GITHUB_TOKEN\nSECOND_TOKEN")
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	component.mcp.SaveButton.Click()
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	if saves != 1 {
		t.Fatalf("saves = %d, want 1", saves)
	}
	if savedName != "github" || savedCommand != "npx" {
		t.Fatalf("saved = (%q, %q)", savedName, savedCommand)
	}
	if savedArgs != `["-y","@modelcontextprotocol/server-github"]` {
		t.Fatalf("saved args = %q", savedArgs)
	}
	if savedEnv != `["GITHUB_TOKEN","SECOND_TOKEN"]` {
		t.Fatalf("saved env = %q", savedEnv)
	}
	if component.mcp.FormVisible {
		t.Fatal("valid save should close the form")
	}
}

func TestMCPDirtyItemSwitchGuarded(t *testing.T) {
	component := New()
	chrome := mcpTestChrome()
	items := []MCPIntegration{
		{Name: "docs", Command: "docs-server", Args: []string{"--stdio"}},
		{Name: "filesystem", Command: "npx", Args: []string{"-y", "server-filesystem"}},
	}
	component.SyncMCPIntegrationEditors(1, items)
	component.mcp.SelectedName = "docs"
	component.mcp.EditorKey = ""
	component.mcp.FormVisible = true
	component.SyncMCPIntegrationEditors(1, items)
	component.mcp.NameEditor.SetText("docs-draft")
	component.mcp.ShowValidation = false
	input := MCPInput{Integrations: items, Chrome: chrome}

	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	component.mcp.IntegrationButtons["filesystem"].Click()
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	if !component.GuardActive() {
		t.Fatal("dirty MCP item switch must arm the guard")
	}
	if component.mcp.SelectedName != "docs" {
		t.Fatalf("dirty switch changed selection early to %q", component.mcp.SelectedName)
	}
	component.ConfirmDiscard()
	if component.mcp.SelectedName != "filesystem" {
		t.Fatalf("Discard must complete item switch, selected=%q", component.mcp.SelectedName)
	}
}

// A busy session must disable the destructive MCP actions, otherwise a delete
// or reconnect can be issued while the agent is mid-turn.
func TestMCPPanelDisablesActionsWhileBusy(t *testing.T) {
	component := New()
	component.mcp.FormVisible = true
	component.mcp.SelectedName = "github"
	component.mcp.NameEditor.SetText("github")
	component.mcp.CommandEditor.SetText("npx")

	var removed string
	input := MCPInput{
		Integrations: []MCPIntegration{{Name: "github", Command: "npx"}},
		Updating:     true,
		Reconnecting: true,
		Chrome:       mcpTestChrome(),
		OnRemove:     func(name string) { removed = name },
	}
	component.LayoutMCP(mcpTestContext(new(op.Ops)), input)
	if removed != "" {
		t.Fatalf("OnRemove fired while the panel was busy: %q", removed)
	}
}
