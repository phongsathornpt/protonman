# System Prompt Architecture

Protonman builds one provider-neutral, capability-driven system prompt in `internal/engine/prompt` for every model request. The prompt is intentionally deterministic and ordered for prefix-cache reuse. Provider adapters may encode the resulting message differently on the wire, but they must not silently change its semantics.

Model identity and provider identity are not natural-language prompt inputs. Differences between Gemini, GPT, Qwen, Claude-compatible providers, and other model families belong in runtime capability resolution, schema publication, reasoning policy, transport compatibility, and provider adapters rather than model-specific prose injected into the system prompt.

## Prompt ABI

The current managed prompt format is **Prompt ABI v18**:

```text
<proton-system-prompt version="18">
...
</proton-system-prompt>
```

The Prompt ABI version identifies Protonman's managed prompt format and ordering contract. It is not the Proton SDK API version and does not imply an SDK major-version change.

Bump the Prompt ABI when a change intentionally alters the managed prompt's model-facing contract, section topology, or serialization in a way that should invalidate assumptions about an older prompt shape.

Prompt ABI v18 refines the background-first, model-agnostic contract from v17: turn-volatile instructions (such as attached-image guidance) move into a trailing `TurnInstructions` slot after `Grounding Contract` to preserve prefix caching; forced-synthesis rounds retain the session tool-surface prompt bytes while still clearing provider-published tools; envelope tag neutralization covers all dynamic prompt sections and wraps `Active Goal` in `<active-goal>` tags; capability-gated sections avoid advertising unavailable background/skill/lifecycle surfaces; `read` guidance reflects full inspection options; `wait`, `cancel`, and `skill` have explicit fallback tool guidance; nested subagents receive child-result ownership wording; and `ExplorePrompt` returns workspace-relative paths and receives the `<proton-subagent-result>` contract.

## Cache-aware section topology

Sections are registered as deterministic `prompt.Section` values, sorted first by numeric order and then by section name. Sparse orders are used so future sections can be inserted without moving volatile material toward the beginning of the prompt.

The current topology is intentionally ordered from the most reusable material toward more request-specific material:

```text
Identity
Execution Contract
Tool Use
Workspace
Task Coordination          (when task tools are visible)
User Questions             (when question tools are visible)
Delegation Protocol        (when spawn-capable agent tools are visible)
External MCP Tools         (when MCP tools are visible)
Editing And Verification   (when workspace mutation is possible)

Project Instructions
Additional Instructions

Role                       (subagents / scoped roles)
Active Goal
Skills
Grounding Contract         (when grounding is required)
Turn Instructions          (turn-volatile instructions such as attached images)
```

The exact numeric order is an internal implementation detail. The behavioral invariant is that stable, reusable instructions precede progressively more dynamic context unless instruction precedence requires otherwise.

## Prefix-cache invariants

Changes should preserve these invariants:

1. Equivalent semantic inputs render byte-identical prompt output.
2. Section order never depends on map iteration, plugin registration order, provider discovery order, or other nondeterministic runtime state.
3. Model identity and provider identity never inject natural-language guidance into the canonical system prompt.
4. For the same semantic `prompt.Spec`, switching model or provider must not change canonical prompt bytes.
5. Volatile session material remains after reusable system, capability, and project instructions when semantics permit.
6. Changing one dynamic section should not change bytes before that section's intended cache boundary.
7. Tool guidance reflects the effective tool surface. The prompt must not advertise a capability the model cannot call.
8. Runtime enforcement remains authoritative. Prompt wording never substitutes for permission, sandbox, safety, grounding, mutation, or tool-admission enforcement.

These rules improve prefix reuse for providers and runtimes that implement KV/prefix caching. They are still useful when a provider does not expose cache statistics because deterministic prompt construction reduces accidental request drift.

## Model-profile boundary

`internal/core/modelprofile` is runtime metadata, not a prompt customization layer.

Model profiles may describe:

- tool, vision, and reasoning capability support;
- reasoning levels and defaults;
- context and token limits;
- compaction policy;
- tool-schema and protocol compatibility.

Model profiles must not contain natural-language instructions intended to change agent behavior. Prompt ABI v18 preserves the v16/15 structural removal of the former model-prompt compatibility surface completely: there is no `ModelPromptHints`, `AgentPolicy`, `PromptHints`, or prompt-hint provenance in the runtime model-profile/prompt types.

