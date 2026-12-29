package mcp

import (
	"context"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func TestSplitToolNameAndSafetyLabel(t *testing.T) {
	srv, name := SplitToolName("mcp.github.create_issue")
	if srv != "github" || name != "create_issue" {
		t.Fatalf("got (%q, %q)", srv, name)
	}
	srv, name = SplitToolName("malformed")
	if srv != "mcp" || name != "malformed" {
		t.Fatalf("fallback got (%q, %q)", srv, name)
	}
	if got := SafetyLabel(tool.MutabilityReadOnly); got != "read-only" {
		t.Fatalf("got %q", got)
	}
	if got := SafetyLabel(tool.MutabilityMutating); got != "mutating" {
		t.Fatalf("got %q", got)
	}
	if got := SafetyLabel(tool.MutabilityUnspecified); got != "potentially mutating" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildServersGroupsAndSorts(t *testing.T) {
	defs := []tool.Definition{
		{Name: "read", Kind: tool.KindRead},
		{Name: "mcp.zeta.z_tool", Kind: tool.KindMCP, Mutability: tool.MutabilityReadOnly},
		{Name: "mcp.alpha.b_tool", Kind: tool.KindMCP, Mutability: tool.MutabilityMutating},
		{Name: "mcp.alpha.a_tool", Kind: tool.KindMCP},
	}
	servers, hasSaved, err := BuildServers(context.Background(), defs, userstores.MCPIntegrations{})
	if err != nil {
		t.Fatalf("BuildServers() error = %v", err)
	}
	if hasSaved {
		t.Fatal("expected hasSaved = false")
	}
	if len(servers) != 2 || servers[0].Name != "alpha" || servers[1].Name != "zeta" {
		t.Fatalf("servers = %+v", servers)
	}
	if servers[0].Tools[0].Name != "a_tool" || servers[0].Tools[0].Safety != "potentially mutating" {
		t.Fatalf("alpha tools = %+v", servers[0].Tools)
	}
}

func TestParseAddDraft(t *testing.T) {
	name, cmd, args, err := ParseAddDraft("docs npx -y mcp-docs")
	if err != nil || name != "docs" || cmd != "npx" || len(args) != 2 {
		t.Fatalf("got (%q,%q,%v,%v)", name, cmd, args, err)
	}
	if _, _, _, err := ParseAddDraft("onlyname"); err == nil {
		t.Fatal("expected error for missing command")
	}
}
