package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func TestSubagentDelegationCapabilityAndProgressRouting(t *testing.T) {
	registry := acpRegistry{handler: acpHandler{definition: tool.Definition{Name: "read", Description: "read", Kind: tool.KindRead}}}
	policy, _ := permission.NewPolicy(permission.Config{})
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	server, err := New(service, registry, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Fails closed when capability is not advertised.
	_, err = server.SubagentExternalExecutor().Execute(context.Background(), agent.ExternalRequest{
		AgentID: "agility-1",
		Profile: agent.ProfileAgility,
		Runtime: "antigravity",
		Task:    "trace",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), clientMetaSubagentDelegate) {
		t.Fatalf("expected capability rejection error, got %v", err)
	}

	// With reverse broker + client capability, supportsSubagentDelegation returns true.
	server.reverse = newReverseBroker(server)
	server.clientCapabilities = ClientCapabilities{
		MetaCarrier: MetaCarrier{
			Meta: Meta{clientMetaSubagentDelegate: json.RawMessage("true")},
		},
	}
	if !server.supportsSubagentDelegation() {
		t.Fatal("expected supportsSubagentDelegation=true")
	}

	// Incoming progress notification invokes registered callback.
	var got agent.ExternalProgress
	unregister := server.registerDelegateProgress("agility-1", func(p agent.ExternalProgress) {
		got = p
	})
	defer unregister()
	params, _ := json.Marshal(delegateProgressParams{
		AgentID: "agility-1",
		Kind:    "text",
		Text:    "hello from agy",
	})
	_, handled, err := server.dispatchSubagentProgress(context.Background(), RPCRequest{
		Method: methodSubagentProgress,
		Params: params,
	})
	if err != nil || !handled || got.Kind != "text" || got.Text != "hello from agy" {
		t.Fatalf("progress dispatch handled=%v err=%v got=%+v", handled, err, got)
	}
}
