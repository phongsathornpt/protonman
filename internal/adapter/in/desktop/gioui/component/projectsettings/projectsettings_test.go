//go:build desktop || desktop_gio

package projectsettings

import (
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func testChrome() uikit.Chrome {
	theme := material.NewTheme()
	return uikit.Chrome{
		Colors:   uikit.ColorsForMode("mocha"),
		Material: theme,
		Label: func(gtx layout.Context, value string, size unit.Sp, weight font.Weight, tint color.NRGBA, maxLines int) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			paint.ColorOp{Color: tint}.Add(gtx.Ops)
			return widget.Label{MaxLines: maxLines}.Layout(gtx, theme.Shaper, font.Font{Weight: weight}, size, value, macro.Stop())
		},
		ActionIcon: func(gtx layout.Context, icon uikit.Icon, size unit.Dp, tint color.NRGBA) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Dp(size), gtx.Dp(size))}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, _ color.NRGBA, _ int, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		MonoFont: func(weight font.Weight) font.Font { return font.Font{Weight: weight} },
	}
}

func testContext() layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1280, 900)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
}

func TestProjectSettingsComponentEditsAddsRemovesAndSaves(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	frontend := filepath.Join(t.TempDir(), "frontend")
	projects := []Project{{
		ID:           "project-1",
		WorkspaceKey: "workspace-7f9c2a",
		Name:         "design-review",
		Folders: []Folder{{
			Path: root, Label: "Workspace", Description: "ACP cwd · project root", Primary: true, Available: true,
		}},
	}}
	var saves []Draft
	var applies []bool
	var selected, backs, closes int
	comp := New()
	chrome := testChrome()
	input := Input{
		Chrome:          chrome,
		Projects:        projects,
		ActiveProjectID: "project-1",
		OnSelectProject: func(string) { selected++ },
		OnBack:          func() { backs++ },
		OnClose:         func() { closes++ },
		OnSave: func(draft Draft, apply bool) error {
			saves = append(saves, draft)
			applies = append(applies, apply)
			return nil
		},
	}
	layoutOnce := func() layout.Dimensions {
		return comp.Layout(testContext(), input)
	}
	if dims := layoutOnce(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("layout dims = %v", dims.Size)
	}
	if got := comp.draft(); got.WorkspaceKey != "workspace-7f9c2a" || len(got.Folders) != 1 {
		t.Fatalf("initial draft = %#v", got)
	}

	// Edit the project name.
	comp.nameEditor.SetText("design-review-v2")
	// Open the add-folder form.
	comp.addButton.Click()
	layoutOnce()
	if !comp.showAdd {
		t.Fatal("Add folder path did not reveal the editor")
	}
	comp.addPathEditor.SetText(frontend)
	comp.newFolderLabelButton("Frontend").Click()
	layoutOnce()
	if comp.addLabel != "Frontend" {
		t.Fatalf("add folder label = %q", comp.addLabel)
	}
	comp.addConfirmButton.Click()
	layoutOnce()
	draft := comp.draft()
	if len(draft.Folders) != 2 || draft.Folders[1].Path != frontend || draft.Folders[1].Label != "Frontend" {
		t.Fatalf("after add draft = %#v", draft)
	}
	if !comp.Dirty() {
		t.Fatal("draft should be dirty after edits")
	}

	// Change the new folder's role through the inline role menu.
	widgets := comp.folderWidgets(frontend)
	widgets.roleButton.Click()
	layoutOnce()
	if comp.roleMenuKey != frontend {
		t.Fatalf("role menu key = %q, want %q", comp.roleMenuKey, frontend)
	}
	layoutOnce()
	widgets.labelButtons["Backend"].Click()
	layoutOnce()
	if got := comp.draft().Folders[1].Label; got != "Backend" {
		t.Fatalf("folder label after role change = %q", got)
	}

	// Remove the secondary folder.
	widgets.removeButton.Click()
	layoutOnce()
	if got := len(comp.draft().Folders); got != 1 {
		t.Fatalf("folders after remove = %d, want 1", got)
	}

	// Add an invalid relative path and verify it is rejected without mutating.
	comp.addButton.Click()
	layoutOnce()
	comp.addPathEditor.SetText("relative/folder")
	comp.addConfirmButton.Click()
	layoutOnce()
	if comp.addError == "" || len(comp.draft().Folders) != 1 {
		t.Fatalf("invalid add error=%q folders=%d", comp.addError, len(comp.draft().Folders))
	}

	// Save keeps the modal open; Save & Apply passes apply=true.
	comp.saveButton.Click()
	layoutOnce()
	if len(saves) != 1 || applies[0] || saves[0].Name != "design-review-v2" {
		t.Fatalf("save callbacks = %#v applies=%v", saves, applies)
	}
	if comp.Dirty() {
		t.Fatal("successful save should clear dirty state")
	}
	comp.applyButton.Click()
	layoutOnce()
	if len(saves) != 2 || !applies[1] {
		t.Fatalf("apply callbacks = %#v applies=%v", saves, applies)
	}

	// Back closes through the shell callback.
	comp.backButton.Click()
	layoutOnce()
	if backs != 1 {
		t.Fatalf("back callbacks = %d", backs)
	}
	if selected != 0 || closes != 0 {
		t.Fatalf("unexpected callbacks selected=%d closes=%d", selected, closes)
	}
}

func TestProjectSettingsComponentPreservesDirtyDraftOnSnapshotUpdate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	comp := New()
	input := Input{
		Chrome:          testChrome(),
		ActiveProjectID: "project-1",
		Projects: []Project{{
			ID: "project-1", WorkspaceKey: "project-1", Name: "Original",
			Folders: []Folder{{Path: root, Primary: true, Available: true}},
		}},
	}
	comp.Layout(testContext(), input)
	comp.nameEditor.SetText("Local draft")
	// Availability refresh arrives with a new snapshot while editing.
	input.Projects[0].Folders[0].Available = false
	comp.Layout(testContext(), input)
	if comp.nameEditor.Text() != "Local draft" {
		t.Fatalf("dirty name draft overwritten by snapshot: %q", comp.nameEditor.Text())
	}

	// A different active project always reloads even when the old draft is dirty.
	other := filepath.Join(t.TempDir(), "other")
	input.ActiveProjectID = "project-2"
	input.Projects = append(input.Projects, Project{
		ID: "project-2", WorkspaceKey: "project-2", Name: "Other",
		Folders: []Folder{{Path: other, Primary: true, Available: true}},
	})
	comp.Layout(testContext(), input)
	if comp.nameEditor.Text() != "Other" || comp.activeProjectID != "project-2" {
		t.Fatalf("active project switch did not reload: name=%q active=%q", comp.nameEditor.Text(), comp.activeProjectID)
	}
	if !strings.Contains(projectMonogram("design-review"), "DR") || projectMonogram("workspace-ui") != "WU" {
		t.Fatalf("monograms = %q / %q", projectMonogram("design-review"), projectMonogram("workspace-ui"))
	}
}
