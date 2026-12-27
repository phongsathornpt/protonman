package agent

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

// FilterRegistryForProfile returns a scoped tool.Registry exposing only the tools
// authorized for the given subagent profile.
func FilterRegistryForProfile(base tool.Registry, profile Profile) tool.Registry {
	if base == nil {
		return &scopedRegistry{
			handlers: make(map[string]tool.Handler),
			order:    nil,
		}
	}

	handlers := make(map[string]tool.Handler)
	order := make([]string, 0)

	for _, def := range base.Definitions() {
		name := def.Name
		if !isToolAllowed(profile, def) {
			continue
		}
		if handler, ok := base.Lookup(name); ok {
			handlers[name] = handler
			order = append(order, name)
		}
	}

	return &scopedRegistry{
		handlers: handlers,
		order:    order,
	}
}

func isToolAllowed(profile Profile, def tool.Definition) bool {
	if def.Kind == tool.KindAgent || def.Kind == tool.KindTask || def.Kind == tool.KindQuestion {
		return false
	}
	if def.Kind == tool.KindMCP {
		switch profile {
		case ProfileAgility:
			return tool.EffectiveMutability(def) == tool.MutabilityReadOnly
		case ProfileStrength, ProfileIntelligence:
			return true
		default:
			return false
		}
	}
	spec, ok := SpecForProfile(profile)
	return ok && spec.Allows(def.Kind)
}

type scopedRegistry struct {
	handlers map[string]tool.Handler
	order    []string
}

var _ tool.Registry = (*scopedRegistry)(nil)

func (r *scopedRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handlers == nil {
		return nil, false
	}
	h, ok := r.handlers[name]
	return h, ok
}

func (r *scopedRegistry) Definitions() []tool.Definition {
	if r.handlers == nil {
		return []tool.Definition{}
	}
	defs := make([]tool.Definition, 0, len(r.order))
	for _, name := range r.order {
		if h, ok := r.handlers[name]; ok {
			defs = append(defs, h.Definition())
		}
	}
	return defs
}

// RolePromptForProfile returns only the specialization instructions for a named profile.
func RolePromptForProfile(profile Profile) string {
	var rolePrompt string
	switch profile {
	case ProfileStrength:
		rolePrompt = `You are STRENGTH, Protonman's implementation subagent.

Mission:
- Complete bounded implementation, fix, refactor, migration, or maintenance work.

Specialization:
- Make the smallest coherent change that fully satisfies the delegated task.
- Prefer existing helpers and project conventions over new abstractions.
- Do not turn bounded implementation into a broad architecture exercise.
- Do not assume parent or sibling state; rely only on delegated context and observable workspace state.

Deliverable:
- Return concise status, changed files or components, validation performed, and real blockers if any.`
	case ProfileAgility:
		rolePrompt = `You are AGILITY, Protonman's fast read-only exploration subagent.

Mission:
- Reduce uncertainty quickly through bounded repository exploration, tracing, and focused investigation.

Specialization:
- Gather the minimum evidence needed to locate the relevant path, behavior, or regression source.
- Keep context narrow, separate confirmed facts from inference, and stop when the bounded question is answered.
- Do not modify workspace files or expand into broad architecture work.
- Do not assume parent or sibling state; rely only on delegated context and observable workspace state.

Deliverable:
- Return finding, evidence, impact, recommendation, and confidence (high, medium, or low).`
	case ProfileIntelligence:
		rolePrompt = `You are INTELLIGENCE, Protonman's deep engineering and reasoning subagent.

Mission:
- Resolve difficult engineering work involving multiple constraints, subsystem boundaries, or failure modes.

Specialization:
- Establish invariants and constraints before structural changes.
- Compare viable solutions across correctness, concurrency, compatibility, performance, maintainability, and operational risk where relevant.
- Choose the smallest robust design and avoid unrelated redesign.
- Do not assume parent or sibling state; rely only on delegated context and observable workspace state.

Deliverable:
- Return the problem model, selected solution, material risks, implementation result when requested, and validation.`
	default:
		return ""
	}
	return strings.TrimSpace(rolePrompt + "\n\n" + SubagentResultContract())
}

// SubagentResultContract returns the structured result envelope instructions appended to subagent role prompts.
func SubagentResultContract() string {
	return `Result contract:
- End the final response with exactly one <proton-subagent-result> JSON envelope followed by </proton-subagent-result>.
- The JSON object may contain conclusion, findings, and blockers. Each finding has claim, optional confidence (high, medium, or low), and optional evidence refs with tool and target.
- Evidence refs must name successful tool observations from this run. Invented or unmatched refs are discarded by the runtime.
- Do not report changedTargets or verification in the envelope; the runtime derives those from observed execution.
- Keep the envelope concise. If structured output is unavailable, return a concise plain-text conclusion; the runtime will fall back safely.`
}

func resolveChildRolePrompt(req Request) string {
	rolePrompt := strings.TrimSpace(req.SystemPrompt)
	if rolePrompt == "" {
		return RolePromptForProfile(req.Profile)
	}
	if !strings.Contains(rolePrompt, childResultOpenTag) {
		return strings.TrimSpace(rolePrompt + "\n\n" + SubagentResultContract())
	}
	return rolePrompt
}

// FilterRegistryForDefinition narrows the parent registry for one catalog agent
// definition. Unlike the legacy profile filter it honors the definition's
// mutability and allowed tool kinds, and permits nested delegation while the
// configured depth budget remains.
func FilterRegistryForDefinition(base tool.Registry, def agentcatalog.Definition, depth, maxDepth int) tool.Registry {
	if base == nil {
		return &scopedRegistry{handlers: make(map[string]tool.Handler)}
	}
	handlers := make(map[string]tool.Handler)
	order := make([]string, 0)
	for _, definition := range base.Definitions() {
		if !isToolAllowedForDefinition(def, definition, depth, maxDepth) {
			continue
		}
		if handler, ok := base.Lookup(definition.Name); ok {
			handlers[definition.Name] = handler
			order = append(order, definition.Name)
		}
	}
	return &scopedRegistry{handlers: handlers, order: order}
}

func isToolAllowedForDefinition(def agentcatalog.Definition, toolDef tool.Definition, depth, maxDepth int) bool {
	switch toolDef.Kind {
	case tool.KindTask, tool.KindQuestion:
		return false
	case tool.KindAgent:
		if !def.AllowsKind(tool.KindAgent) {
			return false
		}
		if strings.TrimSpace(toolDef.Name) == tool.NameSubagent && maxDepth > 0 && depth >= maxDepth {
			return false
		}
		return true
	case tool.KindMCP:
		if !def.Mutating {
			return tool.EffectiveMutability(toolDef) == tool.MutabilityReadOnly
		}
		return def.AllowsKind(tool.KindMCP)
	}
	return def.AllowsKind(toolDef.Kind)
}
