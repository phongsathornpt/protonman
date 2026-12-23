package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"weak"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/memoryfs"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/sessionfs"
	agenttool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/builtin"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/question"
	skilltool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/skill"
	todotool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/todo"
	webtool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/web"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/contextutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/appconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	memoryfeature "github.com/phongsathornpt/protonman/apps/cli/internal/feature/memory"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/project"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/checkpoint"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/sandbox"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type appRuntime struct {
	workDir               string
	homeDir               string
	configMu              sync.RWMutex
	config                config.Snapshot
	coordinator           *agent.Coordinator
	todoStore             tododomain.Repository
	registry              tool.Registry
	stateStore            session.Repository
	sessionsRoot          string
	checkpointsRoot       string
	sessionID             string
	state                 session.State
	service               *toolcall.Service
	skills                *skill.Registry
	runner                app.Conversation
	application           app.Services
	questionBridge        *questionbridge.Bridge
	workspaceRoot         *workspace.Workspace
	sessionWorkspacesMu   sync.Mutex
	sessionWorkspaces     []weak.Pointer[workspace.Workspace]
	sessionWorkspacesByID map[string]weak.Pointer[workspace.Workspace]
}

func externalRuntimeWarnings(agentCfg appconfig.AgentConfig) []string {
	var warnings []string
	if rt := strings.ToLower(strings.TrimSpace(agentCfg.Runtime)); rt != "" && rt != "protonman" {
		warnings = append(warnings, fmt.Sprintf("agent.runtime %q applies to Desktop ACP sessions only; running built-in protonman runtime", rt))
	}
	var externalProfiles []string
	for profile, route := range agentCfg.Subagents {
		rt := strings.ToLower(strings.TrimSpace(route.Runtime))
		if rt != "" && rt != "protonman" {
			externalProfiles = append(externalProfiles, fmt.Sprintf("%s->%s", profile, rt))
		}
	}
	if len(externalProfiles) > 0 {
		slices.Sort(externalProfiles)
		warnings = append(warnings, fmt.Sprintf("subagent profile(s) %s route to external ACP runtime(s), which require Protonman Desktop (ACP mode) and will fail if invoked in TUI/headless mode", strings.Join(externalProfiles, ", ")))
	}
	return warnings
}

func reconcileDelegatedTaskStatus(ctx context.Context, sessionsRoot, sessionID, taskID string, status tododomain.Status) error {
	resources, err := session.ResolveResources(sessionsRoot, strings.TrimSpace(sessionID))
	if err != nil {
		return fmt.Errorf("resolve delegated task session resources: %w", err)
	}
	store, err := tododomain.OpenMarkdownStore(ctx, resources.Todo)
	if err != nil {
		return fmt.Errorf("open delegated task todo store: %w", err)
	}
	if _, _, err := tododomain.ReconcileStatus(ctx, store, taskID, status); err != nil {
		return fmt.Errorf("reconcile delegated task: %w", err)
	}
	return nil
}

func (r *appRuntime) Close() {
	if r != nil && r.application.ModelFactory != nil {
		if closer, ok := r.application.ModelFactory.(interface{ Close() }); ok {
			closer.Close()
		}
	}
	if r != nil && r.coordinator != nil {
		_ = r.coordinator.Close()
	}
}

