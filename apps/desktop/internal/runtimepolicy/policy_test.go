package runtimepolicy

import "testing"

func TestTerminalAndSSHBoundsAreSane(t *testing.T) {
	if TerminalMaxInstances <= 0 {
		t.Fatalf("TerminalMaxInstances = %d, want > 0", TerminalMaxInstances)
	}
	if !(TerminalMinCols > 0 && TerminalMinCols <= TerminalDefaultCols && TerminalDefaultCols <= TerminalMaxCols) {
		t.Fatalf("invalid column bounds: min=%d default=%d max=%d", TerminalMinCols, TerminalDefaultCols, TerminalMaxCols)
	}
	if !(TerminalMinRows > 0 && TerminalMinRows <= TerminalDefaultRows && TerminalDefaultRows <= TerminalMaxRows) {
		t.Fatalf("invalid row bounds: min=%d default=%d max=%d", TerminalMinRows, TerminalDefaultRows, TerminalMaxRows)
	}
	if TerminalScrollbackLines <= 0 || TerminalReadBufferBytes <= 0 || TerminalPasteMaxBytes <= 0 || TerminalMaxTitleBytes <= 0 || TerminalKillGrace <= 0 {
		t.Fatal("terminal limits and timeouts must be positive")
	}
	if SSHConnectTimeout <= 0 || SSHDialTimeout <= 0 || SSHKeepAliveInterval <= 0 {
		t.Fatal("SSH timeouts must be positive")
	}
	if SSHMaxProfiles <= 0 || SSHMaxLogEntries <= 0 || SSHMaxLogEntryBytes <= 0 {
		t.Fatal("SSH bounds must be positive")
	}
}
