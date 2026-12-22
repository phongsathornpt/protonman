package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
)

func newTestServerWithConfigControls(t *testing.T) *Server {
	t.Helper()
	loop := newACPReasoningLoop(t, "gpt-4o")
	server := newTestServerWithRunner(t, permission.ModeAsk, loop)
	defaults := SessionRuntimeSettings{
		Provider:       "protonman",
		Model:          "gpt-4o",
		Reasoning:      "auto",
		LowConcurrency: "auto",
		PermissionMode: "ask",
	}
	WithSessionRuntimeControls(defaults, func(_ context.Context, _ string, _ string, _ *toolcall.Service, _ app.Agents, _ SessionRuntimeSettings) (app.Conversation, error) {
		return loop, nil
	})(server)
	WithSessionConfigModelOptions(func(_ context.Context, _ SessionRuntimeSettings) ([]SessionConfigSelectOption, error) {
		return []SessionConfigSelectOption{
			{Value: "gpt-4o", Name: "GPT-4o"},
			{Value: "claude-3-5-sonnet", Name: "Claude 3.5 Sonnet"},
		}, nil
	})(server)
	return server
}

func TestSessionConfigOptionsIncludePermissionMode(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	res, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	newRes := res.(SessionNewResult)
	assertACPSchema(t, "NewSessionResponse", newRes)

	options := newRes.ConfigOptions
	permOpt, ok := findSessionConfigOption(options, configIDPermissionMode)
	if !ok {
		t.Fatalf("config option %q missing from session/new response", configIDPermissionMode)
	}
	if permOpt.Category != "_protonman_permission" {
		t.Errorf("category = %q, want _protonman_permission", permOpt.Category)
	}
	if permOpt.CurrentValue != "ask" {
		t.Errorf("currentValue = %q, want ask", permOpt.CurrentValue)
	}
	if len(permOpt.Options) < 2 {
		t.Fatalf("expected at least 2 options for permissionMode, got %d", len(permOpt.Options))
	}
}

func TestSessionSetConfigOptionPermissionMode(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	res, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := res.(SessionNewResult).SessionID

	// Change permissionMode to always-approve
	routeRes, notify, err := server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "permissionMode",
			Value:     json.RawMessage(`"always-approve"`),
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("set_config_option permissionMode: %v", err)
	}
	assertACPSchema(t, "SetSessionConfigOptionResponse", routeRes)

	if notify == nil {
		t.Fatal("expected config_option_update notification, got nil")
	}
	if notify.Method != "session/update" {
		t.Errorf("notification method = %q, want session/update", notify.Method)
	}
	assertACPSchema(t, "SessionNotification", notify.Params)

	setRes := routeRes.(SetSessionConfigOptionResult)
	permOpt, ok := findSessionConfigOption(setRes.ConfigOptions, "permissionMode")
	if !ok {
		t.Fatal("permissionMode option missing in response")
	}
	if permOpt.CurrentValue != "always-approve" {
		t.Errorf("currentValue = %q, want always-approve", permOpt.CurrentValue)
	}

	// Verify session permission mode was actually updated
	sess, ok := server.lookupSession(sessionID)
	if !ok {
		t.Fatal("session not found")
	}
	if sess.service.Mode() != permission.ModeAlwaysApprove {
		t.Errorf("sess.service.Mode() = %v, want ModeAlwaysApprove", sess.service.Mode())
	}
}

func TestSessionSetConfigOptionModelAndReasoning(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	res, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := res.(SessionNewResult).SessionID

	// Change model
	routeRes, notify, err := server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "model",
			Value:     json.RawMessage(`"claude-3-5-sonnet"`),
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("set_config_option model: %v", err)
	}
	assertACPSchema(t, "SetSessionConfigOptionResponse", routeRes)
	if notify == nil {
		t.Fatal("expected notification on model change")
	}
	assertACPSchema(t, "SessionNotification", notify.Params)

	modelOpt, ok := findSessionConfigOption(routeRes.(SetSessionConfigOptionResult).ConfigOptions, "model")
	if !ok || modelOpt.CurrentValue != "claude-3-5-sonnet" {
		t.Errorf("model CurrentValue = %q, want claude-3-5-sonnet", modelOpt.CurrentValue)
	}

	// Change reasoning
	routeRes, notify, err = server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "reasoning",
			Value:     json.RawMessage(`"high"`),
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("set_config_option reasoning: %v", err)
	}
	assertACPSchema(t, "SetSessionConfigOptionResponse", routeRes)
	if notify == nil {
		t.Fatal("expected notification on reasoning change")
	}
	assertACPSchema(t, "SessionNotification", notify.Params)

	reasoningOpt, ok := findSessionConfigOption(routeRes.(SetSessionConfigOptionResult).ConfigOptions, "reasoning")
	if !ok || reasoningOpt.CurrentValue != "high" {
		t.Errorf("reasoning CurrentValue = %q, want high", reasoningOpt.CurrentValue)
	}
}

