package runtimepolicy

import "time"

const (
	AgentMaxRuntime                       = 30 * time.Minute
	AgentWaitTimeout                      = 30 * time.Second
	AgentQueueTimeout                     = 2 * time.Minute
	AgentMaxLive                          = 16
	AgentMaxRetained                      = 64
	AgentDepthLimit                       = 2
	AgentRetainedResultBytes              = 128 * 1024
	AgentActivityMessageBytes             = 4 * 1024
	AgentActivityErrorBytes               = 1024
	AgentResultTTL                        = 24 * time.Hour
	TurnMaxToolCalls                      = 0
	TurnMaxStagnantToolCalls              = 24
	TurnMaxConsecutiveStalledRounds       = 3
	TurnEmergencyMaxToolCalls             = 512
	TurnToolResultBytesPerRound           = 4 * 1024 * 1024
	TurnToolResultBytesPerTurn            = 12 * 1024 * 1024
	ConversationMaxMessages               = 256
	ConversationMaxBytes                  = 16 * 1024 * 1024
	TUITranscriptMaxLines                 = 1000
	TUIStreamRefreshInterval              = 20 * time.Millisecond
	TUIMaxTurnDeltaBatch                  = 128
	ConversationRecentMessages            = 64
	ConversationHistoricalToolBytes       = 64 * 1024
	TurnTimeout                           = time.Duration(0)
	RoundTimeout                          = 5 * time.Minute
	ToolPermissionTimeout                 = 2 * time.Minute
	ToolExecutionTimeout                  = 2 * time.Minute
	ModelRequestTimeout                   = 5 * time.Minute
	ModelDiscoveryTimeout                 = 10 * time.Second
	WebFetchTimeout                       = 10 * time.Second
	UpdateHTTPTimeout                     = 2 * time.Minute
	UpdateProbeTimeout                    = 30 * time.Second
	UpdateOverallTimeout                  = 10 * time.Minute
	UpdateMaxDownloadBytes          int64 = 128 * 1024 * 1024
	UpdateMaxChecksumsBytes         int64 = 1024 * 1024
	ModelCatalogTTL                       = 2 * time.Minute
	ReadFileMaxLineScanBytes              = 64 * 1024 * 1024
	CheckpointMaxRetained                 = 128
	CheckpointMaxBytes              int64 = 512 * 1024 * 1024
	CheckpointMaxAge                      = 7 * 24 * time.Hour
	// Desktop activity-bar terminal bounds. Interactive terminals live only
	// for the app process and never retain unbounded output or scrollback.
	TerminalMaxInstances    = 8
	TerminalDefaultCols     = 80
	TerminalDefaultRows     = 24
	TerminalMinCols         = 20
	TerminalMinRows         = 4
	TerminalMaxCols         = 400
	TerminalMaxRows         = 160
	TerminalScrollbackLines = 200
	TerminalReadBufferBytes = 32 * 1024
	TerminalPasteMaxBytes   = 64 * 1024
	TerminalMaxTitleBytes   = 64
	// Desktop SSH connection bounds. Profiles persist without credential
	// material; live status/log retention stays bounded per connection.
	SSHConnectTimeout    = 20 * time.Second
	SSHDialTimeout       = 15 * time.Second
	SSHKeepAliveInterval = 30 * time.Second
	SSHMaxProfiles       = 32
	SSHMaxLogEntries     = 200
	SSHMaxLogEntryBytes  = 2048
)

const (
	SessionPersistenceTimeout = 5 * time.Second
	AgentCloseTimeout         = 5 * time.Second
	AgentEventEmitTimeout     = 100 * time.Millisecond
	AgentLifecycleEmitTimeout = 5 * time.Second
	SandboxCommandWaitDelay   = 2 * time.Second
	TerminalEmitTimeout       = 5 * time.Second
	TerminalKillGrace         = 400 * time.Millisecond
	ProtectionObserverTimeout = time.Second
	ModelRetryMaxRetries      = 4
	ModelRetryBackoffStep     = 5 * time.Second
	ModelRetrySecondDelay     = 15 * time.Second
	ModelRetryThirdDelay      = 30 * time.Second
	ModelRetryLastDelay       = 60 * time.Second
	ModelRetryPostFirstGap    = 0 // legacy exponential-policy field
	ModelRetryMaxBackoff      = 60 * time.Second
	ModelRetryMaxRetryAfter   = 30 * time.Second
	// ModelStreamReplayMaxRetries bounds replay-safe recovery for non-free
	// models. It covers only pre-commit prefixes (no visible text yet);
	// committed text is never replayed. Free-model recovery keeps the full
	// ModelRetryMaxRetries budget with stream timeouts.
	ModelStreamReplayMaxRetries   = 2
	OpenCodeFreeFirstEventTimeout = 30 * time.Second
	OpenCodeFreeIdleEventTimeout  = 60 * time.Second
	OpenCodeFreeStreamMaxDuration = 5 * time.Minute
)

// MemoryPolicy is the single source of truth for durable-memory retrieval,
// promotion, and bounded startup extraction work.
type MemoryPolicy struct {
	MaxEntriesPerTurn          int
	MaxContextBytes            int
	MaxIndexEntries            int
	MaxExtractionSessions      int
	MaxExtractionInputBytes    int
	ExtractionIdleAge          time.Duration
	ExtractionTimeout          time.Duration
	ContextThresholdRatio      float64
	GlobalPromotionMinSessions int
	StaleRepoFactAge           time.Duration
	StaleFailureAge            time.Duration
}

func DurableMemory() MemoryPolicy {
	return MemoryPolicy{
		MaxEntriesPerTurn:          6,
		MaxContextBytes:            6 * 1024,
		MaxIndexEntries:            4096,
		MaxExtractionSessions:      4,
		MaxExtractionInputBytes:    64 * 1024,
		ExtractionIdleAge:          2 * time.Minute,
		ExtractionTimeout:          2 * time.Minute,
		ContextThresholdRatio:      0.75,
		GlobalPromotionMinSessions: 2,
		StaleRepoFactAge:           30 * 24 * time.Hour,
		StaleFailureAge:            60 * 24 * time.Hour,
	}
}

// ModelRetrySchedule returns a fresh copy of the authoritative local retry
// schedule so callers cannot mutate runtime defaults through a returned slice.
func ModelRetrySchedule() []time.Duration {
	return []time.Duration{
		ModelRetryBackoffStep,
		ModelRetrySecondDelay,
		ModelRetryThirdDelay,
		ModelRetryLastDelay,
	}
}

// LowConcurrencyPolicy is the single source of truth for provider-neutral
// low-concurrency admission and pacing. Keep product tuning here rather than in adapters/tests.
type LowConcurrencyPolicy struct {
	InitialInterval time.Duration
	MinInterval     time.Duration
	MaxInterval     time.Duration
	QueueCapacity   int
	MinConcurrency  int
	MaxConcurrency  int
	HealthySamples  int
	PromoteQueue    int
	RecoveryPercent int
	BackoffPercent  int
}

func LowConcurrencyMode() LowConcurrencyPolicy {
	return LowConcurrencyPolicy{
		InitialInterval: time.Second,
		MinInterval:     600 * time.Millisecond,
		MaxInterval:     5 * time.Second,
		QueueCapacity:   48,
		MinConcurrency:  1,
		MaxConcurrency:  2,
		HealthySamples:  15,
		PromoteQueue:    4,
		RecoveryPercent: 95,
		BackoffPercent:  175,
	}
}
