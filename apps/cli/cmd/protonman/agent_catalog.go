package main

import (
	"sort"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func buildAgentCatalog(configured map[string]config.AgentDefinitionConfig) *agentcatalog.Catalog {
	base, err := agentcatalog.DefaultCatalog()
	if err != nil || base == nil {
		return base
	}
	if len(configured) == 0 {
		return base
	}
	generalDef, _ := base.Get("general")
	exploreDef, _ := base.Get("explore")
	byID := make(map[string]agentcatalog.Definition, len(base.List())+len(configured))
	order := make([]string, 0, len(base.List())+len(configured))
	for _, def := range base.List() {
		byID[def.ID] = def
		order = append(order, def.ID)
	}
	newIDs := make([]string, 0, len(configured))
	for rawID, cfg := range configured {
		id := agentcatalog.NormalizeID(rawID)
		if id == "" {
			continue
		}
		def, exists := byID[id]
		if !exists {
			def = agentcatalog.Definition{
				ID:                id,
				Name:              id,
				Mode:              agentcatalog.ModeAll,
				ReasoningEffort:   generalDef.ReasoningEffort,
				Mutating:          cfg.Mutating,
				AllowedKinds:      append([]tool.Kind(nil), generalDef.AllowedKinds...),
				GroundingEvidence: generalDef.GroundingEvidence,
			}
			newIDs = append(newIDs, id)
		}
		if cfg.Mode != "" {
			if mode, err := agentcatalog.ParseMode(cfg.Mode); err == nil {
				def.Mode = mode
			}
		}
		if cfg.Description != "" {
			def.Description = cfg.Description
		}
		if cfg.SystemPrompt != "" {
			def.SystemPrompt = cfg.SystemPrompt
		}
		if cfg.Provider != "" && cfg.Model != "" {
			def.Model = &agentcatalog.ModelRef{Provider: cfg.Provider, Model: cfg.Model, Variant: cfg.Variant}
		}
		if cfg.ReasoningEffort != "" {
			def.ReasoningEffort = cfg.ReasoningEffort
		}
		if cfg.Hidden {
			def.Hidden = true
		}
		def.Mutating = cfg.Mutating
		if def.Mutating {
			if len(def.AllowedKinds) == 0 {
				def.AllowedKinds = append([]tool.Kind(nil), generalDef.AllowedKinds...)
			}
		} else {
			def.AllowedKinds = append([]tool.Kind(nil), exploreDef.AllowedKinds...)
		}
		if def.GroundingEvidence == "" {
			def.GroundingEvidence = tool.EvidenceWorkspace
		}
		byID[id] = def
	}
	sort.Strings(newIDs)
	order = append(order, newIDs...)
	defs := make([]agentcatalog.Definition, 0, len(order))
	for _, id := range order {
		if def, ok := byID[id]; ok {
			defs = append(defs, def)
		}
	}
	catalog, err := agentcatalog.New(defs...)
	if err != nil {
		return base
	}
	return catalog
}
