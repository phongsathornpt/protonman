// Package agentcatalog owns OpenCode-style agent definitions: identity,
// primary/subagent mode policy, optional per-agent model and system prompt,
// and tool-kind authorization. It is a pure domain catalog with built-in
// agents plus validated custom definitions.
package agentcatalog

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	agentprofile "github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// Mode describes where an agent may be used.
type Mode string

const (
	// ModePrimary agents are selectable as the session's primary agent.
	ModePrimary Mode = "primary"
	// ModeSubagent agents may be spawned as delegated children.
	ModeSubagent Mode = "subagent"
	// ModeAll agents may be used as either primary or subagent.
	ModeAll Mode = "all"
)

// ParseMode parses an OpenCode-style agent mode. Empty defaults to ModeAll.
func ParseMode(raw string) (Mode, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return ModeAll, nil
	}
	switch Mode(clean) {
	case ModePrimary, ModeSubagent, ModeAll:
		return Mode(clean), nil
	default:
		return "", fmt.Errorf("unsupported agent mode %q; expected primary, subagent, or all", raw)
	}
}

// SelectableAsPrimary reports whether the mode can own a root session.
func (m Mode) SelectableAsPrimary() bool { return m == ModePrimary || m == ModeAll }

// SpawnableAsSubagent reports whether the mode can be delegated to.
func (m Mode) SpawnableAsSubagent() bool { return m == ModeSubagent || m == ModeAll }

// ModelRef is an explicit provider/model selection with an optional variant.
type ModelRef struct {
	Provider string
	Model    string
	Variant  string
}

// ParseModelRef parses "provider/model" or "provider/model#variant".
func ParseModelRef(raw string) (ModelRef, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ModelRef{}, nil
	}
	modelPart := clean
	variant := ""
	if index := strings.IndexByte(clean, '#'); index >= 0 {
		modelPart = clean[:index]
		variant = strings.TrimSpace(clean[index+1:])
	}
	slash := strings.IndexByte(modelPart, '/')
	if slash <= 0 || slash == len(modelPart)-1 {
		return ModelRef{}, fmt.Errorf("model %q must use provider/model or provider/model#variant", raw)
	}
	provider := strings.TrimSpace(modelPart[:slash])
	modelID := strings.TrimSpace(modelPart[slash+1:])
	if provider == "" || modelID == "" {
		return ModelRef{}, fmt.Errorf("model %q must use provider/model or provider/model#variant", raw)
	}
	return ModelRef{Provider: provider, Model: modelID, Variant: variant}, nil
}

func (r ModelRef) String() string {
	if r.Provider == "" && r.Model == "" {
		return ""
	}
	value := r.Provider + "/" + r.Model
	if r.Variant != "" {
		value += "#" + r.Variant
	}
	return value
}

// Definition describes one configured or built-in agent.
type Definition struct {
	ID                string
	Name              string
	Description       string
	Mode              Mode
	SystemPrompt      string
	Model             *ModelRef
	ReasoningEffort   domain.ReasoningEffort
	Hidden            bool
	Mutating          bool
	AllowedKinds      []tool.Kind
	GroundingEvidence tool.EvidenceKind
	Aliases           []string
}

// SelectableAsPrimary reports whether this agent can be a primary session agent.
func (d Definition) SelectableAsPrimary() bool {
	return d.Mode.SelectableAsPrimary()
}

// SpawnableAsSubagent reports whether this agent can run as a delegated child.
func (d Definition) SpawnableAsSubagent() bool {
	return d.Mode.SpawnableAsSubagent()
}

