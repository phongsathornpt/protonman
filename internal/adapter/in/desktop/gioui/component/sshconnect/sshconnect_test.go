//go:build desktop || desktop_gio

package sshconnect

import (
	"errors"
	"image"
	"image/color"
	"sync/atomic"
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

func sshTestContext(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(w, h)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
}

func TestSSHConnectMasterDetailEditSaveConnectAndNew(t *testing.T) {
	comp := New()
	if comp.InDetail() {
		t.Fatal("component should default to List View")
	}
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
		return comp.Layout(sshTestContext(824, 700), input)
	}
	if dims := render(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("list layout dims = %v", dims.Size)
	}
	if comp.InDetail() {
		t.Fatal("initial render must remain on List View")
	}

	// Open profile Detail View from List row Edit button.
	comp.buttonsFor("staging").edit.Click()
	render()
	if !comp.InDetail() || comp.SelectedID() != "staging" {
		t.Fatalf("detail state: inDetail=%v selected=%q", comp.InDetail(), comp.SelectedID())
	}
	if comp.logExpanded {
		t.Fatal("Connection log must start collapsed on connected profile")
	}

	// Toggle Connection log open and closed.
	comp.toggleLogButton.Click()
	render()
	if !comp.logExpanded {
		t.Fatal("Show log button did not expand connection log")
	}
	comp.toggleLogButton.Click()
	render()
	if comp.logExpanded {
		t.Fatal("Hide log button did not collapse connection log")
	}

	// Toggle agent forwarding and verify draft dirty tracking.
	comp.SwitchButton("forward_agent").Click()
	render()
	if !comp.draft.ForwardAgent || !comp.Dirty() {
		t.Fatalf("forward agent switch did not dirty draft: %+v dirty=%v", comp.draft, comp.Dirty())
	}

	// Switch auth to password, toggle visibility eye icon, test connection.
	comp.AuthButton("password").Click()
	render()
	if comp.draft.AuthMethod != "password" || comp.passwordEditor.Mask != '•' {
		t.Fatalf("auth switch state: auth=%q mask=%v", comp.draft.AuthMethod, comp.passwordEditor.Mask)
	}
	comp.togglePassButton.Click()
	render()
	if !comp.showPassword || comp.passwordEditor.Mask != 0 {
		t.Fatalf("eye toggle should reveal password: show=%v mask=%v", comp.showPassword, comp.passwordEditor.Mask)
	}
	comp.passwordEditor.SetText("super-secret")
	render()
	comp.testButton.Click()
	render()
	if tested != 1 || testArgs.id != "staging" || testArgs.password != "super-secret" {
		t.Fatalf("test calls=%d args=%#v", tested, testArgs)
	}

	// Switching back to key resets secret visibility and clears password.
	comp.AuthButton("key").Click()
	render()
	if comp.showPassword || comp.passwordEditor.Mask != '•' || comp.passwordEditor.Text() != "" {
		t.Fatalf("auth switch failed to reset secret state: show=%v mask=%v text=%q", comp.showPassword, comp.passwordEditor.Mask, comp.passwordEditor.Text())
	}
	comp.browseButton.Click()
	render()
	if got := comp.keyEditor.Text(); got != "/home/me/.ssh/id_ed25519" {
		t.Fatalf("key path after browse = %q", got)
	}

	// Save persists edited profile without leaking secrets.
	comp.saveButton.Click()
	render()
	if len(saved) != 2 || saved[1].ID != "staging" || saved[1].AuthMethod != "key" || !saved[1].ForwardAgent {
		t.Fatalf("saved drafts = %#v", saved)
	}
	if saved[1].Password != "" || saved[1].Passphrase != "" {
		t.Fatalf("secrets leaked into saved draft: %#v", saved[1])
	}

	// Primary footer CTA opens active connected session.
	comp.primaryButton.Click()
	render()
	if opened != 1 {
		t.Fatalf("open calls = %d, want 1", opened)
	}

	// Disconnect from Detail status strip.
	comp.disconnectButton.Click()
	render()
	if disconnected != 1 {
		t.Fatalf("disconnect calls = %d, want 1", disconnected)
	}

	// Return to List View and start a new connection.
	comp.backToListButton.Click()
	render()
	if comp.InDetail() {
		t.Fatal("All connections button did not return to List View")
	}
	comp.newButton.Click()
	render()
	if !comp.InDetail() || comp.SelectedID() != "" || comp.nameEditor.Text() != "" {
		t.Fatalf("new connection state: detail=%v id=%q name=%q", comp.InDetail(), comp.SelectedID(), comp.nameEditor.Text())
	}
	comp.nameEditor.SetText("prod-api")
	comp.hostEditor.SetText("prod.example.com")
	comp.userEditor.SetText("deploy")
	comp.keyEditor.SetText("/home/me/.ssh/id_ed25519")
	comp.workspaceEditor.SetText("/srv/prod")
	render()
	comp.primaryButton.Click()
	render()
	if connected != 1 || len(saved) != 3 || saved[2].Name != "prod-api" || comp.SelectedID() != "new-id" {
		t.Fatalf("connect&open connected=%d saved=%#v selected=%q", connected, saved, comp.SelectedID())
	}
}

