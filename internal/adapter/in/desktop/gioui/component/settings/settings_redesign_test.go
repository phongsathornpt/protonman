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

func redesignLayoutContext(router *input.Router, width, height int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
}

func TestSettingsModalCompactContentCallback(t *testing.T) {
	component := New()
	component.Show()
	chrome := agentsTestChrome()
	var compactSeen []bool
	content := func(gtx layout.Context, tab int, compact bool) layout.Dimensions {
		compactSeen = append(compactSeen, compact)
		return layout.Dimensions{Size: image.Pt(10, 10)}
	}
	component.SetActiveTab(GeneralTab)

	var router input.Router
	gtx := redesignLayoutContext(&router, 1180, 800)
	component.Layout(gtx, ViewInput{Chrome: chrome, Content: content})
	gtx = redesignLayoutContext(&router, 800, 700)
	component.Layout(gtx, ViewInput{Chrome: chrome, Content: content})

	if len(compactSeen) < 2 {
		t.Fatalf("content callback calls = %d, want >= 2", len(compactSeen))
	}
	if compactSeen[len(compactSeen)-2] || !compactSeen[len(compactSeen)-1] {
		t.Fatalf("compact callback flags = %v, want wide=false then narrow=true", compactSeen)
	}
}

func TestSettingsUnsavedGuardBlocksCloseAndTabSwitch(t *testing.T) {
	component := New()
	component.Show()
	component.SetActiveTab(ProvidersTab)
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	component.ProviderWidgets().NameEditor.SetText("Acme edited")

	closed := false
	component.RequestClose(func() { closed = true })
	if !component.IsOpen() || !component.GuardActive() || closed {
		t.Fatalf("dirty close must arm guard: open=%v guard=%v closed=%v", component.IsOpen(), component.GuardActive(), closed)
	}
	component.DismissGuard()
	if component.GuardActive() || !component.IsOpen() || !component.ProviderWidgets().FormVisible {
		t.Fatal("Stay must keep the modal and draft open")
	}

	component.RequestClose(func() { closed = true })
	component.ConfirmDiscard()
	if !closed || component.IsOpen() {
		t.Fatalf("Discard must close cleanly: closed=%v open=%v", closed, component.IsOpen())
	}
	if component.ProviderWidgets().FormVisible {
		t.Fatal("Discard must drop the dirty provider form")
	}

	// Tab navigation from a dirty editor arms the guard and waits for Discard.
	component.Show()
	component.SetActiveTab(ProvidersTab)
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	component.ProviderWidgets().NameEditor.SetText("Acme edited again")
	chrome := agentsTestChrome()
	content := func(gtx layout.Context, tab int, compact bool) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(10, 10)}
	}
	var router input.Router
	component.tabButtons[GeneralTab].Click()
	component.Layout(redesignLayoutContext(&router, 1180, 800), ViewInput{Chrome: chrome, Content: content})
	if component.ActiveTab() != ProvidersTab || !component.GuardActive() {
		t.Fatalf("dirty tab switch must pause: tab=%d guard=%v", component.ActiveTab(), component.GuardActive())
	}
	component.ConfirmDiscard()
	if component.ActiveTab() != GeneralTab {
		t.Fatalf("Discard must complete tab switch, tab=%d", component.ActiveTab())
	}
	if component.ProviderWidgets().FormVisible {
		t.Fatal("Discard must clear the provider form before switching tabs")
	}
}

func TestAboutPageActions(t *testing.T) {
	component := New()
	chrome := agentsTestChrome()
	var router input.Router
	gtx := redesignLayoutContext(&router, 900, 600)
	opened := false
	input := AboutInput{Version: "v1.2.3", Chrome: chrome, OnOpenRepo: func() { opened = true }}
	component.LayoutAbout(gtx, input)
	component.aboutRepoButton.Click()
	gtx = redesignLayoutContext(&router, 900, 600)
	component.LayoutAbout(gtx, input)
	if !opened {
		t.Fatal("Open GitHub action did not fire")
	}
	component.LayoutAbout(gtx, input)
	component.aboutCopyButton.Click()
	gtx = redesignLayoutContext(&router, 900, 600)
	component.LayoutAbout(gtx, input)
	if component.aboutCopiedAt.IsZero() {
		t.Fatal("Copy version action did not mark copied state")
	}
}