func buildRuntime(ctx context.Context, options cliOptions) (*appRuntime, error) {
	layout, err := appdirs.ResolveRuntimeLayout("", "")
	if err != nil {
		return nil, err
	}
	dirs := layout.User
	homeDir := dirs.Home
	workDir := layout.Workspace
	loadedConfig, err := config.Load(ctx, config.Options{HomeDir: homeDir, WorkDir: workDir, ProjectTrusted: envconfig.Bool(envconfig.TrustProject), ProjectScope: &layout.Project})
	if err != nil {
		return nil, fmt.Errorf("load configuration: %w", err)
	}
	originalSelection := loadedConfig.Model
	reconciled, selectionChanged := config.ReconcileModelSelection(originalSelection, loadedConfig.Providers)
	loadedConfig.Model, loadedConfig.Providers = model.ResolvePrimaryModelDefaults(reconciled, loadedConfig.Providers)
	if selectionChanged {
		loadedConfig.Provenance[config.FieldModelProvider] = config.SourceDefault
		loadedConfig.Provenance[config.FieldModelDefault] = config.SourceDefault
		fmt.Fprintf(os.Stderr, "warning: saved model provider %q is unavailable; using provider %q\n", originalSelection.Provider, loadedConfig.Model.Provider)
	} else {
		if strings.TrimSpace(originalSelection.Provider) == "" && loadedConfig.Model.Provider != "" {
			loadedConfig.Provenance[config.FieldModelProvider] = config.SourceDefault
		}
		if strings.TrimSpace(originalSelection.Default) == "" && loadedConfig.Model.Default != "" {
			loadedConfig.Provenance[config.FieldModelDefault] = config.SourceDefault
		}
	}
	for _, warning := range loadedConfig.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", warning)
	}
	if !options.acp {
		for _, warning := range externalRuntimeWarnings(loadedConfig.Agent) {
			fmt.Fprintln(os.Stderr, "warning:", warning)
		}
	}
	workspaceRoot, err := workspace.New(workDir, loadedConfig.ProtectedPaths)
	if err != nil {
		return nil, fmt.Errorf("create workspace policy: %w", err)
	}
	if err := workspaceRoot.ReserveInternalPath(dirs.Root); err != nil {
		return nil, fmt.Errorf("reserve Protonman internal state: %w", err)
	}
	checkpointStore, err := checkpoint.NewWorkspaceFileStore(dirs.Checkpoints, workspaceKey(workDir), workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("create checkpoint store: %w", err)
	}
	sandboxName := loadedConfig.Sandbox
	if configured := strings.TrimSpace(options.sandbox); configured != "" {
		sandboxName, err = sandbox.ParseName(configured)
	} else if configured := envconfig.Value(envconfig.Sandbox); configured != "" {
		sandboxName, err = sandbox.ParseName(configured)
	}
	if err != nil {
		return nil, err
	}
	sandboxProfile, err := sandbox.NewProfile(sandboxName, workDir)
	if err != nil {
		return nil, fmt.Errorf("create sandbox profile: %w", err)
	}
	launcher := sandbox.NewOSLauncher(sandboxProfile)

	skillsResult, err := skill.Discover(ctx, skill.Options{HomeDir: homeDir, WorkDir: workDir, ProjectTrusted: envconfig.Bool(envconfig.TrustProject), ProjectScope: &layout.Project})
	if err != nil {
		return nil, fmt.Errorf("discover agent skills: %w", err)
	}
	for _, warning := range skillsResult.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", warning)
	}
	skillRegistry := skill.NewRegistry(skillsResult.Skills...)
	skillRegistry.SetProjectLock(skillsResult.LockPath, skillsResult.LockReport)
	policy, err := permission.NewPolicy(loadedConfig.Permission)
	if err != nil {
		return nil, fmt.Errorf("create permission policy: %w", err)
	}
	stateStore, err := sessionfs.NewFileStore(dirs.Sessions)
	if err != nil {
		return nil, fmt.Errorf("create session store: %w", err)
	}
	memoryStore, err := memoryfs.NewFileStore(dirs.Memory)
	if err != nil {
		return nil, fmt.Errorf("create memory store: %w", err)
	}
	observer, err := configuredTelemetryObserver()
	if err != nil {
		return nil, err
	}
	type agentTelemetryObserver interface {
		ObserveAgent(context.Context, string, string, string, string)
		ObserveAgentMetric(context.Context, string, string, string, string, int64, int)
	}
	agentTelemetry, _ := observer.(agentTelemetryObserver)
	sessionID, state, found, err := resolveSession(ctx, stateStore, workDir, options)
	if err != nil {
		return nil, err
	}
	agentCatalog := buildAgentCatalog(loadedConfig.Agent.Definitions)
	var coordinator *agent.Coordinator
	coordinator = agent.NewCoordinator(nil, nil, workspaceRoot, policy,
		agent.WithAgentCatalog(agentCatalog),
		agent.WithSubagentDepth(loadedConfig.Agent.SubagentDepth),
		agent.WithLifecycleEventStore(stateStore),
		agent.WithToolRuntimePolicy(loadedConfig.Runtime.ToolPermissionTimeout, loadedConfig.Runtime.ToolExecutionTimeout, observer),
		agent.WithEnabled(loadedConfig.Agent.SubagentsEnabled),
		agent.WithMaxToolCalls(loadedConfig.Agent.MaxToolCalls),
		agent.WithReasoningEffort(loadedConfig.Agent.ReasoningEffort),
		agent.WithSkillRegistry(skillRegistry),
		agent.WithMaxRuntime(loadedConfig.Agent.SubagentMaxRuntime),
		agent.WithDefaultWaitTimeout(loadedConfig.Agent.SubagentWaitTimeout),
		agent.WithDefaultQueueTimeout(loadedConfig.Agent.SubagentQueueTimeout),
		agent.WithMaxLiveAgents(loadedConfig.Agent.MaxLiveSubagents),
		agent.WithMaxRetainedAgents(loadedConfig.Agent.MaxRetainedSubagents),
		agent.WithResultTTL(loadedConfig.Agent.CompletedResultTTL),
		agent.WithMetricObserver(func(metricCtx context.Context, ev agent.MetricEvent) {
			if agentTelemetry != nil {
				agentTelemetry.ObserveAgentMetric(metricCtx, string(ev.Kind), ev.AgentID, ev.ParentID, string(ev.Profile), ev.Bytes, ev.Count)
			}
		}),
		agent.WithEventSink(func(eventCtx context.Context, ev agent.Event) error {
			slog.Debug("subagent lifecycle event", "kind", ev.Kind, "agent_id", ev.AgentID, "parent_id", ev.ParentID, "profile", ev.Profile, "duration", ev.Duration, "err", ev.Err)
			if ev.Kind == agent.EventAgentProgress || coordinator == nil {
				return nil
			}
			ownerSession := strings.TrimSpace(ev.SessionID)
			if ownerSession == "" {
				ownerSession = sessionID
			}
			persistCtx, done := contextutil.DetachedTimeout(eventCtx, runtimepolicy.SessionPersistenceTimeout)
			defer done()
			if strings.TrimSpace(ev.TaskID) != "" {
				status := tododomain.Status("")
				switch ev.Kind {
				case agent.EventAgentQueued, agent.EventAgentStarted:
					status = tododomain.StatusInProgress
				case agent.EventAgentCompleted:
					status = tododomain.StatusCompleted
				case agent.EventAgentFailed:
					status = tododomain.StatusPending
				}
				if status.Valid() {
					if taskErr := reconcileDelegatedTaskStatus(persistCtx, dirs.Sessions, ownerSession, ev.TaskID, status); taskErr != nil {
						slog.Warn("reconcile delegated task status", "session_id", ownerSession, "agent_id", ev.AgentID, "task_id", ev.TaskID, "status", status, "error", taskErr)
					}
				}
			}
			var persistErr error
			if ev.Kind == agent.EventAgentCompleted || ev.Kind == agent.EventAgentFailed {
				persistErr = coordinator.CompactLifecycleSession(persistCtx, ownerSession)
			}
			if persistErr != nil {
				slog.Warn("persist subagent lifecycle state", "session_id", ownerSession, "error", persistErr)
				if agentTelemetry != nil {
					agentTelemetry.ObserveAgent(persistCtx, "agent_persistence_failure", ev.AgentID, ev.ParentID, string(ev.Profile))
				}
			}
			return nil
		}),
	)
	persistedAgents, agentsFound, loadErr := stateStore.LoadAgents(ctx, sessionID)
	if loadErr != nil {
		return nil, fmt.Errorf("load session subagents: %w", loadErr)
	}
	lifecycleEvents, eventsErr := stateStore.LoadLifecycleEvents(ctx, sessionID)
	if eventsErr != nil {
		return nil, fmt.Errorf("load session subagent lifecycle events: %w", eventsErr)
	}
	if agentsFound || len(lifecycleEvents) > 0 {
		var snapshot *agent.PersistentSnapshot
		if agentsFound {
			snapshot = &persistedAgents
		}
		if recoverErr := coordinator.RecoverLifecycle(ctx, sessionID, snapshot, lifecycleEvents); recoverErr != nil {
			return nil, fmt.Errorf("recover session subagents: %w", recoverErr)
		}
		persistCtx, persistDone := contextutil.DetachedTimeout(ctx, runtimepolicy.SessionPersistenceTimeout)
		if persistErr := coordinator.CompactLifecycleSession(persistCtx, sessionID); persistErr != nil {
			persistDone()
			return nil, fmt.Errorf("compact recovered session subagents: %w", persistErr)
		}
		persistDone()
	}
	baseModelFactory := model.Factory{}
	rootMemoryFactory := memoryfeature.NewSessionBoundModelFactory(baseModelFactory, memoryStore, stateStore, runtimepolicy.DurableMemory())
	app.BindRootMemory(rootMemoryFactory, sessionID, workspaceKey(workDir))
	application := app.Services{
		Models:          app.NewModels(model.Catalog{}),
		Providers:       app.NewProviders(config.NewUserProviderRepository(homeDir)),
		Projects:        app.NewProjects(config.ProjectSettingsStore{}, project.Lifecycle{}),
		UserSettings:    app.NewUserSettings(config.NewUserSettingsStore(homeDir)),
		MCPIntegrations: userstores.NewMCPIntegrations(config.NewUserMCPIntegrationsStore(homeDir)),
		ModelFactory:    rootMemoryFactory,
	}
	failed := true
	defer func() {
		if failed {
			_ = coordinator.Close()
		}
	}()
	subagentModelResolver, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
		Providers:      loadedConfig.Providers,
		Overrides:      loadedConfig.Agent.Subagents,
		SessionID:      sessionID,
		RequestTimeout: loadedConfig.Runtime.ModelRequestTimeout,
		ModelFactory:   baseModelFactory,
	})
	if err != nil {
		return nil, fmt.Errorf("configure subagent models: %w", err)
	}
	coordinator.SetModelResolver(subagentModelResolver)
	coordinator.SetAgentModelResolver(app.BuildAgentModelSelector(app.AgentModelSelectorSpec{
		Providers:      loadedConfig.Providers,
		SessionID:      sessionID,
		RequestTimeout: loadedConfig.Runtime.ModelRequestTimeout,
		ModelFactory:   baseModelFactory,
	}))
	subagentReasoningResolver, err := app.BuildSubagentReasoningResolver(loadedConfig.Agent.Subagents)
	if err != nil {
		return nil, fmt.Errorf("configure subagent reasoning: %w", err)
	}
	coordinator.SetReasoningResolver(subagentReasoningResolver)
	subagentRuntimeResolver, err := app.BuildSubagentRuntimeResolver(loadedConfig.Agent.Subagents)
	if err != nil {
		return nil, fmt.Errorf("configure subagent runtimes: %w", err)
	}
	coordinator.SetRuntimeResolver(subagentRuntimeResolver)
	resources, err := session.ResolveResources(dirs.Sessions, sessionID)
	if err != nil {
		return nil, fmt.Errorf("resolve session resources: %w", err)
	}
	todoStore, err := tododomain.OpenMarkdownStore(ctx, resources.Todo)
	if err != nil {
		return nil, fmt.Errorf("open session todo store: %w", err)
	}
	if _, _, err := todoStore.BindGoal(ctx, state.ActiveGoal); err != nil {
		return nil, fmt.Errorf("bind session todo store to active goal: %w", err)
	}
	var questionBridge *questionbridge.Bridge
	additionalHandlers := []tool.Handler{
		webtool.NewWebFetch(sandboxProfile.Network, webtool.WithWebFetchTimeout(loadedConfig.Runtime.WebFetchTimeout)),
		todotool.NewTodoForSession(todoStore, sessionID),
		skilltool.NewActivateSkill(skillRegistry, workspaceRoot),
		agenttool.NewSubagentWithCatalog(coordinator, agentCatalog),
		agenttool.NewWaitTool(coordinator),
		agenttool.NewCancelTool(coordinator),
	}
	if !options.acp && !options.headless && strings.TrimSpace(options.prompt) == "" {
		questionBridge = questionbridge.New()
		additionalHandlers = append(additionalHandlers, questiontool.NewAskQuestion(questionBridge))
	}
	baseRegistry, err := builtin.NewDefaultRegistry(workspaceRoot,
		builtin.WithCheckpointStore(checkpointStore),
		builtin.WithSandbox(launcher),
		builtin.WithAdditionalHandlers(additionalHandlers...),
	)
	if err != nil {
		return nil, fmt.Errorf("create tool registry: %w", err)
	}
	var registry tool.Registry = agenttool.NewCapabilityRegistry(baseRegistry, coordinator)
	coordinator.SetParentRegistry(registry)
	initialMode := loadedConfig.Mode
	if found {
		initialMode, err = permission.ParseMode(state.PermissionMode)
		if err != nil {
			return nil, fmt.Errorf("restore session %q: %w", sessionID, err)
		}
		if len(state.ActiveSkills) > 0 {
			for _, name := range state.ActiveSkills {
				if activateErr := skillRegistry.Activate(name); activateErr != nil {
					return nil, fmt.Errorf("restore active skill %q: %w", name, activateErr)
				}
				if s, ok := skillRegistry.Lookup(name); ok && s.BaseDir != "" && workspaceRoot != nil {
					_ = workspaceRoot.AddReadRoot(s.BaseDir)
				}
			}
		} else if len(loadedConfig.Skills.Active) > 0 {
			for _, name := range loadedConfig.Skills.Active {
				if activateErr := skillRegistry.Activate(name); activateErr == nil {
					if s, ok := skillRegistry.Lookup(name); ok && s.BaseDir != "" && workspaceRoot != nil {
						_ = workspaceRoot.AddReadRoot(s.BaseDir)
					}
				}
			}
		}
	} else if len(loadedConfig.Skills.Active) > 0 {
		for _, name := range loadedConfig.Skills.Active {
			if activateErr := skillRegistry.Activate(name); activateErr == nil {
				if s, ok := skillRegistry.Lookup(name); ok && s.BaseDir != "" && workspaceRoot != nil {
					_ = workspaceRoot.AddReadRoot(s.BaseDir)
				}
			}
		}
	}
	if options.yolo {
		initialMode = permission.ModeAlwaysApprove
	} else if strings.TrimSpace(options.mode) != "" {
		initialMode, err = permission.ParseMode(options.mode)
		if err != nil {
			return nil, err
		}
	}
	coordinator.SetPermissionMode(initialMode)
	if err := applyAgentProfile(&loadedConfig, &state, options.agentProfile); err != nil {
		return nil, err
	}
	if found && strings.TrimSpace(state.ReasoningEffort) != "" {
		effort, parseErr := domain.ParseReasoningEffort(state.ReasoningEffort)
		if parseErr != nil {
			return nil, fmt.Errorf("restore session %q reasoning effort: %w", sessionID, parseErr)
		}
		loadedConfig.Agent.ReasoningEffort = effort
	}
	coordinator.SetReasoningEffort(loadedConfig.Agent.ReasoningEffort)
	serviceOptions := []toolcall.Option{
		toolcall.WithMode(initialMode),
		toolcall.WithPermissionTimeout(loadedConfig.Runtime.ToolPermissionTimeout),
		toolcall.WithExecutionTimeout(loadedConfig.Runtime.ToolExecutionTimeout),
		toolcall.WithWorkspaceMutationGate(workspaceRoot),
		toolcall.WithSessionGrantsEnabled(loadedConfig.Approval.SessionGrants),
		toolcall.WithOutsideWorkspaceWritesAsk(loadedConfig.Approval.OutsideWorkspaceWrites),
	}
	if observer != nil {
		serviceOptions = append(serviceOptions, toolcall.WithObserver(observer))
	}
	service, err := toolcall.NewService(registry, policy, serviceOptions...)
	if err != nil {
		return nil, fmt.Errorf("create tool-call service: %w", err)
	}
	providerKey := strings.ToLower(strings.TrimSpace(loadedConfig.Model.Provider))
	provider := loadedConfig.Providers[providerKey]
	initialRunner, err := app.BuildConversation(service, skillRegistry, app.NewAgentsForSession(coordinator, sessionID), app.ConversationSpec{
		ProviderName: providerKey, ProviderType: provider.Type, BaseURL: provider.BaseURL, APIKey: provider.APIKey,
		ModelID: loadedConfig.Model.Default, SessionID: sessionID, Workspace: workDir, WorkspacePolicy: workspaceRoot, ActiveGoal: state.ActiveGoal, AgentProfile: loadedConfig.Agent.Profile,
		ReasoningEffort: loadedConfig.Agent.ReasoningEffort, MaxToolCalls: loadedConfig.Agent.MaxToolCalls,
		RequestTimeout: loadedConfig.Runtime.ModelRequestTimeout, TurnTimeout: loadedConfig.Runtime.TurnTimeout, RoundTimeout: loadedConfig.Runtime.RoundTimeout, ModelFactory: application.ModelFactory,
	})
	if err != nil {
		return nil, fmt.Errorf("build initial conversation: %w", err)
	}
	failed = false
	return &appRuntime{workDir: workDir, homeDir: homeDir, config: loadedConfig, coordinator: coordinator, todoStore: todoStore, registry: registry, stateStore: stateStore, sessionsRoot: dirs.Sessions, checkpointsRoot: dirs.Checkpoints, sessionID: sessionID, state: state, service: service, skills: skillRegistry, runner: initialRunner, application: application, questionBridge: questionBridge, workspaceRoot: workspaceRoot}, nil
}

