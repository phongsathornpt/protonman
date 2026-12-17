# ACP Conformance

Protonman targets Agent Client Protocol (ACP) wire protocol version `1` and pins schema artifact release `1.38.0` as the current conformance baseline.

These versions are deliberately tracked separately. ACP can publish multiple schema artifact releases that describe the same wire protocol version, while optional features are negotiated through capabilities.

## Conformance rules

1. A capability must never be advertised unless the corresponding behavior is implemented end to end.
2. Stable ACP behavior takes precedence over `protonman/*` extension methods when both can represent the same semantics.
3. Protonman-specific semantics should use ACP `_meta` first when metadata is sufficient, and a `protonman/*` extension method only when new request/response semantics are required.
4. Unknown ACP extension metadata must be preserved rather than interpreted or discarded.
5. Runtime safety policy remains authoritative even when ACP provides the permission transport.
6. Experimental or preview ACP proposals are not advertised as stable support.

## Implementation status

The machine-readable migration status lives in `internal/adapter/in/acp/conformance.go`. It is intentionally allowed to contain unsupported entries while this branch closes the remaining gaps. An entry may only be marked advertised when it is implemented.

Current baseline (`1.38.0`) includes:

- protocol metadata preservation, schema validation tests, initialize gating, and truthful capability negotiation;
- complete session lifecycle (`new/load/resume/list/delete/close/set_mode/set_title/options`), including cursor pagination, system prompts, and initial config options;
- standard Session Config Options (including capability-gated boolean options), session titles, session usage, and session info updates;
- streaming text/thought/tool updates with `rawInput`/`rawOutput` and `diff`/`terminal`/`session` tool-call content variants, standard plan, plan_update/plan_removed, notices, compaction updates, and session messages;
- full conversation history replay including tool calls/results, thoughts, plans, and retained subagents;
- embedded text/blob prompt resources and absolute tool-call locations;
- request cancellation, form and URL elicitation, authentication status/logout/authenticate methods, and reverse client filesystem/terminal services;
- standard `subagent_update` child sessions, child traffic, restricted child methods, and bidirectional parent/child `session_message` updates including queued follow-ups, child replies, and retained-child continuation;
- underscore-prefixed custom extensions (`_protonman/...`) with temporary legacy aliases.

## Desktop client coverage

Desktop drives the Protonman ACP process only and acts as a full ACP v1 client for the pinned baseline: it advertises fs, terminal, plan, elicitation (form/url), notices, compaction, boolean config options, terminal auth capability where supported, and subagents; handles permission/fs/terminal/elicitation reverse requests; supports paginated `session/list`, `session/load`, `session/resume`, `session/close`, `session/delete`, `session/options`, `session/set_title`, modes, select/boolean config options, authentication status/authenticate/logout with terminal auth methods, and the full `session/update` set. Missing `session/load` keeps the local transcript and resumes; missing `session/list` uses the local index. Proton-only runtime state still uses underscore-prefixed extensions such as `_protonman/session/runtime`, `_protonman/session/context`, `_protonman/session/memory`, `_protonman/session/skills`, and provider-scoped `_protonman/session/set_model`.
