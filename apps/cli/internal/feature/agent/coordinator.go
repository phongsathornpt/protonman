package agent

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

const (
	defaultMaxConcurrency    = 4
	defaultMaxToolCalls      = runtimepolicy.TurnMaxToolCalls
	defaultMaxRuntime        = runtimepolicy.AgentMaxRuntime
	defaultWaitTimeout       = runtimepolicy.AgentWaitTimeout
	defaultQueueTimeout      = runtimepolicy.AgentQueueTimeout
	defaultMaxLiveAgents     = runtimepolicy.AgentMaxLive
	defaultMaxRetainedAgents = runtimepolicy.AgentMaxRetained
	defaultResultTTL         = runtimepolicy.AgentResultTTL
	defaultEventQueueSize    = 64
	defaultCloseTimeout      = runtimepolicy.AgentCloseTimeout
	eventEmitTimeout         = runtimepolicy.AgentEventEmitTimeout
	maxSummaryBytes          = 32 * 1024 // 32KB bound for child summaries returned to parent
)

// RunnerFactory builds an injectable turn.Runner for a specific subagent run.
type RunnerFactory func(profile Profile, tools *toolcall.Service) (turn.Runner, error)

// ModelResolver holds immutable per-profile language-model overrides.
// Profiles without an override inherit the current Universal model at admission.
type ModelResolver struct {
	overrides map[Profile]port.LanguageModel
}

// NewModelResolver validates and snapshots explicit subagent model overrides.
func NewModelResolver(overrides map[Profile]port.LanguageModel) (*ModelResolver, error) {
	cloned := make(map[Profile]port.LanguageModel, len(overrides))
	for profile, languageModel := range overrides {
		if !profile.IsSubagent() {
			return nil, fmt.Errorf("model override profile %q is not delegable", profile)
		}
		if languageModel == nil {
			return nil, fmt.Errorf("model override for %s is nil", profile)
		}
		cloned[profile] = languageModel
	}
	return &ModelResolver{overrides: cloned}, nil
}

// Resolve selects an explicit profile model or the caller-provided fallback.
func (r *ModelResolver) Resolve(profile Profile, fallback port.LanguageModel) port.LanguageModel {
	if r != nil {
		if languageModel, ok := r.overrides[profile]; ok {
			return languageModel
		}
	}
	return fallback
}

// ReasoningResolver holds immutable per-profile reasoning overrides.
// ReasoningDefault entries intentionally inherit the current global/profile policy.
type ReasoningResolver struct {
	overrides map[Profile]domain.ReasoningEffort
}

// NewReasoningResolver validates and snapshots explicit subagent reasoning overrides.
func NewReasoningResolver(overrides map[Profile]domain.ReasoningEffort) (*ReasoningResolver, error) {
	cloned := make(map[Profile]domain.ReasoningEffort, len(overrides))
	for profile, effort := range overrides {
		if !profile.IsSubagent() {
			return nil, fmt.Errorf("reasoning override profile %q is not delegable", profile)
		}
		if !effort.Valid() {
			return nil, fmt.Errorf("reasoning override for %s is invalid: %q", profile, effort)
		}
		if effort != domain.ReasoningDefault {
			cloned[profile] = effort
		}
	}
	return &ReasoningResolver{overrides: cloned}, nil
}

// Resolve selects an explicit profile effort or the caller-provided fallback.
func (r *ReasoningResolver) Resolve(profile Profile, fallback domain.ReasoningEffort) domain.ReasoningEffort {
	if r != nil {
		if effort, ok := r.overrides[profile]; ok {
			return effort
		}
	}
	return fallback
}

// AgentStatus describes the live state of an in-flight subagent.
type AgentStatus struct {
	SessionID   string    `json:"session_id,omitempty"`
	ID          string    `json:"id"`
	ParentID    string    `json:"parent_id,omitempty"`
	Profile     Profile   `json:"profile"`
	Agent       string    `json:"agent,omitempty"`
	Description string    `json:"description,omitempty"`
	Depth       int       `json:"depth,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	Model       string    `json:"model,omitempty"`
	Task        string    `json:"task"`
	TaskID      string    `json:"task_id,omitempty"`
	DependsOn   []string  `json:"depends_on,omitempty"`
	Optional    bool      `json:"optional,omitempty"`
	State       State     `json:"state"`
	Version     uint64    `json:"version"`
	StartTime   time.Time `json:"start_time"`
	StartedAt   time.Time `json:"started_at,omitempty"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	ResumedFrom string    `json:"resumed_from,omitempty"`
	ResumedAs   string    `json:"resumed_as,omitempty"`
}

