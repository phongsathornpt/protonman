// Command protonman starts the Protonman coding-agent TUI or a headless run.
package main

import (
	"context"
	"fmt"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui"
	configadapter "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	mcpadapter "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/mcp"
	todotool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/todo"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/contextutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	coretelemetry "github.com/phongsathornpt/protonman/apps/cli/internal/core/telemetry"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/telemetry"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func configureACPMCP(ctx context.Context, cwd string, registry tool.Registry, configs []acp.MCPServerConfig) (io.Closer, error) {
	registrar, ok := registry.(tool.DynamicRegistrar)
	if !ok {
		return nil, fmt.Errorf("session registry does not support dynamic MCP registration")
	}
	servers := make([]mcpadapter.ManagedServer, 0, len(configs))
	for _, config := range configs {
		server, err := mcpadapter.NewStdioServer(config.Name, config.Command, config.Args, config.Env, cwd)
		if err != nil {
			for _, started := range servers {
				_ = started.Close()
			}
			return nil, err
		}
		servers = append(servers, server)
	}
	manager, err := mcpadapter.NewManager(servers...)
	if err != nil {
		for _, server := range servers {
			_ = server.Close()
		}
		return nil, err
	}
	if err := manager.Bind(ctx, registrar); err != nil {
		_ = manager.Close()
		return nil, err
	}
	return manager, nil
}

func main() {
	// Soft heap limit (see cmd/protonman-desktop-wails): bounds retained
	// startup/list churn memory in long-lived TUI and ACP-server modes.
	// Explicit GOMEMLIMIT/GOGC environment values always win.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(64 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if handled, err := runSessionCommand(ctx, args); handled {
		return err
	}
	if handled, err := runUpdateCommand(ctx, args); handled {
		return err
	}
	options, err := parseArgs(args)
	if err != nil {
		return fmt.Errorf("%v\n\n%s", err, usage())
	}
	if options.help {
		fmt.Fprint(os.Stdout, usage())
		return nil
	}
	if options.version {
		fmt.Fprintf(os.Stdout, "%s %s\n", buildinfo.Name, buildinfo.Version())
		return nil
	}

	restoreDebugLogger, err := telemetry.ConfigureDebugLogger(envconfig.Value(envconfig.DebugLog))
	if err != nil {
		return fmt.Errorf("configure debug logging: %w", err)
	}
	defer restoreDebugLogger()
	slog.DebugContext(ctx, "protonman debug logging enabled")

	runtimeState, err := buildRuntime(ctx, options)
	if err != nil {
		return err
	}
	defer runtimeState.Close()

	if options.acp {
		memories, memoryErr := buildACPMemories(ctx)
		if memoryErr != nil {
			return memoryErr
		}
		server, serverErr := acp.New(
			runtimeState.service, runtimeState.registry, runtimeState.runner,
			acp.WithSessions(app.NewSessions(runtimeState.stateStore).
				WithTodoOpener(todo.OpenGoalBoundStore).
				WithWorkspacePathResolver(runtimeState.workspacePathResolver)),
			acp.WithMemories(memories),
			acp.WithAgents(app.NewAgents(runtimeState.coordinator)),
			acpSessionRuntimeOption(runtimeState),
			acp.WithSessionConfigModelOptions(acpSessionModelOptionsProvider(runtimeState)),
			acp.WithProvidersControl(acpProvidersControl(runtimeState)),
			acp.WithPermissionsControl(acpPermissionsControl(runtimeState)),
			acp.WithProfilesControl(acpProfilesControl(runtimeState)),
			acp.WithProjectSettings(userstores.NewProjectSettings(configadapter.NewUserDesktopProjectSettingsStore(""))),
			acp.WithSessionRegistryAccessFactory(func(sessionID, cwd string, folders []acp.AuthorizedFolder) (tool.Registry, error) {
				return runtimeState.registryForACPSessionFolders(sessionID, cwd, folders)
			}),
			acp.WithMCPRegistryConfigurer(configureACPMCP),
			acp.WithSkills(runtimeState.skills, runtimeState.application.SaveActiveSkills),
		)
		if serverErr != nil {
			return fmt.Errorf("create ACP server: %w", serverErr)
		}
		if runtimeState.coordinator != nil {
			runtimeState.coordinator.SetExternalExecutor(server.SubagentExternalExecutor())
		}
		return server.Serve(ctx, os.Stdin, os.Stdout)
	}
	headlessPrompt := strings.TrimSpace(options.prompt)
	if options.headless && headlessPrompt == "" {
		headlessPrompt, err = readStdinPrompt()
		if err != nil {
			return err
		}
	}
	if headlessPrompt != "" {
		if runtimeState.coordinator != nil {
			runtimeState.coordinator.SetExternalExecutor(newCodexExternalExecutor())
		}
		return runHeadless(ctx, headlessInvocation{
			service:       runtimeState.service,
			registry:      runtimeState.registry,
			skillRegistry: runtimeState.skills,
			stateStore:    runtimeState.stateStore,
			sessionID:     runtimeState.sessionID,
			state:         runtimeState.state,
			prompt:        headlessPrompt,
			outputFormat:  options.output,
			turnRunner:    runtimeState.runner,
			agents:        app.NewAgents(runtimeState.coordinator),
		})
	}
	if !stdinIsTerminal() || !stdoutIsTerminal() {
		return fmt.Errorf("refusing to start the TUI without a terminal; use -p, --headless, or --acp")
	}
	if runtimeState.coordinator != nil {
		runtimeState.coordinator.SetExternalExecutor(newCodexExternalExecutor())
	}

	bubbleUI, uiErr := tui.NewBubbleTea(
		runtimeState.service,
		runtimeState.registry,
		runtimeState.todoStore,
		tui.WithQuestionBridge(runtimeState.questionBridge),
		tui.WithApplicationServices(runtimeState.application),
		tui.WithWorkDir(runtimeState.workDir),
		tui.WithReadResolver(runtimeState.workspaceRoot.ResolveExistingRead),
		tui.WithSessionID(runtimeState.sessionID),
		tui.WithSessions(app.NewSessions(runtimeState.stateStore).
			WithSessionsRoot(runtimeState.sessionsRoot).
			WithTodoOpener(todo.OpenGoalBoundStore).
			WithWorkspacePathResolver(runtimeState.workspacePathResolver), workspaceKey(runtimeState.workDir)),
		tui.WithTodoHandlerFactory(todotool.NewTodoForSession),
		tui.WithInitialMessages(session.ToModelMessages(runtimeState.state.Messages)),
		tui.WithActiveGoal(runtimeState.state.ActiveGoal),
		tui.WithLowConcurrencyMode(runtimeState.state.LowConcurrencyMode),
		tui.WithSkills(runtimeState.skills),
		tui.WithModelConfig(runtimeState.config.Model, runtimeState.config.Providers),
		tui.WithAgentConfig(runtimeState.config.Agent),
		tui.WithRuntimeConfig(runtimeState.config.Runtime),
		tui.WithProjectContext(envconfig.Bool(envconfig.TrustProject), runtimeState.config.Sources, runtimeState.config.Provenance),
		tui.WithBubbleTeaRunner(runtimeState.runner),
		tui.WithCoordinator(runtimeState.coordinator),
	)
	if uiErr != nil {
		return fmt.Errorf("create Bubble Tea UI: %w", uiErr)
	}
	runErr := bubbleUI.Run(ctx)
	activeSkills := []string{}
	if runtimeState.skills != nil {
		activeSkills = runtimeState.skills.ActivatedList()
	}
	saveCtx, cancelSave := contextutil.DetachedTimeout(ctx, runtimepolicy.SessionPersistenceTimeout)
	defer cancelSave()
	activeSessionID := runtimeState.sessionID
	if id := strings.TrimSpace(bubbleUI.SessionID()); id != "" {
		activeSessionID = id
	}
	nextState := session.State{
		SessionID:          activeSessionID,
		Revision:           runtimeState.state.Revision,
		WorkspaceKey:       runtimeState.state.WorkspaceKey,
		WorkspaceName:      runtimeState.state.WorkspaceName,
		WorkspacePath:      runtimeState.state.WorkspacePath,
		Title:              runtimeState.state.Title,
		ClientSystemPrompt: runtimeState.state.ClientSystemPrompt,
		CreatedAt:          runtimeState.state.CreatedAt,
		PermissionMode:     runtimeState.service.Mode().String(),
		ActiveSkills:       activeSkills,
		ActiveGoal:         bubbleUI.ActiveGoal(),
		AgentProfile:       bubbleUI.AgentProfile(),
		ModelProvider:      runtimeState.state.ModelProvider,
		ModelID:            runtimeState.state.ModelID,
		ReasoningEffort:    reasoningSetting(bubbleUI.ReasoningEffort()),
		LowConcurrencyMode: bubbleUI.LowConcurrencyMode(),
		Messages:           session.FromModelMessages(bubbleUI.SessionState()),
	}
	if activeSessionID != runtimeState.sessionID {
		nextState.Revision = 0
		nextState.Title = ""
		nextState.ClientSystemPrompt = ""
		nextState.CreatedAt = time.Time{}
		nextState.ModelProvider = ""
		nextState.ModelID = ""
	}
	mergeExistingSessionMetadata(saveCtx, runtimeState.stateStore, activeSessionID, &nextState)
	saveErr := runtimeState.stateStore.Save(saveCtx, activeSessionID, nextState)
	if runErr != nil && saveErr != nil {
		return fmt.Errorf("run terminal UI: %v; save session: %w", runErr, saveErr)
	}
	if runErr != nil {
		return fmt.Errorf("run terminal UI: %w", runErr)
	}
	if saveErr != nil {
		return fmt.Errorf("save session: %w", saveErr)
	}
	return nil
}

func configuredTelemetryObserver() (coretelemetry.Observer, error) {
	switch strings.ToLower(envconfig.Value(envconfig.Telemetry)) {
	case "", "off", "false", "0":
		return nil, nil
	case "stderr":
		logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
		observer, err := telemetry.NewSlogObserver(logger)
		if err != nil {
			return nil, fmt.Errorf("create telemetry observer: %w", err)
		}
		return observer, nil
	default:
		return nil, fmt.Errorf("unsupported %s value %q", envconfig.Telemetry, envconfig.Value(envconfig.Telemetry))
	}
}

func reasoningSetting(effort domain.ReasoningEffort) string {
	if effort == domain.ReasoningDefault {
		return "auto"
	}
	return string(effort)
}
