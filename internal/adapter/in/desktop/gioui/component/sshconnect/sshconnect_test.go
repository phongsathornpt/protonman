//go:build desktop || desktop_gio

package sshconnect

import (
	"image"
	"image/color"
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
	if comp.draft.AuthMethod != "password" || comp.draft.PrivateKeyPath != "" {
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
	if len(saved) != 1 || saved[0].ID != "staging" || saved[0].AuthMethod != "key" || !saved[0].ForwardAgent {
		t.Fatalf("saved drafts = %#v", saved)
	}
	if saved[0].Password != "" || saved[0].Passphrase != "" {
		t.Fatalf("secrets leaked into saved draft: %#v", saved[0])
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
	comp.workspaceEditor.SetText("/srv/prod")
	render()
	comp.footerConnectButton.Click()
	render()
	if connected != 1 || len(saved) != 2 || saved[1].Name != "prod-api" || comp.SelectedID() != "new-id" {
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