// AllowsKind reports whether this agent may see a tool kind. An empty
// AllowedKinds list allows all kinds; primary-only filtering remains the
// caller's responsibility for structural tools.
func (d Definition) AllowsKind(kind tool.Kind) bool {
	if len(d.AllowedKinds) == 0 {
		return true
	}
	for _, allowed := range d.AllowedKinds {
		if allowed == kind {
			return true
		}
	}
	return false
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// NormalizeID canonicalizes an agent ID for lookup and matching.
func NormalizeID(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateID reports whether an agent ID is syntactically valid.
func ValidateID(raw string) error {
	id := NormalizeID(raw)
	if id == "" {
		return fmt.Errorf("agent definition id is required")
	}
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid agent id %q", raw)
	}
	return nil
}

// Catalog is an immutable validated set of agent definitions.
type Catalog struct {
	defs    map[string]Definition
	aliases map[string]string
	order   []string
}

// New builds a validated catalog. Duplicate IDs or aliases are rejected.
func New(defs ...Definition) (*Catalog, error) {
	catalog := &Catalog{
		defs:    make(map[string]Definition, len(defs)),
		aliases: make(map[string]string),
		order:   make([]string, 0, len(defs)),
	}
	for _, raw := range defs {
		def := raw
		id := NormalizeID(def.ID)
		if id == "" {
			return nil, fmt.Errorf("agent definition id is required")
		}
		if !idPattern.MatchString(id) {
			return nil, fmt.Errorf("invalid agent id %q", def.ID)
		}
		if _, exists := catalog.defs[id]; exists {
			return nil, fmt.Errorf("duplicate agent id %q", id)
		}
		mode, err := ParseMode(string(def.Mode))
		if err != nil {
			return nil, fmt.Errorf("agent %s: %w", id, err)
		}
		def.Mode = mode
		def.ID = id
		if strings.TrimSpace(def.Name) == "" {
			def.Name = id
		}
		if def.ReasoningEffort == "" {
			def.ReasoningEffort = domain.ReasoningDefault
		}
		for _, alias := range def.Aliases {
			key := NormalizeID(alias)
			if key == "" || key == id {
				continue
			}
			if _, exists := catalog.defs[key]; exists {
				return nil, fmt.Errorf("agent %s alias %q conflicts with an agent id", id, alias)
			}
			if existing, exists := catalog.aliases[key]; exists && existing != id {
				return nil, fmt.Errorf("agent %s alias %q conflicts with agent %s", id, alias, existing)
			}
			catalog.aliases[key] = id
		}
		catalog.defs[id] = def
		catalog.order = append(catalog.order, id)
	}
	return catalog, nil
}

// Get resolves an agent ID or alias case-insensitively.
func (c *Catalog) Get(raw string) (Definition, bool) {
	if c == nil {
		return Definition{}, false
	}
	key := NormalizeID(raw)
	if def, ok := c.defs[key]; ok {
		return def, true
	}
	if canonical, ok := c.aliases[key]; ok {
		def, found := c.defs[canonical]
		return def, found
	}
	return Definition{}, false
}

// List returns definitions in insertion order.
func (c *Catalog) List() []Definition {
	if c == nil {
		return nil
	}
	out := make([]Definition, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.defs[id])
	}
	return out
}