func cloneAgentStatus(status AgentStatus) AgentStatus {
	status.DependsOn = append([]string(nil), status.DependsOn...)
	return status
}

type childToolRuntime struct {
	permissionMode    permission.Mode
	prompt            toolcall.PermissionPrompt
	guard             toolcall.CallGuard
	permissionTimeout time.Duration
	executionTimeout  time.Duration
	observer          toolcall.Observer
}

type agentEntry struct {
	status            AgentStatus
	request           Request
	languageModel     port.LanguageModel
	reasoningEffort   domain.ReasoningEffort
	runtimeID         string
	toolRuntime       childToolRuntime
	dependencies      []*agentEntry
	cancel            context.CancelFunc
	done              chan struct{}
	started           chan struct{}
	startedOnce       sync.Once
	result            Result
	resultRef         ResultRef
	inbox             *messageInbox
	err               error
	completionPending atomic.Bool
}

func (e *agentEntry) closeStarted() {
	e.startedOnce.Do(func() {
		close(e.started)
	})
}

// Coordinator manages subagent execution in bounded, cancellable goroutines.
type Coordinator struct {
	languageModel      port.LanguageModel
	modelResolver      *ModelResolver
	agentModelResolver AgentModelResolverFunc
	reasoningResolver  *ReasoningResolver
	runtimeResolver    *RuntimeResolver
	externalExecutor   ExternalExecutor
	catalog            *agentcatalog.Catalog
	maxDepth           int
	parentRegistry     tool.Registry
	skillRegistry      *skill.Registry
	workspace          *workspace.Workspace
	policy             *permission.Policy

	permissionMode        permission.Mode
	prompt                toolcall.PermissionPrompt
	guard                 toolcall.CallGuard
	toolPermissionTimeout time.Duration
	toolExecutionTimeout  time.Duration
	toolObserver          toolcall.Observer

	sem         chan struct{}
	wsGate      chan struct{}
	wsWriter    chan struct{}
	wsAdmission chan struct{}
	agentsMu    sync.RWMutex
	agents      map[string]*agentEntry
	wg          sync.WaitGroup
	rootCtx     context.Context
	rootStop    context.CancelFunc

	maxToolCalls         int
	reasoningEffort      domain.ReasoningEffort
	maxLiveAgents        int
	maxRetainedAgents    int
	maxRuntime           time.Duration
	waitTimeout          time.Duration
	defaultQueueTimeout  time.Duration
	resultTTL            time.Duration
	closeTimeout         time.Duration
	eventSink            EventSink
	runnerFactory        RunnerFactory
	metricObserver       MetricObserver
	lifecycleStore       LifecycleEventStore
	resultStore          ResultStore
	eventQueue           chan Event
	closeOnce            sync.Once
	closeDone            chan struct{}
	eventMu              sync.RWMutex
	subscribers          map[uint64]chan Event
	subscriberSeq        uint64
	activityMu           sync.Mutex
	activityMailboxes    map[string]*activityMailbox
	resultEventMu        sync.Mutex
	resultEventMailboxes map[string]*resultEventMailbox

	suppressedMu     sync.RWMutex
	suppressedAgents map[string]struct{}

	seq       uint64
	resultSeq atomic.Uint64
	closed    atomic.Bool
	enabled   atomic.Bool
}

// Option configures a Coordinator.
type Option func(*Coordinator)

// WithEnabled configures whether new subagents may be spawned. Existing agents remain manageable.
func WithEnabled(enabled bool) Option {
	return func(c *Coordinator) { c.enabled.Store(enabled) }
}

// WithMaxConcurrency sets the maximum number of concurrent subagent goroutines.
func WithMaxConcurrency(n int) Option {
	return func(c *Coordinator) {
		if n > 0 {
			c.sem = make(chan struct{}, n)
			c.wsGate = make(chan struct{}, n)
			c.wsWriter = make(chan struct{}, 1)
			c.wsAdmission = make(chan struct{}, 1)
		}
	}
}

