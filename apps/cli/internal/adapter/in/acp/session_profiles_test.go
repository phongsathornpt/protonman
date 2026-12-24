package acp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
)

func TestDispatchProfilesGetAndSave(t *testing.T) {
	registry := acpRegistry{handler: acpHandler{definition: tool.Definition{Name: "read", Description: "read", Kind: tool.KindRead}}}
	policy, _ := permission.NewPolicy(permission.Config{})
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	saved := 0
	control := ProfilesControl{
		Get: func(context.Context) (ProtonmanProfilesResult, error) {
			return ProtonmanProfilesResult{SubagentsEnabled: true}, nil
		},
		Save: func(_ context.Context, params ProtonmanProfilesResult) (ProtonmanProfilesResult, error) {
			saved++
			return params, nil
		},
	}
	server, err := New(service, registry, nil, WithProfilesControl(control))
	if err != nil {
		t.Fatal(err)
	}

	result, handled, err := server.dispatchProfiles(context.Background(), RPCRequest{Method: methodProfilesGet})
	if err != nil || !handled {
		t.Fatalf("get handled=%v err=%v", handled, err)
	}
	got, ok := result.(ProtonmanProfilesResult)
	if !ok || !got.SubagentsEnabled || got.Profile != "universal" || got.ReasoningEffort != "auto" || got.Subagents == nil {
		t.Fatalf("get result = %#v", result)
	}

	params, _ := json.Marshal(ProtonmanProfilesResult{
		SubagentsEnabled: false,
		Profile:          "universal",
		ReasoningEffort:  "high",
		Subagents: []SubagentProfileInfo{
			{Profile: "strength", Provider: "openai", Model: "gpt-4.1", ReasoningEffort: "medium"},
		},
	})
	result, handled, err = server.dispatchProfiles(context.Background(), RPCRequest{Method: methodProfilesSave, Params: params})
	if err != nil || !handled {
		t.Fatalf("save handled=%v err=%v", handled, err)
	}
	got, ok = result.(ProtonmanProfilesResult)
	if !ok || saved != 1 || got.SubagentsEnabled || got.ReasoningEffort != "high" || len(got.Subagents) != 1 {
		t.Fatalf("save result = %#v saved=%d", result, saved)
	}
}
