package app

import (
	"context"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

// ToolService is the application boundary inbound adapters use to execute tool
// calls and manage permission mode, rules, prompts, and temporary call guards
// without depending directly on internal/engine/toolcall.
type ToolService interface {
	Mode() permission.Mode
	SetMode(permission.Mode) error
	Policy() *permission.Policy
	AddRule(permission.Rule) error
	RemoveRule(permission.Rule) bool
	SetPrompt(permission.Prompt)
	SetCallGuard(permission.CallGuard)
	Call(context.Context, tool.Call) (tool.Result, error)
}
