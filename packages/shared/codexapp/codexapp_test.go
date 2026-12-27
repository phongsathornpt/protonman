package codexapp

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCodexAppHelpers(t *testing.T) {
	if got := ParseVersion("protonman-desktop/0.180.0 (darwin arm64)"); got != "0.180.0" {
		t.Fatalf("ParseVersion = %q, want 0.180.0", got)
	}
	ap, sm, sp := PolicyForMode("plan")
	if ap != "on-request" || sm != "read-only" || sp["type"] != "readOnly" {
		t.Fatalf("plan policy = (%q, %q, %v)", ap, sm, sp)
	}
	title, locs, diff := FormatChanges([]FileChange{{Path: "a.go", Diff: "@@ -1 +1 @@\n-x\n+y"}})
	if title != "edit a.go" || len(locs) != 1 || !strings.HasPrefix(diff, "--- a/a.go\n+++ b/a.go\n") {
		t.Fatalf("FormatChanges = (%q, %v, %q)", title, locs, diff)
	}
	in := BuildUserInput([]PromptBlock{{Type: "text", Text: "hi"}, {Type: "image", MimeType: "image/png", Data: "AAAA"}})
	if len(in) != 2 || in[1]["url"] != "data:image/png;base64,AAAA" {
		t.Fatalf("BuildUserInput = %#v", in)
	}
}

func TestCodexAppHelperProcess(t *testing.T) {
	if os.Getenv("PROTONMAN_CODEXAPP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		if msg.Method == "ping" {
			b, _ := json.Marshal(map[string]any{"id": msg.ID, "result": map[string]any{"ok": true}})
			_, _ = os.Stdout.Write(append(b, '\n'))
		}
	}
	os.Exit(0)
}

func TestClientCallOmitsJSONRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := StartCommand(ctx, CommandSpec{
		Path: os.Args[0],
		Args: []string{"-test.run=TestCodexAppHelperProcess"},
		Env:  []string{"PROTONMAN_CODEXAPP_HELPER=1"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var res struct {
		OK bool `json:"ok"`
	}
	if err := c.Call(ctx, "ping", map[string]any{}, &res); err != nil || !res.OK {
		t.Fatalf("ping = %+v err=%v", res, err)
	}
}
