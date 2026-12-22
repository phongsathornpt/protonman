//go:build desktop_wails

package e2e_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func TestE2EDesktopComposerSkillsAgentsAndImages(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)
	server := newMockLLMServer(t)
	server.SetupWorkspaceConfig(t, home)

	skillDir := filepath.Join(home, ".protonman", "skills", "composer-e2e")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillContent := `---
name: composer-e2e
description: Composer end-to-end verification skill
---
# Composer E2E Skill
Always include marker COMPOSER_E2E_SKILL_MARKER when this skill is active.
`
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillContent), 0o644); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(ws, "composer-shot.png")
	writeE2ETestPNG(t, imagePath)

	t.Setenv("PROTONMAN_BINARY", resolveProtonBinary(t))
	t.Setenv("PROTONMAN_HOME", home)
	t.Setenv("PROTONMAN_GIO_WORKSPACE", ws)

	ctrl := controller.New(context.Background(), func() {}, userstores.MCPIntegrations{}, nil)
	defer ctrl.Close()

	waitUntil := func(what string, condition func(controller.Snapshot) bool) controller.Snapshot {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			snapshot := ctrl.Snapshot()
			if condition(snapshot) {
				return snapshot
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s; last snapshot: connection=%s status=%q sessions=%d",
			what, ctrl.Snapshot().Connection, ctrl.Snapshot().Status, len(ctrl.Snapshot().State.Sessions))
		return controller.Snapshot{}
	}

	waitUntil("ACP connection", func(snapshot controller.Snapshot) bool {
		return snapshot.Connection == controller.ConnectionConnected
	})

	ctrl.NewSession()
	snapshot := waitUntil("session with discovered skill", func(snapshot controller.Snapshot) bool {
		if snapshot.State.ActiveSessionID == "" {
			return false
		}
		session, ok := controller.SessionByID(snapshot.State, snapshot.State.ActiveSessionID, controller.ProtonmanAgentID)
		if !ok {
			return false
		}
		for _, skill := range session.Skills {
			if skill.Name == "composer-e2e" {
				return true
			}
		}
		return false
	})
	sessionID := snapshot.State.ActiveSessionID

	skillState := func(snapshot controller.Snapshot) (desktopstate.SkillState, bool) {
		session, ok := controller.SessionByID(snapshot.State, sessionID, controller.ProtonmanAgentID)
		if !ok {
			return desktopstate.SkillState{}, false
		}
		for _, skill := range session.Skills {
			if skill.Name == "composer-e2e" {
				return skill, true
			}
		}
		return desktopstate.SkillState{}, false
	}
	skill, _ := skillState(snapshot)
	if skill.Active {
		t.Fatal("composer-e2e skill should start inactive")
	}

	ctrl.ToggleSkill(sessionID, "composer-e2e")
	waitUntil("skill toggle active", func(snapshot controller.Snapshot) bool {
		skill, ok := skillState(snapshot)
		return ok && skill.Active
	})

	waitForPrompt := func(expectedText string, requestsBefore int) {
		t.Helper()
		waitUntil("prompt completion "+expectedText, func(snapshot controller.Snapshot) bool {
			if len(server.Requests()) <= requestsBefore {
				return false
			}
			session, ok := controller.SessionByID(snapshot.State, sessionID, controller.ProtonmanAgentID)
			if !ok || controller.SessionBusy(session.Status) {
				return false
			}
			for _, item := range session.Timeline {
				if item.Kind == desktopstate.TimelineAssistant && strings.Contains(item.Text, expectedText) {
					return true
				}
			}
			return false
		})
	}

	server.AddTextResponse("skill-e2e-response")
	skillPrompt, err := controller.ExpandPrompt("confirm skill context", ws, nil)
	if err != nil {
		t.Fatalf("ExpandPrompt(skill): %v", err)
	}
	requestsBefore := len(server.Requests())
	if reason := ctrl.SendExpandedPrompt(skillPrompt); reason != "" {
		t.Fatalf("SendExpandedPrompt(skill) blocked: %s", reason)
	}
	waitForPrompt("skill-e2e-response", requestsBefore)
	requests := server.Requests()
	if len(requests) <= requestsBefore {
		t.Fatal("mock model did not receive skill prompt request")
	}
	if !requestMessagesContain(requests[requestsBefore], "COMPOSER_E2E_SKILL_MARKER") {
		raw, _ := json.Marshal(requests[requestsBefore])
		t.Fatalf("active skill instructions were not sent to the model: %s", raw)
	}

	server.AddTextResponse("agent-image-response")
	agentImagePrompt, err := controller.ExpandPrompt("@strength inspect the attached screenshot", ws, []string{imagePath})
	if err != nil {
		t.Fatalf("ExpandPrompt(@strength+image): %v", err)
	}
	if len(agentImagePrompt.MentionedAgents) != 1 || agentImagePrompt.MentionedAgents[0] != "strength" {
		t.Fatalf("mentioned agents = %#v, want [strength]", agentImagePrompt.MentionedAgents)
	}
	if len(agentImagePrompt.ImagePaths) != 1 || agentImagePrompt.ImagePaths[0] != imagePath {
		t.Fatalf("image paths = %#v, want [%s]", agentImagePrompt.ImagePaths, imagePath)
	}
	requestsBefore = len(server.Requests())
	if reason := ctrl.SendExpandedPrompt(agentImagePrompt); reason != "" {
		t.Fatalf("SendExpandedPrompt(agent+image) blocked: %s", reason)
	}
	waitForPrompt("agent-image-response", requestsBefore)
	requests = server.Requests()
	if len(requests) <= requestsBefore {
		t.Fatal("mock model did not receive agent image request")
	}
	request := requests[requestsBefore]
	if !requestMessagesContain(request, "[Requested Subagent: strength]") {
		raw, _ := json.Marshal(request)
		t.Fatalf("model request missing requested-subagent directive: %s", raw)
	}
	rawRequest, _ := json.Marshal(request)
	if !strings.Contains(string(rawRequest), "data:image/png;base64,") {
		t.Fatalf("model request missing attached image payload: %s", rawRequest)
	}

	server.AddTextResponse("image-only-response")
	imageOnlyPrompt, err := controller.ExpandPrompt("", ws, []string{imagePath})
	if err != nil {
		t.Fatalf("ExpandPrompt(image-only): %v", err)
	}
	if strings.TrimSpace(imageOnlyPrompt.DisplayText) == "" {
		t.Fatal("image-only prompt must carry a non-empty display marker")
	}
	requestsBefore = len(server.Requests())
	if reason := ctrl.SendExpandedPrompt(imageOnlyPrompt); reason != "" {
		t.Fatalf("SendExpandedPrompt(image-only) blocked: %s", reason)
	}
	waitForPrompt("image-only-response", requestsBefore)
	requests = server.Requests()
	rawRequest, _ = json.Marshal(requests[requestsBefore])
	if !strings.Contains(string(rawRequest), "data:image/png;base64,") {
		t.Fatalf("image-only prompt missing image payload: %s", rawRequest)
	}
}