func TestSSHConnectCompactListAndDetailStates(t *testing.T) {
	comp := New()
	input := Input{
		Chrome: sshTestChrome(),
		Items: []Profile{
			{
				ID: "ok", Name: "staging", Host: "staging.example.com", Port: 22, User: "ubuntu",
				AuthMethod: "agent", RemoteWorkspace: "/srv/app", State: "connected", LatencyMs: 18,
			},
			{
				ID: "busy", Name: "build-node", Host: "build.example.com", Port: 22, User: "ci",
				AuthMethod: "agent", RemoteWorkspace: "/srv/ci", State: "connecting",
			},
			{
				ID: "bad", Name: "legacy", Host: "legacy.example.com", Port: 2222, User: "ops",
				AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/ops",
				State: "failed", Error: "REMOTE HOST IDENTIFICATION HAS CHANGED in known_hosts",
			},
		},
		OnDisconnect: func(string) error { return nil },
		OnConnect:    func(_, _, _ string) error { return nil },
	}
	// Compact List View (< 680dp).
	if dims := comp.Layout(sshTestContext(560, 620), input); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("compact list dims = %v", dims.Size)
	}
	// Failed profile auto-expands Connection log in Detail View.
	comp.EditProfile("bad")
	if dims := comp.Layout(sshTestContext(560, 620), input); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("compact detail dims = %v", dims.Size)
	}
	if !comp.logExpanded {
		t.Fatal("failed profile should auto-expand Connection log")
	}
}

func TestSSHConnectEmptyStateAndNewProfileStability(t *testing.T) {
	comp := New()
	if comp.passwordEditor.Mask == 0 || comp.passphraseEditor.Mask == 0 {
		t.Fatal("password and passphrase editors must mask secret input")
	}
	in := Input{Chrome: sshTestChrome(), Items: nil}
	render := func() { comp.Layout(sshTestContext(824, 700), in) }
	render()
	if comp.InDetail() {
		t.Fatal("empty list should render Empty State in List View")
	}
	comp.emptyNewButton.Click()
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
	if !comp.InDetail() || !comp.loaded || comp.draft.AuthMethod != "password" || !comp.draft.ForwardAgent || comp.draft.KeepAlive {
		t.Fatalf("new profile reset draft: detail=%v loaded=%v draft=%#v", comp.InDetail(), comp.loaded, comp.draft)
	}
	if comp.nameEditor.Text() != "my-box" || comp.hostEditor.Text() != "10.0.0.9" || comp.userEditor.Text() != "root" {
		t.Fatalf("new profile wiped editors: name=%q host=%q user=%q", comp.nameEditor.Text(), comp.hostEditor.Text(), comp.userEditor.Text())
	}
}

