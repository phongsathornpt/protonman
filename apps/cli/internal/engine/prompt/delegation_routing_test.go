package prompt

import (
	"strings"
	"testing"
)

func TestDelegationProtocolDefinesExplicitRouting(t *testing.T) {
	section := delegationSection(Spec{})
	for _, want := range []string{
		"target is already known",
		"simple and directed",
		"small localized edit",
		"available subagents",
		"general for multi-step implementation/research",
		"explore for read-only repository search",
		"one active owner",
		"do not independently repeat the same investigation",
		"continue only parent work that is independent",
	} {
		if !strings.Contains(section, want) {
			t.Fatalf("delegation protocol missing routing contract %q:\n%s", want, section)
		}
	}
}

func TestDelegationProtocolKeepsBackgroundRuntimeOwnership(t *testing.T) {
	section := delegationSection(Spec{})
	for _, want := range []string{
		"always runs in the background",
		"returns immediately with a sessionID",
		"Background subagents do not block parent completion",
		"delivered automatically by the runtime",
		"Do not sleep, poll, or proactively check",
		"<background-result kind=\"subagent\">",
		"Use the wait tool only when",
		"use cancel with the background id",
		"same sessionID",
		"primary agent owns integration and final verification",
	} {
		if !strings.Contains(section, want) {
			t.Fatalf("delegation protocol lost runtime lifecycle contract %q:\n%s", want, section)
		}
	}
	for _, legacy := range []string{"action=spawn", "action=wait", "optional=true", "dependsOn", "action=resume"} {
		if strings.Contains(section, legacy) {
			t.Fatalf("delegation protocol retained legacy action contract %q:\n%s", legacy, section)
		}
	}
}

func TestDelegationProtocolRemainsCompact(t *testing.T) {
	const maxBytes = 6000
	if got := len(delegationSection(Spec{})); got > maxBytes {
		t.Fatalf("delegation protocol = %d bytes, want <= %d", got, maxBytes)
	}
}

func TestTaskCoordinationDoesNotCreateTodoOnlyForDelegation(t *testing.T) {
	section := taskSection(Spec{Capabilities: ToolCapabilities{Agents: true}})
	if !strings.Contains(section, "Do not create a TODO solely because work is delegated") {
		t.Fatalf("task coordination missing delegation/TODO boundary:\n%s", section)
	}
}