// WithModelResolver configures optional per-profile model routing for new subagents.
func WithModelResolver(resolver *ModelResolver) Option {
	return func(c *Coordinator) { c.modelResolver = resolver }
}

// AgentModelResolverFunc resolves an explicit provider/model reference to a
// provider-neutral language model. It is supplied at the composition boundary
// so the coordinator never learns provider credentials or protocols.
type AgentModelResolverFunc func(ref string, fallback port.LanguageModel) (port.LanguageModel, error)

// WithAgentModelResolver configures explicit agent/model reference resolution.
func WithAgentModelResolver(resolver AgentModelResolverFunc) Option {
	return func(c *Coordinator) { c.agentModelResolver = resolver }
}

// WithRuntimeResolver configures optional per-profile external ACP runtime routing.
func WithRuntimeResolver(resolver *RuntimeResolver) Option {
	return func(c *Coordinator) { c.runtimeResolver = resolver }
}

// WithExternalExecutor configures the callback used when a profile routes to an external runtime.
func WithExternalExecutor(executor ExternalExecutor) Option {
	return func(c *Coordinator) { c.externalExecutor = executor }
}

// WithAgentCatalog configures the immutable agent definition catalog.
func WithAgentCatalog(catalog *agentcatalog.Catalog) Option {
	return func(c *Coordinator) {
		if catalog != nil {
			c.catalog = catalog
		}
	}
}

// WithSubagentDepth bounds nested subagent generation. Depth 1 is a direct child.
func WithSubagentDepth(limit int) Option {
	return func(c *Coordinator) {
		if limit > 0 {
			c.maxDepth = limit
		}
	}
}

// WithReasoningEffort overrides portable profile reasoning for subagents.
func WithReasoningEffort(effort domain.ReasoningEffort) Option {
	return func(c *Coordinator) {
		if effort.Valid() {
			c.reasoningEffort = effort
		}
	}
}

// WithMaxToolCalls sets the cumulative tool-call limit per subagent.
func WithMaxToolCalls(calls int) Option {
	return func(c *Coordinator) {
		if calls >= 0 {
			c.maxToolCalls = calls
		}
	}
}

// WithMaxRuntime sets the hard safety ceiling for one spawned subagent.
func WithMaxRuntime(d time.Duration) Option {
	return func(c *Coordinator) {
		if d > 0 {
			c.maxRuntime = d
		}
	}
}

// WithDefaultWaitTimeout sets the default non-destructive wait duration.
func WithDefaultWaitTimeout(d time.Duration) Option {
	return func(c *Coordinator) {
		if d > 0 {
			c.waitTimeout = d
		}
	}
}

// WithMaxLiveAgents bounds queued and running subagents.
func WithMaxLiveAgents(n int) Option {
	return func(c *Coordinator) {
		if n > 0 {
			c.maxLiveAgents = n
		}
	}
}

// WithMaxRetainedAgents bounds terminal lifecycle records retained for lookup.
func WithMaxRetainedAgents(n int) Option {
	return func(c *Coordinator) {
		if n > 0 {
			c.maxRetainedAgents = n
		}
	}
}

// WithResultTTL controls how long terminal results remain queryable.
func WithResultTTL(d time.Duration) Option {
	return func(c *Coordinator) {
		if d > 0 {
			c.resultTTL = d
		}
	}
}

// WithDefaultQueueTimeout sets the maximum time a subagent may wait for
// concurrency and workspace capacity before execution starts.
func WithDefaultQueueTimeout(d time.Duration) Option {
	return func(c *Coordinator) {
		if d >= 0 {
			c.defaultQueueTimeout = d
		}
	}
}

// WithCloseTimeout bounds graceful coordinator shutdown after cancellation.
func WithCloseTimeout(d time.Duration) Option {
	return func(c *Coordinator) {
		if d > 0 {
			c.closeTimeout = d
		}
	}
}

