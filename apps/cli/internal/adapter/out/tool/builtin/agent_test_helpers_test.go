package builtin

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func withAgentTools(coordinator *agent.Coordinator) RegistryOption {
	return WithAdditionalHandlers(agenttool.NewSubagent(coordinator), agenttool.NewWaitTool(coordinator), agenttool.NewCancelTool(coordinator))
}