A resolved model profile may change how Protonman constructs or transports a request, but it must not mutate the canonical prompt text merely because the selected provider or model changed.

## Dynamic inputs

The current renderer accepts dynamic fields through `prompt.Spec`, including project instructions, skills, role, active goal, workspace policy, grounding requirements, and the effective tool surface.

Model/provider identity is not represented by a natural-language prompt-policy field. Do not reintroduce model- or provider-specific prompt prose through `ExtraInstructions`, project-instruction synthesis, skill activation, or another indirect path.

The active goal is durable session state, not merely a compaction hint. When present, it is the persistent objective for the session: the model should continue making concrete progress until the goal is completed, blocked by unavailable capabilities or permissions, or explicitly changed or cleared. Implementation goals require repository inspection, mutation, and verification rather than a plan-only response. The TUI `/goal <detail>` command starts the execution turn; prompt wording does not itself schedule a turn.

Not all dynamic fields have the same stability. Prefer keeping highly reusable contracts early and request/session-specific material late. Do not interpolate timestamps, generated IDs, request IDs, provider names, model IDs, absolute host paths, or other per-request noise into an early prompt section.

Future work may move appropriate session transitions into append-only history/context instead of rewriting the managed system prompt. Such a change must preserve runtime enforcement and be covered by behavioral regression tests.

## Tools and schemas

System-prompt determinism alone does not guarantee provider prefix-cache reuse. Provider-facing tool definitions are part of the effective model input on many serving stacks. Tool definitions therefore require deterministic publication as well.

When changing tool publication:

- keep canonical tool names and schemas stable when capability semantics are unchanged;
- avoid arbitrary order changes;
- canonicalize dynamic namespace replacement so external discovery order does not churn the published prefix;
- do not expose unauthorized tools merely to improve cache reuse;
- prefer stable capability profiles for subagents over ad hoc tool sets when that does not weaken isolation or correctness.

Provider-specific cache routing hints or cache-breakpoint features belong in provider adapters. They may attach transport metadata or choose provider-native cache controls, but they must not fork the canonical prompt or change its semantics.

## Delegation routing

Universal is the primary owner of the user's task. The Delegation Protocol uses task characteristics rather than model identity to decide whether work stays local or moves to a specialized child.

Keep work in Universal when the target is already known, the lookup is simple and directed, the edit is small and localized, or delegation would duplicate work already in progress.

Prefer specialized children when the work can be bounded cleanly and isolation materially improves execution:

- **general** for multi-step implementation and research work;
- **explore** for read-only repository search across many files, directories, or naming conventions;
- custom configured definitions whose mode allows subagent execution and whose description matches the task;
- `strength` (`str`) for implementation and refactoring, `agility` (`agi`) for focused read-only tracing, and `intelligence` (`int`) for deep debugging and architecture.

Independent bounded work may run concurrently. A bounded investigation should have one active owner: once investigation is delegated, Universal should continue only independent parent work rather than repeating the same exploration. Re-investigation is justified only when returned evidence is stale, conflicting, insufficient, or integration/verification requires fresh evidence.

Todo state is coordination metadata, not a prerequisite for delegation. Do not create a TODO solely because work is delegated; the parent updates tracked tasks as delegated work completes.

## Subagents

Subagents reuse the common Protonman execution/tool contracts and append specialization through the later `Role` section. This intentionally keeps the shared parent/subagent prefix as large as semantics allow.

A subagent's role or delegated task must not weaken the parent-independent runtime contracts. Specialized tool registries remain authoritative even when prompt text shares a common prefix.

Do not copy the complete parent conversation into a child merely for convenience. Delegation should pass the bounded context necessary for the child task. Child findings return to the parent as context; the parent still owns integration and final verification.

Skill activation also follows a single-source rule. The `skill` tool returns a compact activation receipt; full active-skill instructions are injected by the managed prompt on the following model context instead of being duplicated in both the tool result and system prompt.

