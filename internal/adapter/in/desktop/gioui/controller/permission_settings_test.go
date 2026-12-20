//go:build desktop || desktop_gio

package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
)

func TestPermissionSettingsWireConversion(t *testing.T) {
	snapshot := PermissionSettingsSnapshot{
		Mode:          "plan",
		DefaultAction: "ask",
		Rules: []PermissionRuleSnapshot{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf /", PatternMode: "glob"},
		},
		ProtectedPaths: []string{".env"},
		Approval: PermissionApprovalSnapshot{
			SessionGrants:          false,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: false,
		},
	}
	wire := permissionSettingsToWire(snapshot)
	back := permissionSettingsFromWire(wire)
	if back.Mode != "plan" || back.DefaultAction != "ask" || len(back.Rules) != 1 || back.Rules[0].Action != "deny" {
		t.Fatalf("round trip = %#v", back)
	}
	if len(back.ProtectedPaths) != 1 || back.ProtectedPaths[0] != ".env" {
		t.Fatalf("protected paths = %#v", back.ProtectedPaths)
	}
	if back.Approval != snapshot.Approval {
		t.Fatalf("approval = %#v, want %#v", back.Approval, snapshot.Approval)
	}
	clone := clonePermissionSettingsSnapshot(snapshot)
	clone.Rules[0].Pattern = "mutated"
	clone.ProtectedPaths[0] = "mutated"
	if snapshot.Rules[0].Pattern != "rm -rf /" || snapshot.ProtectedPaths[0] != ".env" {
		t.Fatal("clone mutated original snapshot")
	}
}

func TestSavePermissionSettingsRequiresConnectedRuntime(t *testing.T) {
	ctrl := &controller{ctx: context.Background(), permissionSettings: defaultPermissionSettingsSnapshot()}
	if err := ctrl.SavePermissionSettings(defaultPermissionSettingsSnapshot()); err == nil {
		t.Fatal("expected unavailable runtime error")
	}
	if ctrl.permissionSettings.Mode != "ask" {
		t.Fatalf("default mode = %q, want ask", ctrl.permissionSettings.Mode)
	}
	done := make(chan error, 1)
	ctrl.SavePermissionSettingsAsync(defaultPermissionSettingsSnapshot(), func(err error) {
		done <- err
	})
	if err := <-done; err == nil {
		t.Fatal("expected unavailable runtime error from async save")
	}
	if ctrl.permissionSettingsSaving {
		t.Fatal("permissionSettingsSaving should remain false after failed async save")
	}
}

type pipeReadWriteCloser struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (p pipeReadWriteCloser) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p pipeReadWriteCloser) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p pipeReadWriteCloser) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

func TestRefreshPermissionSettingsMarksUnsupportedOnMethodNotFound(t *testing.T) {
	clientToSrvR, clientToSrvW := io.Pipe()
	srvToClientR, srvToClientW := io.Pipe()
	stream := pipeReadWriteCloser{r: srvToClientR, w: clientToSrvW}
	client, err := acpclient.StartStream(context.Background(), stream, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		_ = clientToSrvR.Close()
		_ = srvToClientW.Close()
	})

	callNum := 0
	go func() {
		scanner := bufio.NewScanner(clientToSrvR)
		for scanner.Scan() {
			var req struct {
				ID json.RawMessage `json:"id"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
				return
			}
			callNum++
			var resp []byte
			if callNum == 1 {
				resp, _ = json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32601, "message": "method not found"},
				})
			} else {
				resp, _ = json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"mode":           "plan",
						"defaultAction":  "ask",
						"rules":          []any{},
						"protectedPaths": []string{".env"},
						"approval": map[string]any{
							"sessionGrants":          true,
							"interactiveReview":      true,
							"outsideWorkspaceWrites": true,
						},
					},
				})
			}
			_, _ = srvToClientW.Write(append(resp, '\n'))
		}
	}()

	ctrl := &controller{
		ctx:                context.Background(),
		client:             client,
		connection:         ConnectionConnected,
		permissionSettings: defaultPermissionSettingsSnapshot(),
	}
	ctrl.RefreshPermissionSettings()
	if !ctrl.permissionSettingsUnsupported || ctrl.permissionSettingsLoaded || ctrl.permissionSettingsError != "" {
		t.Fatalf("after -32601: unsupported=%v loaded=%v err=%q", ctrl.permissionSettingsUnsupported, ctrl.permissionSettingsLoaded, ctrl.permissionSettingsError)
	}

	ctrl.RefreshPermissionSettings()
	if ctrl.permissionSettingsUnsupported || !ctrl.permissionSettingsLoaded || ctrl.permissionSettings.Mode != "plan" {
		t.Fatalf("after recovery: unsupported=%v loaded=%v mode=%q", ctrl.permissionSettingsUnsupported, ctrl.permissionSettingsLoaded, ctrl.permissionSettings.Mode)
	}
}