// WithToolRuntimePolicy configures tool-call bounds and telemetry inherited by
// child services. Values are snapshotted when a child is admitted.
func WithToolRuntimePolicy(permissionTimeout, executionTimeout time.Duration, observer toolcall.Observer) Option {
	return func(c *Coordinator) {
		if permissionTimeout >= 0 {
			c.toolPermissionTimeout = permissionTimeout
		}
		if executionTimeout >= 0 {
			c.toolExecutionTimeout = executionTimeout
		}
		c.toolObserver = observer
	}
}

// WithLifecycleEventStore configures durable session-scoped lifecycle journaling.
func WithLifecycleEventStore(store LifecycleEventStore) Option {
	return func(c *Coordinator) { c.lifecycleStore = store }
}

// WithEventSink attaches an observer for subagent lifecycle events.
func WithEventSink(sink EventSink) Option {
	return func(c *Coordinator) {
		c.eventSink = sink
	}
}

// WithRunnerFactory configures a custom factory for creating turn runners (useful for testing).
func WithRunnerFactory(factory RunnerFactory) Option {
	return func(c *Coordinator) {
		c.runnerFactory = factory
	}
}

// WithPermissionMode sets the baseline permission mode for subagents.
func WithPermissionMode(mode permission.Mode) Option {
	return func(c *Coordinator) {
		if mode.Valid() {
			c.permissionMode = mode
		}
	}
}

// WithPermissionPrompt attaches an interactive prompt resolver for subagent tool calls.
func WithPermissionPrompt(prompt toolcall.PermissionPrompt) Option {
	return func(c *Coordinator) {
		c.prompt = prompt
	}
}

// WithSkillRegistry supplies the immutable skill catalog used to create isolated child skill sessions.
func WithSkillRegistry(registry *skill.Registry) Option {
	return func(c *Coordinator) {
		c.skillRegistry = registry
	}
}

// WithCallGuard attaches an execution guard (e.g. read-only plan mode) to subagents.
func WithCallGuard(guard toolcall.CallGuard) Option {
	return func(c *Coordinator) {
		c.guard = guard
	}
}

// NewCoordinator creates an agent coordinator for managing subagent goroutines.
func NewCoordinator(
	languageModel port.LanguageModel,
	parentRegistry tool.Registry,
	ws *workspace.Workspace,
	policy *permission.Policy,
	options ...Option,
) *Coordinator {
	rootCtx, rootStop := context.WithCancel(context.Background())
	c := &Coordinator{
		languageModel:         languageModel,
		parentRegistry:        parentRegistry,
		workspace:             ws,
		policy:                policy,
		sem:                   make(chan struct{}, defaultMaxConcurrency),
		wsGate:                make(chan struct{}, defaultMaxConcurrency),
		wsWriter:              make(chan struct{}, 1),
		wsAdmission:           make(chan struct{}, 1),
		agents:                make(map[string]*agentEntry),
		rootCtx:               rootCtx,
		rootStop:              rootStop,
		maxToolCalls:          defaultMaxToolCalls,
		maxLiveAgents:         defaultMaxLiveAgents,
		maxRetainedAgents:     defaultMaxRetainedAgents,
		maxRuntime:            defaultMaxRuntime,
		waitTimeout:           defaultWaitTimeout,
		defaultQueueTimeout:   defaultQueueTimeout,
		resultTTL:             defaultResultTTL,
		closeTimeout:          defaultCloseTimeout,
		toolPermissionTimeout: toolcall.DefaultPermissionTimeout,
		toolExecutionTimeout:  toolcall.DefaultExecutionTimeout,
		subscribers:           make(map[uint64]chan Event),
		activityMailboxes:     make(map[string]*activityMailbox),
		resultEventMailboxes:  make(map[string]*resultEventMailbox),
		resultStore:           newMemoryResultStore(),
		suppressedAgents:      make(map[string]struct{}),
		maxDepth:              runtimepolicy.AgentDepthLimit,
		eventQueue:            make(chan Event, defaultEventQueueSize),
		closeDone:             make(chan struct{}),
	}
	if catalog, err := agentcatalog.DefaultCatalog(); err == nil {
		c.catalog = catalog
	}
	c.enabled.Store(true)
	for _, opt := range options {
		if opt != nil {
			opt(c)
		}
	}
	if c.eventSink != nil {
		go c.runEventSink()
	}
	return c
}