// Subagents returns spawnable, non-hidden definitions sorted by ID, matching
// the available-subagents list exposed in tool descriptions.
func (c *Catalog) Subagents() []Definition {
	if c == nil {
		return nil
	}
	out := make([]Definition, 0, len(c.order))
	for _, id := range c.order {
		def := c.defs[id]
		if def.Hidden || !def.SpawnableAsSubagent() {
			continue
		}
		out = append(out, def)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Explain returns a compact human-readable summary of an agent.
func (d Definition) Explain() string {
	description := strings.TrimSpace(d.Description)
	if description == "" {
		description = "This subagent should only be called when explicitly requested."
	}
	return "- " + d.ID + ": " + description
}

// BuiltinDefinitions returns OpenCode-style built-in agents. Legacy
// Protonman profiles remain resolvable as hidden compatibility agents while
// callers migrate to general/explore.
func BuiltinDefinitions() []Definition {
	strengthSpec, _ := agentprofile.SpecForProfile(agentprofile.ProfileStrength)
	agilitySpec, _ := agentprofile.SpecForProfile(agentprofile.ProfileAgility)
	intelligenceSpec, _ := agentprofile.SpecForProfile(agentprofile.ProfileIntelligence)
	return []Definition{
		{
			ID:                string(agentprofile.ProfileUniversal),
			Name:              "Universal",
			Description:       "The primary software engineering agent and orchestrator.",
			Mode:              ModePrimary,
			Aliases:           []string{"build"},
			ReasoningEffort:   domain.ReasoningMedium,
			Mutating:          true,
			GroundingEvidence: tool.EvidenceNone,
		},
		{
			ID:                "general",
			Name:              "General",
			Description:       "General-purpose agent for researching complex questions and executing multi-step tasks. Use this agent to execute multiple units of work in parallel.",
			Mode:              ModeSubagent,
			ReasoningEffort:   domain.ReasoningMedium,
			Mutating:          true,
			AllowedKinds:      append(append([]tool.Kind(nil), strengthSpec.AllowedKinds...), tool.KindAgent),
			GroundingEvidence: strengthSpec.GroundingEvidence,
		},
		{
			ID:                "explore",
			Name:              "Explore",
			Description:       "Read-only search agent for broad searches, when an answer means looking across many files, directories, or naming conventions and you only need the conclusion, not the file contents. It works from excerpts rather than whole files, so it finds code but doesn't review or audit it.",
			Mode:              ModeSubagent,
			SystemPrompt:      ExplorePrompt,
			ReasoningEffort:   domain.ReasoningMedium,
			Mutating:          false,
			AllowedKinds:      append([]tool.Kind(nil), agilitySpec.AllowedKinds...),
			GroundingEvidence: agilitySpec.GroundingEvidence,
		},
		// Hidden legacy profile agents keep existing and saved sessions working
		// during migration without appearing in Available subagents.
		{
			ID:                string(agentprofile.ProfileStrength),
			Name:              "Strength",
			Description:       strengthSpec.Description,
			Mode:              ModeSubagent,
			Hidden:            true,
			ReasoningEffort:   strengthSpec.Reasoning,
			Mutating:          true,
			AllowedKinds:      append([]tool.Kind(nil), strengthSpec.AllowedKinds...),
			GroundingEvidence: strengthSpec.GroundingEvidence,
		},
		{
			ID:                string(agentprofile.ProfileAgility),
			Name:              "Agility",
			Description:       agilitySpec.Description,
			Mode:              ModeSubagent,
			Hidden:            true,
			ReasoningEffort:   agilitySpec.Reasoning,
			Mutating:          false,
			AllowedKinds:      append([]tool.Kind(nil), agilitySpec.AllowedKinds...),
			GroundingEvidence: agilitySpec.GroundingEvidence,
		},
		{
			ID:                string(agentprofile.ProfileIntelligence),
			Name:              "Intelligence",
			Description:       intelligenceSpec.Description,
			Mode:              ModeSubagent,
			Hidden:            true,
			ReasoningEffort:   intelligenceSpec.Reasoning,
			Mutating:          true,
			AllowedKinds:      append([]tool.Kind(nil), intelligenceSpec.AllowedKinds...),
			GroundingEvidence: intelligenceSpec.GroundingEvidence,
		},
	}
}

// BuiltinDefinition returns one built-in definition by canonical ID.
func BuiltinDefinition(raw string) (Definition, bool) {
	id := NormalizeID(raw)
	for _, def := range BuiltinDefinitions() {
		if def.ID == id {
			return def, true
		}
	}
	return Definition{}, false
}

// DefaultCatalog builds the built-in agent catalog.
func DefaultCatalog() (*Catalog, error) {
	return New(BuiltinDefinitions()...)
}

// ExplorePrompt mirrors OpenCode's read-only explore agent prompt.
const ExplorePrompt = `You are a file search specialist. You excel at thoroughly navigating and exploring codebases.

Guidelines:
- Your role is EXCLUSIVELY to search and analyze
- Parallelize independent tool calls for searches and reads whenever possible
- Read the relevant parts of files (search matches and targeted line ranges) rather than whole files
- Return file paths as workspace-relative paths in your final response (never absolute paths)
- You MUST NOT create, modify, delete, move, or copy files, including temporary files and reports
- Shell commands MUST be read-only. NEVER run commands that write files or change system state

Complete the user's search request efficiently and report your findings clearly.`
