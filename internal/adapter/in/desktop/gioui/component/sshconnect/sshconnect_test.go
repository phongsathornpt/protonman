//go:build desktop || desktop_gio

package sshconnect

import (
	"errors"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func sshTestChrome() uikit.Chrome {
	theme := material.NewTheme()
	return uikit.Chrome{
		Colors:   uikit.ColorsForMode("mocha"),
		Material: theme,
		Label: func(gtx layout.Context, value string, size unit.Sp, weight font.Weight, tint color.NRGBA, maxLines int) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			paint.ColorOp{Color: tint}.Add(gtx.Ops)
			return widget.Label{MaxLines: maxLines}.Layout(gtx, theme.Shaper, font.Font{Weight: weight}, size, value, macro.Stop())
		},
		ActionIcon: func(gtx layout.Context, _ uikit.Icon, size unit.Dp, _ color.NRGBA) layout.Dimensions {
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

func sshTestContext() layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1280, 900)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
}

func TestSSHConnectComponentEditsPersistsAndConnects(t *testing.T) {
	comp := New()
	profile := Profile{
		ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
		AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app/design-review",
		KeepAlive: true, State: "connected", LatencyMs: 42, AuthMethodLabel: "publickey",
		HostKey: "SHA256:8f2c…a91d", ConnectedAt: time.Now().Add(-time.Minute),
		Logs: []LogEntry{{Text: "Connected to ubuntu@staging.example.com:22"}, {Text: "Host key verified (SHA256:8f2c…a91d)"}},
	}
	var saved []ProfileDraft
	var tested, connected, disconnected, opened int
	var testArgs struct{ id, password, passphrase string }
	input := Input{
		Chrome: sshTestChrome(),
		Items:  []Profile{profile},
		OnSave: func(draft ProfileDraft) (string, error) {
			saved = append(saved, draft)
			if draft.ID == "" {
				return "new-id", nil
			}
			return draft.ID, nil
		},
		OnTest: func(id, password, passphrase string) error {
			tested++
			testArgs.id, testArgs.password, testArgs.passphrase = id, password, passphrase
			return nil
		},
		OnConnect: func(id, password, passphrase string) error {
			connected++
			return nil
		},
		OnDisconnect: func(id string) error {
			disconnected++
			return nil
		},
		OnOpenSession: func(id string) error {
			opened++
			return nil
		},
		OnBrowseKey: func() (string, error) { return "/home/me/.ssh/id_ed25519", nil },
	}
	render := func() layout.Dimensions {
		return comp.Layout(sshTestContext(), input)
	}
	if dims := render(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("layout dims = %v", dims.Size)
	}
	if comp.SelectedID() != "staging" {
		t.Fatalf("selected id = %q", comp.SelectedID())
	}

	// Toggle agent forwarding and verify the draft tracks it.
	comp.SwitchButton("forward_agent").Click()
	render()
	if !comp.draft.ForwardAgent {
		t.Fatal("forward agent switch did not toggle draft")
	}

	// Switch auth to password and test the connection with an ephemeral secret.
	comp.AuthButton("password").Click()
	render()
	if comp.draft.AuthMethod != "password" {
		t.Fatalf("auth switch draft = %#v", comp.draft)
	}
	comp.passwordEditor.SetText("super-secret")
	render()
	comp.testButton.Click()
	render()
	if tested != 1 || testArgs.id != "staging" || testArgs.password != "super-secret" {
		t.Fatalf("test calls=%d args=%#v", tested, testArgs)
	}

	// Browse private key back to key auth.
	comp.AuthButton("key").Click()
	render()
	comp.browseButton.Click()
	render()
	if got := comp.keyEditor.Text(); got != "/home/me/.ssh/id_ed25519" {
		t.Fatalf("key path after browse = %q", got)
	}

	// Save persists the edited profile.
	comp.saveButton.Click()
	render()
	if len(saved) != 2 || saved[1].ID != "staging" || saved[1].AuthMethod != "key" || !saved[1].ForwardAgent {
		t.Fatalf("saved drafts = %#v", saved)
	}
	if saved[1].Password != "" || saved[1].Passphrase != "" {
		t.Fatalf("secrets leaked into saved draft: %#v", saved[1])
	}

	// Remote workspace open action routes through the binding.
	comp.openButton.Click()
	render()
	if opened != 1 {
		t.Fatalf("open calls = %d", opened)
	}

	// New connection resets the draft and footer Connect & Open both saves and
	// connects the new profile.
	comp.newButton.Click()
	render()
	if comp.SelectedID() != "" || comp.draft.ID != "" {
		t.Fatalf("new connection draft = %#v", comp.draft)
	}
	comp.nameEditor.SetText("prod-api")
	comp.hostEditor.SetText("prod.example.com")
	comp.userEditor.SetText("deploy")
	comp.keyEditor.SetText("/home/me/.ssh/id_ed25519")
	comp.workspaceEditor.SetText("/srv/prod")
	render()
	comp.footerConnectButton.Click()
	render()
	if connected != 1 || len(saved) != 3 || saved[2].Name != "prod-api" || comp.SelectedID() != "new-id" {
		t.Fatalf("connect&open connected=%d saved=%#v selected=%q", connected, saved, comp.SelectedID())
	}
	if disconnected != 0 {
		t.Fatalf("disconnect calls = %d", disconnected)
	}
}

func TestSSHConnectDisconnectAndCompactLayout(t *testing.T) {
	comp := New()
	input := Input{
		Chrome: sshTestChrome(),
		Items: []Profile{{
			ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
			AuthMethod: "agent", RemoteWorkspace: "/srv/app", State: "connected",
		}},
		OnDisconnect: func(id string) error { return nil },
	}
	var ops op.Ops
	compact := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(800, 620)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
	if dims := comp.Layout(compact, input); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("compact dims = %v", dims.Size)
	}
	comp.disconnectButton.Click()
	comp.Layout(sshTestContext(), input)
	if comp.localError != "" {
		t.Fatalf("disconnect error = %q", comp.localError)
	}
}

