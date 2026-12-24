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
)