func TestSSHConnectInlineFieldErrorsDangerZoneAndGuard(t *testing.T) {
	comp := New()
	deleteErr := errors.New("delete failed")
	saved := 0
	guardCalls := 0
	profile := Profile{
		ID: "p1", Name: "one", Host: "one.example.com", Port: 22, User: "ubuntu",
		AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app",
		KeepAlive: true, State: "disconnected",
	}
	in := Input{
		Chrome:   sshTestChrome(),
		Items:    []Profile{profile},
		OnDelete: func(string) error { return deleteErr },
		OnSave: func(d ProfileDraft) (string, error) {
			saved++
			return d.ID, nil
		},
		GuardBar: func(layout.Context) layout.Dimensions {
			guardCalls++
			return layout.Dimensions{Size: image.Pt(400, 40)}
		},
	}
	render := func() { comp.Layout(sshTestContext(824, 700), in) }
	comp.EditProfile("p1")
	render()
	if guardCalls == 0 {
		t.Fatal("expected GuardBar slot to be rendered in Detail footer")
	}

	// Inline per-field validation populates fieldErrs directly.
	comp.nameEditor.SetText("")
	comp.hostEditor.SetText("bad host")
	comp.portEditor.SetText("70000")
	comp.userEditor.SetText("")
	comp.keyEditor.SetText("")
	comp.workspaceEditor.SetText("relative/path")
	comp.saveButton.Click()
	render()
	if saved != 0 || comp.fieldErrs.name == "" || comp.fieldErrs.host == "" || comp.fieldErrs.port == "" ||
		comp.fieldErrs.user == "" || comp.fieldErrs.key == "" || comp.fieldErrs.workspace == "" {
		t.Fatalf("expected all inline field errors without saving: saved=%d errs=%+v", saved, comp.fieldErrs)
	}

	// Fixing fields clears inline errors automatically.
	comp.nameEditor.SetText("one")
	comp.hostEditor.SetText("one.example.com")
	comp.portEditor.SetText("22")
	comp.userEditor.SetText("ubuntu")
	comp.keyEditor.SetText("~/.ssh/id_ed25519")
	comp.workspaceEditor.SetText("/srv/app")
	render()
	if comp.fieldErrs.any() {
		t.Fatalf("expected field errors cleared after valid edits, got %+v", comp.fieldErrs)
	}

	// 2-step Danger Zone confirmation: step 1 arms, Escape cancels, step 2 deletes.
	comp.deleteButton.Click()
	render()
	if comp.confirmDeleteID != "p1" {
		t.Fatalf("confirmDeleteID = %q, want p1", comp.confirmDeleteID)
	}
	if !comp.HandleEscape() || comp.confirmDeleteID != "" {
		t.Fatalf("HandleEscape should cancel delete confirmation: confirm=%q", comp.confirmDeleteID)
	}
	comp.deleteButton.Click()
	render()
	comp.confirmDeleteButton.Click()
	render()
	if comp.localError != "delete failed" || !comp.logExpanded {
		t.Fatalf("delete error should show and auto-expand log: err=%q logExpanded=%v", comp.localError, comp.logExpanded)
	}

	// Successful delete of last profile returns cleanly to Empty State List View.
	deleteErr = nil
	comp.deleteButton.Click()
	render()
	comp.confirmDeleteButton.Click()
	render()
	if comp.InDetail() || comp.selectedID != "" || !comp.loaded {
		t.Fatalf("delete last profile left stale state: detail=%v id=%q loaded=%v", comp.InDetail(), comp.selectedID, comp.loaded)
	}

	// Dirty back guard (standalone fallback without OnRequestBack or GuardBar).
	in.GuardBar = nil
	comp.EditProfile("p1")
	render()
	comp.hostEditor.SetText("dirty.example.com")
	render()
	comp.backToListButton.Click()
	render()
	if !comp.InDetail() || comp.pendingAction == nil {
		t.Fatalf("dirty back should prompt: detail=%v pending=%v", comp.InDetail(), comp.pendingAction != nil)
	}
	comp.stayButton.Click()
	render()
	if !comp.InDetail() || comp.pendingAction != nil {
		t.Fatalf("Stay should keep Detail open: detail=%v", comp.InDetail())
	}
	comp.backToListButton.Click()
	render()
	comp.discardButton.Click()
	render()
	if comp.InDetail() {
		t.Fatal("Discard should return to List View")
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
	render := func() { comp.Layout(sshTestContext(824, 700), in) }
	comp.EditProfile("p1")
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
	comp.testButton.Click()
	render()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 in-flight test call, got %d", got)
	}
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

func TestSSHConnectAuthSwitchClearsSecretsAndHostKeyFixCommand(t *testing.T) {
	comp := New()
	in := Input{
		Chrome: sshTestChrome(),
		Error:  "old upstream error",
		Items: []Profile{{
			ID: "p1", Name: "one", Host: "one.example.com", Port: 22, User: "ubuntu",
			AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app",
		}},
	}
	render := func() { comp.Layout(sshTestContext(824, 700), in) }
	comp.EditProfile("p1")
	render()
	comp.passphraseEditor.SetText("secret-phrase")
	comp.AuthButton("password").Click()
	render()
	if comp.passphraseEditor.Text() != "" || comp.dismissedError != "old upstream error" {
		t.Fatalf("auth switch failed to clear secret/error: pp=%q dismissed=%q", comp.passphraseEditor.Text(), comp.dismissedError)
	}
	comp.AuthButton("key").Click()
	render()
	if comp.keyEditor.Text() != "~/.ssh/id_ed25519" {
		t.Fatalf("expected key path preserved, got %q", comp.keyEditor.Text())
	}

	if got := hostKeyMismatchCommand("staging.example.com", 22, "Host key verification failed"); got != "ssh-keygen -R staging.example.com" {
		t.Fatalf("hostKeyMismatchCommand port 22 = %q", got)
	}
	if got := hostKeyMismatchCommand("legacy.example.com", 2222, "known_hosts mismatch"); got != "ssh-keygen -R [legacy.example.com]:2222" {
		t.Fatalf("hostKeyMismatchCommand port 2222 = %q", got)
	}
	if got := hostKeyMismatchCommand("bad;rm -rf /", 22, "known_hosts mismatch"); got != "" {
		t.Fatalf("unsafe host must return empty command, got %q", got)
	}
	if got := hostKeyMismatchCommand("ok.example.com", 22, "connection refused"); got != "" {
		t.Fatalf("non-hostkey error must return empty command, got %q", got)
	}
}