func TestSSHConnectEmptyStateDoesNotResetAcrossFrames(t *testing.T) {
	comp := New()
	if comp.passwordEditor.Mask == 0 || comp.passphraseEditor.Mask == 0 {
		t.Fatal("password and passphrase editors must mask secret input")
	}
	in := Input{Chrome: sshTestChrome(), Items: nil}
	render := func() { comp.Layout(sshTestContext(), in) }
	render()
	comp.nameEditor.SetText("my-box")
	comp.hostEditor.SetText("10.0.0.9")
	comp.userEditor.SetText("root")
	comp.AuthButton("password").Click()
	comp.SwitchButton("forward_agent").Click()
	comp.SwitchButton("keep_alive").Click()
	render()
	render()
	render()
	if !comp.loaded || comp.draft.AuthMethod != "password" || !comp.draft.ForwardAgent || comp.draft.KeepAlive {
		t.Fatalf("empty state reset draft: loaded=%v draft=%#v", comp.loaded, comp.draft)
	}
	if comp.nameEditor.Text() != "my-box" || comp.hostEditor.Text() != "10.0.0.9" || comp.userEditor.Text() != "root" {
		t.Fatalf("empty state wiped editors: name=%q host=%q user=%q", comp.nameEditor.Text(), comp.hostEditor.Text(), comp.userEditor.Text())
	}
}

