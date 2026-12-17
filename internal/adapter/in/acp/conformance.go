package acp

import "encoding/json"

// SchemaArtifactVersion pins the ACP v1 schema artifact used as Protonman's
// conformance baseline. This is intentionally separate from ProtocolVersion:
// multiple schema artifact releases can describe the same wire protocol.
const SchemaArtifactVersion = "1.38.0"

// Meta is ACP's reserved extensibility bag. Values are kept as raw JSON so
// Protonman can preserve extension metadata without making assumptions about
// keys owned by clients, agents, or future ACP revisions.
type Meta map[string]json.RawMessage

// MetaCarrier can be embedded in protocol DTOs that expose ACP's reserved
// `_meta` property. New wire types should use this rather than vendor-specific
// top-level fields whenever the ACP extensibility model is sufficient.
type MetaCarrier struct {
	Meta Meta `json:"_meta,omitempty"`
}

func cloneMeta(meta Meta) Meta {
	if len(meta) == 0 {
		return nil
	}
	out := make(Meta, len(meta))
	for key, value := range meta {
		out[key] = append(json.RawMessage(nil), value...)
	}
	return out
}

// StableFeature describes one stable ACP surface tracked by the conformance
// suite. Supported means Protonman implements the feature; Advertised means it
// is exposed through negotiated capabilities where ACP defines one. Method is
// the ACP wire method backing the feature, when there is one; it is verified
// against the pinned schema artifact by the conformance tests.
type StableFeature struct {
	Name       string
	Method     string
	Supported  bool
	Advertised bool
}

// StableV1Coverage is the single source of truth for the staged ACP v1
// conformance migration. False entries are deliberate implementation gaps, not
// claims of support. Tests and capability serialization consume this list rather
// than duplicating capability assumptions.
var StableV1Coverage = []StableFeature{
	{Name: "initialize", Method: "initialize", Supported: true, Advertised: true},
	{Name: "session/new", Method: "session/new", Supported: true, Advertised: true},
	{Name: "session/prompt", Method: "session/prompt", Supported: true, Advertised: true},
	{Name: "session/cancel", Method: "session/cancel", Supported: true, Advertised: true},
	{Name: "session/load", Method: "session/load", Supported: true, Advertised: true},
	{Name: "session/resume", Method: "session/resume", Supported: true, Advertised: true},
	{Name: "session/list", Method: "session/list", Supported: true, Advertised: true},
	{Name: "session/delete", Method: "session/delete", Supported: true, Advertised: true},
	{Name: "session/close", Method: "session/close", Supported: true, Advertised: true},
	{Name: "session/set_mode", Method: "session/set_mode", Supported: true, Advertised: true},
	{Name: "session/additional_directories", Supported: true, Advertised: true},
	{Name: "session/configuration", Method: "session/set_config_option", Supported: true, Advertised: true},
	{Name: "session/usage", Supported: true, Advertised: true},
	{Name: "session/info_update", Supported: true, Advertised: true},
	{Name: "elicitation", Method: "elicitation/create", Supported: true, Advertised: false},
	{Name: "session/options", Method: "session/options", Supported: true, Advertised: true},
	{Name: "session/set_title", Method: "session/set_title", Supported: true, Advertised: true},
	{Name: "session/system_prompt", Supported: true, Advertised: true},
	{Name: "session/thought_chunk", Supported: true, Advertised: true},
	{Name: "session/plan", Supported: true, Advertised: true},
	{Name: "session/plan_updates", Supported: true, Advertised: true},
	{Name: "session/notices", Supported: true, Advertised: true},
	{Name: "session/compaction", Supported: true, Advertised: true},
	{Name: "session/messages", Supported: true, Advertised: true},
	{Name: "subagents", Supported: true, Advertised: true},
	{Name: "authentication", Method: "authenticate", Supported: true, Advertised: true},
	{Name: "logout", Method: "logout", Supported: true, Advertised: true},
	{Name: "auth_status", Method: "auth/status", Supported: true, Advertised: true},
	{Name: "auth_status_update", Method: "auth/status_update", Supported: true, Advertised: true},
	{Name: "terminal_authentication", Supported: true, Advertised: true},
	{Name: "client_fs", Supported: true, Advertised: true},
	{Name: "client_terminal", Supported: true, Advertised: true},
	{Name: "request_cancellation", Method: "$/cancel_request", Supported: true, Advertised: true},
}

func stableFeature(name string) (StableFeature, bool) {
	for _, feature := range StableV1Coverage {
		if feature.Name == name {
			return feature, true
		}
	}
	return StableFeature{}, false
}
