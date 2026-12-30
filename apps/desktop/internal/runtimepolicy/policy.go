package runtimepolicy

import "time"

const (
	// Desktop activity-bar terminal bounds.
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
	TerminalKillGrace       = 400 * time.Millisecond

	// Desktop SSH connection bounds.
	SSHConnectTimeout    = 20 * time.Second
	SSHDialTimeout       = 15 * time.Second
	SSHKeepAliveInterval = 30 * time.Second
	SSHMaxProfiles       = 32
	SSHMaxLogEntries     = 200
	SSHMaxLogEntryBytes  = 2048

	// Desktop OTA update bounds.
	UpdateStartupDelay             = 15 * time.Second
	UpdateCheckInterval            = 6 * time.Hour
	UpdateHTTPTimeout              = 2 * time.Minute
	UpdateProbeTimeout             = 30 * time.Second
	UpdateHelperReadyTimeout       = 15 * time.Second
	UpdateParentExitTimeout        = 30 * time.Second
	UpdateProgressThrottle         = 250 * time.Millisecond
	UpdateStaleStagingAge          = 7 * 24 * time.Hour
	UpdateMaxDownloadBytes   int64 = 128 * 1024 * 1024
	UpdateMaxMetadataBytes   int64 = 1024 * 1024
	UpdateMaxExtractedBytes  int64 = 512 * 1024 * 1024
	UpdateMaxAppEntries            = 10_000
	UpdateMaxDualEntries           = 16
	UpdateMaxReleaseNoteLen        = 4096
)