func TestSSHConnectValidationDirtyGuardDeleteAndScrim(t *testing.T) {
	comp := New()
	closed := 0
	deleteErr := errors.New("delete failed")
	saved := 0
	profile := Profile{
		ID: "p1", Name: "one", Host: "one.example.com", Port: 22, User: "ubuntu",
		AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app",
		KeepAlive: true, State: "disconnected",
	}
	in := Input{
		Chrome:   sshTestChrome(),
		Items:    []Profile{profile},
		OnClose:  func() { closed++ },
		OnDelete: func(string) error { return deleteErr },
		OnSave: func(d ProfileDraft) (string, error) {
			saved++
			return d.ID, nil
		},
	}
	var router input.Router
	render := func() {
		gtx := sshTestContext()
		gtx.Source = router.Source()
		comp.Layout(gtx, in)
		router.Frame(gtx.Ops)
	}
	render()

	// Strict port validation rejects non-numeric and out-of-range ports.
	comp.portEditor.SetText("abc")
	comp.saveButton.Click()
	render()
	if comp.localError == "" || saved != 0 {
		t.Fatalf("invalid port should error without saving: err=%q saved=%d", comp.localError, saved)
	}
	comp.portEditor.SetText("70000")
	comp.saveButton.Click()
	render()
	if comp.localError == "" || saved != 0 {
		t.Fatalf("out-of-range port should error without saving: err=%q saved=%d", comp.localError, saved)
	}
	comp.portEditor.SetText("22")
	comp.workspaceEditor.SetText("relative/path")
	comp.saveButton.Click()
	render()
	if comp.localError == "" || saved != 0 {
		t.Fatalf("relative workspace should error without saving: err=%q saved=%d", comp.localError, saved)
	}
	comp.workspaceEditor.SetText("/srv/app")

	// Delete surfaces errors cleanly.
	comp.deleteButton.Click()
	render()
	if comp.localError != "delete failed" {
		t.Fatalf("delete error = %q, want delete failed", comp.localError)
	}

	// Saving preserves ephemeral passphrase.
	comp.passphraseEditor.SetText("my-passphrase")
	comp.hostEditor.SetText("two.example.com")
	comp.saveButton.Click()
	render()
	render()
	if comp.passphraseEditor.Text() != "my-passphrase" {
		t.Fatalf("save cleared passphrase: %q", comp.passphraseEditor.Text())
	}

	// Dirty close shows Stay/Discard instead of silently closing.
	comp.hostEditor.SetText("dirty.example.com")
	render()
	comp.closeButton.Click()
	render()
	if closed != 0 || comp.pendingAction == nil {
		t.Fatalf("dirty close should prompt: closed=%d pending=%v", closed, comp.pendingAction != nil)
	}
	comp.stayButton.Click()
	render()
	if closed != 0 || comp.pendingAction != nil {
		t.Fatalf("Stay should keep modal open: closed=%d", closed)
	}
	comp.closeButton.Click()
	render()
	comp.discardButton.Click()
	render()
	if closed != 1 {
		t.Fatalf("Discard should close modal: closed=%d", closed)
	}

	// Clean scrim pointer click closes the modal.
	comp.hostEditor.SetText("two.example.com")
	comp.pendingAction = nil
	render()
	pos := f32.Pt(10, 10)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pos})
	render()
	router.Queue(pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Position: pos})
	render()
	router.Queue(pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Position: pos})
	render()
	render()
	if closed != 2 {
		t.Fatalf("scrim click should close clean modal: closed=%d dirty=%v", closed, comp.dirty)
	}

	// Deleting the last profile resets cleanly to an empty editable form.
	deleteErr = nil
	comp.deleteButton.Click()
	render()
	if comp.selectedID != "" || !comp.loaded || comp.nameEditor.Text() != "" {
		t.Fatalf("delete last profile left stale state: id=%q loaded=%v name=%q", comp.selectedID, comp.loaded, comp.nameEditor.Text())
	}
}

func TestSSHConnectAsyncPreventsDoubleClickAndDropsStaleResult(t *testing.T) {
	comp := New()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	woke := make(chan struct{}, 1)
	var calls atomic.Int32
	in := Input{
		Chrome: sshTestChrome(),
		Async:  true,
		OnWake: func() {
			select {
			case woke <- struct{}{}:
			default:
			}
		},
		Items: []Profile{{
			ID: "p1", Name: "one", Host: "one.example.com", Port: 22, User: "ubuntu",
			AuthMethod: "agent", RemoteWorkspace: "/srv/app", State: "disconnected",
		}},
		OnTest: func(_, _, _ string) error {
			calls.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			return errors.New("stale failure")
		},
	}
	render := func() { comp.Layout(sshTestContext(), in) }
	render()
	comp.testButton.Click()
	render()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("async OnTest did not start")
	}
	if comp.busyAction != "testing" {
		t.Fatalf("busyAction = %q, want testing", comp.busyAction)
	}
	// Second click while busy must be ignored.
	comp.testButton.Click()
	render()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 in-flight test call, got %d", got)
	}
	// Resetting before completion must drop the stale failure and still wake the UI.
	comp.Reset()
	close(release)
	select {
	case <-woke:
	case <-time.After(time.Second):
		t.Fatal("async completion did not invoke OnWake")
	}
	render()
	if comp.localError != "" || comp.busyAction != "" {
		t.Fatalf("stale async result leaked after Reset: err=%q busy=%q", comp.localError, comp.busyAction)
	}
}

func TestSSHConnectAuthSwitchClearsSecretsAndDismissesInputError(t *testing.T) {
	comp := New()
	in := Input{
		Chrome: sshTestChrome(),
		Error:  "old upstream error",
		Items: []Profile{{
			ID: "p1", Name: "one", Host: "one.example.com", Port: 22, User: "ubuntu",
			AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app",
		}},
	}
	render := func() { comp.Layout(sshTestContext(), in) }
	render()
	comp.passphraseEditor.SetText("secret-phrase")
	comp.AuthButton("password").Click()
	render()
	if comp.passphraseEditor.Text() != "" || comp.dismissedError != "old upstream error" {
		t.Fatalf("auth switch failed to clear secret/error: pp=%q dismissed=%q", comp.passphraseEditor.Text(), comp.dismissedError)
	}
	// Key path stays preserved if toggling back to key.
	comp.AuthButton("key").Click()
	render()
	if comp.keyEditor.Text() != "~/.ssh/id_ed25519" {
		t.Fatalf("expected key path preserved, got %q", comp.keyEditor.Text())
	}
}