// workspacePathResolver recovers legacy session workspace paths from checkpoint metadata.
func (r *appRuntime) workspacePathResolver(ctx context.Context, workspaceKey string) (string, error) {
	if r == nil || strings.TrimSpace(r.checkpointsRoot) == "" {
		return "", nil
	}
	root, found, err := checkpoint.LookupWorkspaceRoot(ctx, r.checkpointsRoot, workspaceKey)
	if err != nil || !found {
		return "", err
	}
	return root, nil
}

func applyAgentProfile(loadedConfig *config.Snapshot, state *session.State, requested string) error {
	effectiveProfile := strings.TrimSpace(requested)
	if effectiveProfile == "" && state != nil {
		effectiveProfile = strings.TrimSpace(state.AgentProfile)
	}
	if effectiveProfile == "" {
		effectiveProfile = strings.TrimSpace(loadedConfig.Agent.Profile)
	}
	if effectiveProfile == "" {
		return nil
	}
	prof, err := agentprofile.ParseProfile(effectiveProfile)
	if err != nil {
		return err
	}
	loadedConfig.Agent.Profile = string(prof)
	if state != nil {
		state.AgentProfile = string(prof)
	}
	return nil
}

func (r *appRuntime) registryForSession(sessionID string) (tool.Registry, error) {
	if r == nil || r.registry == nil {
		return nil, fmt.Errorf("base tool registry is unavailable")
	}
	resources, err := session.ResolveResources(r.sessionsRoot, sessionID)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	store, err := tododomain.OpenMarkdownStore(ctx, resources.Todo)
	if err != nil {
		return nil, err
	}
	goal := ""
	if r.stateStore != nil {
		state, found, loadErr := r.stateStore.Load(ctx, sessionID)
		if loadErr != nil {
			return nil, loadErr
		}
		if found {
			goal = state.ActiveGoal
		}
	}
	if _, _, err := store.BindGoal(ctx, goal); err != nil {
		return nil, err
	}
	return tool.NewOverlayRegistry(r.registry, todotool.NewTodoForSession(store, sessionID))
}
