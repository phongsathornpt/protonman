package acp

import (
	"context"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestSessionSkillsAndToggle(t *testing.T) {
	ctx := context.Background()

	skillReg := skill.NewRegistry(
		skill.Skill{
			Name:        "test-skill",
			Description: "a skill for testing",
			Scope:       skill.ScopeProject,
			Resources:   []string{"ref.txt"},
		},
		skill.Skill{
			Name:        "another-skill",
			Description: "another skill",
			Scope:       skill.ScopeUser,
		},
	)

	var savedWorkDir string
	var savedSkills []string
	saver := func(workDir string, activeSkills []string) error {
		savedWorkDir = workDir
		savedSkills = activeSkills
		return nil
	}

	registry := newTestRegistrar()
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	service, err := toolcall.NewService(registry, policy)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	server, err := New(
		service,
		registry,
		nil,
		WithSkills(skillReg, saver),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	sessionID := "session-skill-test"
	sess, err := server.newSession(ctx, sessionID, "/tmp/testdir", nil)
	if err != nil {
		t.Fatalf("newSession() error = %v", err)
	}
	server.mu.Lock()
	server.sessions[sessionID] = sess
	server.mu.Unlock()

	// 1. Get initial skills
	res, err := server.sessionSkills(ctx, sessionID)
	if err != nil {
		t.Fatalf("sessionSkills() error = %v", err)
	}
	if len(res.Skills) != 2 {
		t.Fatalf("expected 2 skills, got %d", len(res.Skills))
	}
	for _, s := range res.Skills {
		if s.Active {
			t.Fatalf("skill %s should initially be inactive", s.Name)
		}
	}

	// 2. Toggle test-skill on
	toggleRes, err := server.sessionSkillToggle(ctx, ProtonmanSessionSkillToggleParams{
		SessionID: sessionID,
		Name:      "test-skill",
	})
	if err != nil {
		t.Fatalf("sessionSkillToggle() error = %v", err)
	}
	if !toggleRes.Active {
		t.Fatalf("expected test-skill to be active after toggle")
	}
	if savedWorkDir != "/tmp/testdir" {
		t.Fatalf("savedWorkDir = %q, want /tmp/testdir", savedWorkDir)
	}
	if len(savedSkills) != 1 || savedSkills[0] != "test-skill" {
		t.Fatalf("savedSkills = %v, want [test-skill]", savedSkills)
	}

	// 3. Inspect again to verify active status
	res, err = server.sessionSkills(ctx, sessionID)
	if err != nil {
		t.Fatalf("sessionSkills() error = %v", err)
	}
	var foundActive bool
	for _, s := range res.Skills {
		if s.Name == "test-skill" && s.Active {
			foundActive = true
		}
	}
	if !foundActive {
		t.Fatalf("test-skill not reported as active in sessionSkills")
	}

	// 4. Toggle test-skill off
	toggleRes, err = server.sessionSkillToggle(ctx, ProtonmanSessionSkillToggleParams{
		SessionID: sessionID,
		Name:      "test-skill",
	})
	if err != nil {
		t.Fatalf("sessionSkillToggle() off error = %v", err)
	}
	if toggleRes.Active {
		t.Fatalf("expected test-skill to be inactive after second toggle")
	}
	if len(savedSkills) != 0 {
		t.Fatalf("savedSkills = %v, want empty", savedSkills)
	}
}

func TestSessionSkillsSlashCommands(t *testing.T) {
	ctx := context.Background()
	skillReg := skill.NewRegistry(
		skill.Skill{Name: "caveman", Description: "Concise replies", Scope: skill.ScopeUser},
		skill.Skill{Name: "ui-ux-pro-max", Description: "Design guide", Scope: skill.ScopeProject},
	)
	registry := newTestRegistrar()
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	service, err := toolcall.NewService(registry, policy)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	server, err := New(service, registry, nil, WithSkills(skillReg, nil))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sess, err := server.newSession(ctx, "s-slash-skills", "/tmp/work", nil)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}

	var notes []string
	notify := func(n RPCNotification) error {
		params, _ := n.Params.(map[string]any)
		upd, _ := params["update"].(map[string]any)
		content, _ := upd["content"].(map[string]any)
		if text, ok := content["text"].(string); ok {
			notes = append(notes, text)
		}
		return nil
	}

	handled, _, err := sess.handleSlashCommand(ctx, domain.Message{}, "/skills", notify)
	if !handled || err != nil {
		t.Fatalf("/skills handled=%v err=%v", handled, err)
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "caveman") || !strings.Contains(notes[0], "ui-ux-pro-max") {
		t.Fatalf("/skills output unexpected: %#v", notes)
	}

	handled, _, err = sess.handleSlashCommand(ctx, domain.Message{}, "/skill caveman", notify)
	if !handled || err != nil {
		t.Fatalf("/skill caveman handled=%v err=%v", handled, err)
	}
	if !skillReg.IsActivated("caveman") {
		t.Fatal("expected caveman to be activated by /skill caveman")
	}

	handled, _, err = sess.handleSlashCommand(ctx, domain.Message{}, "/skills toggle caveman", notify)
	if !handled || err != nil {
		t.Fatalf("/skills toggle handled=%v err=%v", handled, err)
	}
	if skillReg.IsActivated("caveman") {
		t.Fatal("expected caveman to be deactivated by /skills toggle caveman")
	}

	if handled, _, err := sess.handleSlashCommand(ctx, domain.Message{}, "/skill missing", notify); !handled || err == nil {
		t.Fatalf("expected error for missing skill, handled=%v err=%v", handled, err)
	}
}