func TestSessionSetConfigOptionValidation(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	res, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := res.(SessionNewResult).SessionID

	// Unknown option
	_, _, err = server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "nonExistent",
			Value:     json.RawMessage(`"val"`),
		}),
	}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "unknown session config option") {
		t.Fatalf("expected unknown option error, got: %v", err)
	}

	// Invalid model
	_, _, err = server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "model",
			Value:     json.RawMessage(`"unadvertised-model"`),
		}),
	}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not an advertised") {
		t.Fatalf("expected unadvertised model error, got: %v", err)
	}
}

func TestSessionOptionsReturnsSnapshotWithoutCreatingSession(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	cwd := t.TempDir()
	result, notify, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/options",
		Params: mustJSON(t, SessionOptionsParams{Cwd: cwd}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if notify != nil {
		t.Fatalf("session/options emitted notification: %#v", notify)
	}
	optionsResult, ok := result.(SessionOptionsResult)
	if !ok {
		t.Fatalf("session/options result = %T", result)
	}
	assertACPSchema(t, "SessionOptionsResponse", optionsResult)
	if optionsResult.Modes == nil || optionsResult.Modes.CurrentModeID != "ask" {
		t.Fatalf("modes = %#v", optionsResult.Modes)
	}
	if _, ok := findSessionConfigOption(optionsResult.ConfigOptions, configIDModel); !ok {
		t.Fatalf("model option missing: %#v", optionsResult.ConfigOptions)
	}
	if len(server.sessions) != 0 {
		t.Fatalf("session/options created sessions: %#v", server.sessions)
	}

	_, _, err = server.dispatch(context.Background(), RPCRequest{
		Method: "session/options",
		Params: mustJSON(t, SessionOptionsParams{Cwd: cwd, SessionID: "missing"}),
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("session/options unknown session succeeded")
	}
	if rpcErr := rpcErrorFor(err); rpcErr.Code != CodeResourceNotFound {
		t.Fatalf("session/options unknown session error = %#v", rpcErr)
	}
	if len(server.sessions) != 0 {
		t.Fatalf("session/options unknown created sessions: %#v", server.sessions)
	}
}

func TestSessionNewAppliesInitialConfigOptions(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	cwd := t.TempDir()
	result, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, SessionNewParams{
			Cwd: cwd,
			ConfigOptions: []InitialSessionConfigOption{
				{ConfigID: configIDPermissionMode, Type: "select", Value: json.RawMessage(`"plan"`)},
				{ConfigID: configIDReasoning, Value: json.RawMessage(`"high"`)},
				{ConfigID: "unknownOption", Value: json.RawMessage(`"ignored"`)},
			},
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	newRes := result.(SessionNewResult)
	assertACPSchema(t, "NewSessionResponse", newRes)
	perm, ok := findSessionConfigOption(newRes.ConfigOptions, configIDPermissionMode)
	if !ok || perm.CurrentValue != "plan" {
		t.Fatalf("permission option = %#v", perm)
	}
	reasoning, ok := findSessionConfigOption(newRes.ConfigOptions, configIDReasoning)
	if !ok || reasoning.CurrentValue != "high" {
		t.Fatalf("reasoning option = %#v", reasoning)
	}
}

func TestSessionNewRejectsInvalidInitialConfigOptions(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	cwd := t.TempDir()
	for _, entries := range [][]InitialSessionConfigOption{
		{
			{ConfigID: configIDReasoning, Value: json.RawMessage(`"high"`)},
			{ConfigID: configIDReasoning, Value: json.RawMessage(`"low"`)},
		},
		{{ConfigID: configIDPermissionMode, Value: json.RawMessage(`123`)}},
		{{ConfigID: "", Value: json.RawMessage(`"ask"`)}},
	} {
		_, _, err := server.dispatch(context.Background(), RPCRequest{
			Method: "session/new",
			Params: mustJSON(t, SessionNewParams{Cwd: cwd, ConfigOptions: entries}),
		}, &bytes.Buffer{})
		if err == nil {
			t.Fatalf("invalid configOptions accepted: %#v", entries)
		}
		var invalid invalidParamsError
		if !errors.As(err, &invalid) {
			t.Fatalf("error = %T %v, want invalid params", err, err)
		}
	}
	if len(server.sessions) != 0 {
		t.Fatalf("invalid configOptions created sessions: %#v", server.sessions)
	}
}

func TestSessionResumeAppliesInitialConfigOptions(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	cwd := t.TempDir()
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: cwd}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := created.(SessionNewResult).SessionID
	result, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/resume",
		Params: mustJSON(t, SessionResumeParams{
			SessionID: sessionID, Cwd: cwd,
			ConfigOptions: []InitialSessionConfigOption{
				{ConfigID: configIDPermissionMode, Value: json.RawMessage(`"always-approve"`)},
			},
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	resume := result.(SessionResumeResult)
	perm, ok := findSessionConfigOption(resume.ConfigOptions, configIDPermissionMode)
	if !ok || perm.CurrentValue != "always-approve" {
		t.Fatalf("resumed permission option = %#v", perm)
	}
}

func TestBooleanSessionConfigOptionRequiresCapabilityAndSetsMode(t *testing.T) {
	server := newTestServerWithConfigControls(t)
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1,"clientCapabilities":{"session":{"configOptions":{"boolean":{}}}}}`),
	}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	newRes := created.(SessionNewResult)
	assertACPSchema(t, "NewSessionResponse", newRes)
	booleanOpt, ok := findSessionConfigOption(newRes.ConfigOptions, configIDAutoApprove)
	if !ok || booleanOpt.Type != "boolean" || booleanOpt.CurrentBoolean == nil || *booleanOpt.CurrentBoolean {
		t.Fatalf("boolean option = %#v", booleanOpt)
	}
	encoded, err := json.Marshal(booleanOpt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"type":"boolean"`) || !strings.Contains(string(encoded), `"currentValue":false`) {
		t.Fatalf("boolean option wire = %s", encoded)
	}

	result, notify, err := server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: newRes.SessionID, ConfigID: configIDAutoApprove,
			Type: "boolean", Value: json.RawMessage(`true`),
		}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	setResult := result.(SetSessionConfigOptionResult)
	updated, ok := findSessionConfigOption(setResult.ConfigOptions, configIDAutoApprove)
	if !ok || updated.CurrentBoolean == nil || !*updated.CurrentBoolean {
		t.Fatalf("updated boolean option = %#v", updated)
	}
	assertACPSchema(t, "SetSessionConfigOptionResponse", setResult)
	if notify == nil {
		t.Fatal("boolean set_config_option produced no notification")
	}
	assertACPSchema(t, "SessionNotification", notify.Params)
	sess, ok := server.lookupSession(newRes.SessionID)
	if !ok || sess.service.Mode() != permission.ModeAlwaysApprove {
		t.Fatalf("session mode after boolean true = %v (found=%v)", sess.service.Mode(), ok)
	}

	if _, _, err := server.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: newRes.SessionID, ConfigID: configIDAutoApprove,
			Type: "boolean", Value: json.RawMessage(`false`),
		}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := sess.service.Mode(); got != permission.ModeAsk {
		t.Fatalf("session mode after boolean false = %v", got)
	}

	plain := newTestServerWithConfigControls(t)
	plainCreated, _, err := plain.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	plainRes := plainCreated.(SessionNewResult)
	if _, ok := findSessionConfigOption(plainRes.ConfigOptions, configIDAutoApprove); ok {
		t.Fatal("boolean option advertised without client boolean capability")
	}
	if _, _, err := plain.route(context.Background(), RPCRequest{
		Method: "session/set_config_option",
		Params: mustJSON(t, SetSessionConfigOptionParams{
			SessionID: plainRes.SessionID, ConfigID: configIDAutoApprove,
			Type: "boolean", Value: json.RawMessage(`true`),
		}),
	}, &bytes.Buffer{}); err == nil {
		t.Fatal("boolean set_config_option accepted without client capability")
	}
}

func TestInitialBooleanConfigOptionRequiresCapability(t *testing.T) {
	entry := InitialSessionConfigOption{ConfigID: configIDAutoApprove, Type: "boolean", Value: json.RawMessage(`true`)}
	capable := newTestServerWithConfigControls(t)
	if _, _, err := capable.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1,"clientCapabilities":{"session":{"configOptions":{"boolean":{}}}}}`),
	}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	created, _, err := capable.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir(), ConfigOptions: []InitialSessionConfigOption{entry}}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	newRes := created.(SessionNewResult)
	updated, ok := findSessionConfigOption(newRes.ConfigOptions, configIDAutoApprove)
	if !ok || updated.CurrentBoolean == nil || !*updated.CurrentBoolean {
		t.Fatalf("initial boolean option = %#v", updated)
	}
	assertACPSchema(t, "NewSessionResponse", newRes)

	plain := newTestServerWithConfigControls(t)
	if _, _, err := plain.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir(), ConfigOptions: []InitialSessionConfigOption{entry}}),
	}, &bytes.Buffer{}); err == nil {
		t.Fatal("initial boolean option accepted without capability")
	}
}
