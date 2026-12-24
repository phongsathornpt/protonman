package config

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestLoadAgentDefinitionsAndDepth(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	writeConfig(t, filepath.Join(homeDir, ".protonman", "config.json"), `{
  "agent": {
    "subagent_depth": 3,
    "definitions": {
      "reviewer": {
        "mode": "subagent",
        "description": "Reviews patches",
        "system_prompt": "You review patches.",
        "model": "openai/gpt-5#high",
        "reasoning_effort": "high",
        "hidden": false,
        "mutating": false
      }
    }
  }
}`)
	snapshot, err := Load(context.Background(), Options{HomeDir: homeDir, WorkDir: workDir})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Agent.SubagentDepth != 3 {
		t.Fatalf("SubagentDepth = %d, want 3", snapshot.Agent.SubagentDepth)
	}
	if snapshot.Provenance[FieldAgentSubagentDepth] != SourceUser {
		t.Fatalf("subagent depth provenance = %v", snapshot.Provenance[FieldAgentSubagentDepth])
	}
	def, ok := snapshot.Agent.Definitions["reviewer"]
	if !ok {
		t.Fatalf("definitions = %#v", snapshot.Agent.Definitions)
	}
	if def.Mode != "subagent" || def.Provider != "openai" || def.Model != "gpt-5" || def.Variant != "high" ||
		def.ReasoningEffort != domain.ReasoningHigh || def.Mutating || def.Description != "Reviews patches" ||
		def.SystemPrompt != "You review patches." {
		t.Fatalf("reviewer definition = %#v", def)
	}
}

func TestLoadAgentDefinitionsLayerPerID(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	writeConfig(t, filepath.Join(homeDir, ".protonman", "config.json"), `{
  "agent": {"definitions": {"reviewer": {"mode": "subagent", "description": "user desc", "model": "p/m1"}}}
}`)
	writeConfig(t, filepath.Join(workDir, ".protonman", "config.json"), `{
  "agent": {"definitions": {"reviewer": {"description": "project desc", "hidden": true}}}
}`)
	snapshot, err := Load(context.Background(), Options{HomeDir: homeDir, WorkDir: workDir, ProjectTrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	def := snapshot.Agent.Definitions["reviewer"]
	if def.Description != "project desc" || !def.Hidden || def.Provider != "p" || def.Model != "m1" || def.Mode != "subagent" {
		t.Fatalf("merged reviewer = %#v", def)
	}
}

func TestLoadAgentDefinitionsDefaultsAndValidation(t *testing.T) {
	snapshot := DefaultSnapshot()
	if snapshot.Agent.SubagentDepth != runtimepolicy.AgentDepthLimit {
		t.Fatalf("default depth = %d, want %d", snapshot.Agent.SubagentDepth, runtimepolicy.AgentDepthLimit)
	}
	if snapshot.Agent.Definitions == nil {
		t.Fatal("default definitions map is nil")
	}
	cases := []struct {
		name string
		json string
		want string
	}{
		{name: "missing model provider pair", json: `{"agent":{"definitions":{"x":{"model":"p/m","provider":""}}}}`, want: "both be set"},
		{name: "bad model ref", json: `{"agent":{"definitions":{"x":{"model":"nomodel"}}}}`, want: "both be set"},
		{name: "invalid mode", json: `{"agent":{"definitions":{"x":{"mode":"weird"}}}}`, want: "unsupported agent mode"},
		{name: "invalid id", json: `{"agent":{"definitions":{"bad id":{"mode":"subagent"}}}}`, want: "invalid agent id"},
		{name: "invalid depth", json: `{"agent":{"subagent_depth":0}}`, want: "subagent_depth"},
		{name: "invalid reasoning", json: `{"agent":{"definitions":{"x":{"reasoning_effort":"turbo"}}}}`, want: "reasoning_effort"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			homeDir := t.TempDir()
			workDir := t.TempDir()
			writeConfig(t, filepath.Join(homeDir, ".protonman", "config.json"), tc.json)
			_, err := Load(context.Background(), Options{HomeDir: homeDir, WorkDir: workDir})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestLoadAgentDefinitionDefaults(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	writeConfig(t, filepath.Join(homeDir, ".protonman", "config.json"), `{
  "agent": {"definitions": {"custom": {"mode": "primary"}}}
}`)
	snapshot, err := Load(context.Background(), Options{HomeDir: homeDir, WorkDir: workDir})
	if err != nil {
		t.Fatal(err)
	}
	def := snapshot.Agent.Definitions["custom"]
	if def.Mutating != true || def.Mode != "primary" {
		t.Fatalf("custom defaults = %#v", def)
	}
}

func TestLoadBuiltinAgentDefinitionOverrideInheritsBuiltinDefaults(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	writeConfig(t, filepath.Join(homeDir, ".protonman", "config.json"), `{
  "agent": {"definitions": {"explore": {"description": "Custom explore description"}}}
}`)
	snapshot, err := Load(context.Background(), Options{HomeDir: homeDir, WorkDir: workDir})
	if err != nil {
		t.Fatal(err)
	}
	def := snapshot.Agent.Definitions["explore"]
	if def.Mode != "subagent" || def.Mutating || def.Description != "Custom explore description" {
		t.Fatalf("explore override = %#v", def)
	}
}