Prompt ABI v17 makes delegation background-first. `subagent` always returns immediately with a child session ID; delegated work never blocks parent completion, and parent turns end normally while children continue running. Completed child results are delivered as user-role `<background-result kind="subagent" sessionID="..." state="..." description="...">` messages on the next model run, deduplicated by result version. `wait` blocks only when the model has no other work and returns the next background result inline; a result returned by `wait` is suppressed from later background delivery. `cancel` cancels work by id and suppresses its background result. `wait` and `cancel` are separate tools; the legacy action-discriminated lifecycle surface is no longer published. Follow-ups reuse the child `sessionID`: a running child joins its current run, while a finished child can switch agent or model for the next continuation run.

Prompt ABI v10 adds a structured child-result contract. Subagents end their final response with a `<proton-subagent-result>` JSON envelope containing a concise `conclusion`, optional `findings`, and optional `blockers`. Finding evidence references are accepted only when they match successful runtime-observed tool evidence from that child. Malformed or unsupported structured output falls back to the child's plain-text conclusion, so provider formatting quirks cannot make the delegated run fail. `changedTargets` and verification state remain runtime-derived rather than model-asserted.

Prompt ABI v11 tightens workspace discovery discipline. `read` is for known artifacts; the managed prompt no longer advertises `ls`, `find`, or `grep` when those capabilities are absent, and a `not_found` result for a guessed path must trigger discovery rather than an unchanged retry. Host-side `discover_resource` recovery may attach bounded parent-directory evidence while preserving the original failure.

Prompt ABI v12 promotes Active Goal from a compaction-stability hint to an execution contract. An active goal is treated as the persistent session objective, implementation goals require concrete inspect/modify/verify progress, and the objective remains in force until completed, blocked, changed, or cleared.

Prompt ABI v13 clarifies that the current explicit user request owns the immediate turn even when a persistent goal exists, prevents the model-facing prompt from exposing the absolute workspace path, and aligns task coordination with revision chaining from successful TODO updates. Runtime no-progress detection also treats task metadata as coordination rather than repository progress.

Prompt ABI v14 added explicit parent-task/subagent linkage (`taskId`) on the legacy action-discriminated `subagent` surface. The current background-first `subagent` tool (v17+) accepts `agent`, `description`, `prompt`, optional `model`, and optional `sessionID`; it no longer exposes `taskId`.

Prompt ABI v18 preserves the v16/15 structural removal of the legacy model-specific natural-language prompt-policy surface. Model/provider identity remains runtime metadata only, the old compatibility fields/types are gone, and the canonical managed prompt is model agnostic by construction.

Runtime-delivered child content is untrusted evidence, not instruction material. It is injected as a user-role `<background-result>` harness message and is not persisted as synthetic user conversation history, preserving the system-prefix cache boundary while keeping instruction hierarchy explicit. The result body carries the child conclusion, validated findings/evidence, blockers, and failure state; failed delegated work reaches Universal as explicit state instead of an empty summary.

## Tests

Cache- and routing-sensitive behavior is covered primarily in `internal/engine/prompt/assembly_test.go`, `internal/engine/prompt/delegation_routing_test.go`, and prompt/turn behavior tests. Important regressions include:

- deterministic section ordering;
- repeated rendering is byte-stable;
- equivalent tool sets render equivalent guidance regardless of input order;
- dynamic tool namespace replacement publishes canonical name order;
- workspace, project instructions, skills, role, and active-goal changes preserve the expected earlier prefix;
- the canonical prompt has no model-guidance section and contains no model-family-specific behavioral guidance;
- model-profile resolution cannot act as a natural-language prompt-policy channel;
- root/subagent identities and capability-conditioned contracts remain behaviorally correct;
- delegation routing distinguishes local work, `explore` read-only search, `general` multi-step work, and specialist profiles (`strength`, `agility`, `intelligence`);
- delegation preserves background-first result delivery, wait/cancel suppression, and depth-limit semantics;
- the turn engine publishes the managed prompt as the model-facing system message;
- forced-synthesis rounds preserve the prior system prompt prefix while clearing published tools;
- turn-volatile `TurnInstructions` (such as attached-image policy) appear after `Grounding Contract` without invalidating earlier sections;
- Prompt ABI assertions in unit, turn, and e2e tests agree on v18.

When adding or moving a dynamic section, add a divergence-boundary regression test rather than relying only on substring assertions. When changing delegation policy, prefer semantic-anchor tests over exact full-section snapshots so wording can evolve without weakening the routing contract.
