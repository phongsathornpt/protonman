package acp

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
)

func collectNotifications(t *testing.T, fn func(func(RPCNotification) error) error) []RPCNotification {
	t.Helper()
	var got []RPCNotification
	if err := fn(func(n RPCNotification) error {
		got = append(got, n)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

func updateKind(t *testing.T, n RPCNotification) map[string]any {
	t.Helper()
	params, ok := n.Params.(map[string]any)
	if !ok {
		t.Fatalf("params = %#v", n.Params)
	}
	update, ok := params["update"].(map[string]any)
	if !ok {
		t.Fatalf("update = %#v", params["update"])
	}
	return update
}

func TestPlanUpdateVariantsRespectClientCapability(t *testing.T) {
	entries := []PlanEntry{
		{Content: "Inspect", Priority: "medium", Status: "in_progress"},
		{Content: "Implement", Priority: "medium", Status: "pending"},
	}
	plain := &Session{id: "s1"}
	notifications := collectNotifications(t, func(notify func(RPCNotification) error) error {
		return plain.emitPlanSnapshot(notify, entries)
	})
	if len(notifications) != 1 {
		t.Fatalf("plain plan notifications = %d", len(notifications))
	}
	assertACPSchema(t, "SessionNotification", notifications[0].Params)
	update := updateKind(t, notifications[0])
	if update["sessionUpdate"] != "plan" {
		t.Fatalf("plain plan update = %#v", update)
	}

	capable := &Session{id: "s2"}
	capable.setClientCapabilities(ClientCapabilities{Plan: &PlanCapabilities{}})
	notifications = collectNotifications(t, func(notify func(RPCNotification) error) error {
		if err := capable.emitPlanSnapshot(notify, entries); err != nil {
			return err
		}
		return capable.emitPlanSnapshot(notify, nil)
	})
	if len(notifications) != 2 {
		t.Fatalf("capable plan notifications = %d, want plan_update + plan_removed", len(notifications))
	}
	assertACPSchema(t, "SessionNotification", notifications[0].Params)
	assertACPSchema(t, "SessionNotification", notifications[1].Params)
	if got := updateKind(t, notifications[0])["sessionUpdate"]; got != "plan_update" {
		t.Fatalf("capable first update = %v", got)
	}
	if got := updateKind(t, notifications[1])["sessionUpdate"]; got != "plan_removed" {
		t.Fatalf("capable second update = %v", got)
	}
}

func TestNoticeRespectsClientCapability(t *testing.T) {
	plain := &Session{id: "s1"}
	notifications := collectNotifications(t, func(notify func(RPCNotification) error) error {
		return plain.emitNotice(notify, "warning", "Retry", "details")
	})
	if len(notifications) != 0 {
		t.Fatalf("notice emitted without capability: %#v", notifications)
	}
	capable := &Session{id: "s2"}
	capable.setClientCapabilities(ClientCapabilities{Session: &ClientSessionCapabilities{
		Notices: &NoticeCapabilities{},
	}})
	notifications = collectNotifications(t, func(notify func(RPCNotification) error) error {
		return capable.emitNotice(notify, "warning", "Retry", "details")
	})
	if len(notifications) != 1 {
		t.Fatalf("notice notifications = %d", len(notifications))
	}
	assertACPSchema(t, "SessionNotification", notifications[0].Params)
	if got := updateKind(t, notifications[0])["sessionUpdate"]; got != "notice" {
		t.Fatalf("update kind = %v", got)
	}
}

func TestCompactionUpdatesRequireCapabilityAndValidate(t *testing.T) {
	event := app.Event{Kind: app.EventCompaction, Round: 2, CompactionStage: "soft"}
	plain := &Session{id: "s1"}
	notifications := collectNotifications(t, func(notify func(RPCNotification) error) error {
		return plain.notifyCompaction(notify, 1, event)
	})
	if len(notifications) != 0 {
		t.Fatalf("compaction emitted without capability: %#v", notifications)
	}
	capable := &Session{id: "s2"}
	capable.setClientCapabilities(ClientCapabilities{Session: &ClientSessionCapabilities{
		Compaction: &CompactionCapabilities{},
	}})
	notifications = collectNotifications(t, func(notify func(RPCNotification) error) error {
		return capable.notifyCompaction(notify, 1, event)
	})
	if len(notifications) != 3 {
		t.Fatalf("compaction notifications = %d, want 3", len(notifications))
	}
	for _, notification := range notifications {
		assertACPSchema(t, "SessionNotification", notification.Params)
	}
}
