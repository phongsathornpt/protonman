package acp

import (
	"context"
	"fmt"
	"testing"
)

func TestEvictIdleSessionsKeepsActiveAndNewest(t *testing.T) {
	server := &Server{
		sessions:           make(map[string]*Session),
		sessionDirectories: make(map[string][]string),
	}
	total := maxResidentSessions + 3
	for i := range total {
		id := fmt.Sprintf("s%02d", i)
		server.sessions[id] = &Session{id: id}
		server.sessionDirectories[id] = []string{"/tmp"}
		server.touchSessionLocked(id)
	}
	// The oldest session is mid-prompt: eviction must skip it.
	server.sessions["s00"].active = true

	server.evictIdleSessions(context.Background(), fmt.Sprintf("s%02d", total-1))

	if got := len(server.sessions); got != maxResidentSessions {
		t.Fatalf("resident sessions = %d, want %d", got, maxResidentSessions)
	}
	if _, ok := server.sessions["s00"]; !ok {
		t.Fatal("active session was evicted")
	}
	if _, ok := server.sessions[fmt.Sprintf("s%02d", total-1)]; !ok {
		t.Fatal("just-loaded session was evicted")
	}
	for _, gone := range []string{"s01", "s02", "s03"} {
		if _, ok := server.sessions[gone]; ok {
			t.Errorf("idle LRU session %s was not evicted", gone)
		}
		if _, ok := server.sessionDirectories[gone]; ok {
			t.Errorf("directories for evicted session %s retained", gone)
		}
	}
	if len(server.sessionOrder) != len(server.sessions) {
		t.Fatalf("session order = %d entries, sessions = %d", len(server.sessionOrder), len(server.sessions))
	}
}
