package acp

import (
	"fmt"
	"strings"
)

func (s *Session) nextSessionMessageIDLocked(fromSessionID, toSessionID string) string {
	s.sessionMessageSeq++
	return fmt.Sprintf("message-%d-%s-to-%s", s.sessionMessageSeq, fromSessionID, toSessionID)
}

// emitInterSessionMessage records a session-directed message in the recipient
// transcript. The sender and recipient IDs identify both endpoints while the
// receiving session observes the content as session_message + chunk updates.
func (s *Session) emitInterSessionMessage(notifier func(RPCNotification) error, fromSessionID, toSessionID, text string) error {
	if notifier == nil {
		return nil
	}
	text = strings.TrimSpace(text)
	fromSessionID = strings.TrimSpace(fromSessionID)
	toSessionID = strings.TrimSpace(toSessionID)
	if text == "" || fromSessionID == "" || toSessionID == "" {
		return nil
	}
	s.mu.Lock()
	messageID := s.nextSessionMessageIDLocked(fromSessionID, toSessionID)
	s.mu.Unlock()
	emit := func(update map[string]any) error {
		return notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params:  map[string]any{"sessionId": toSessionID, "update": update},
		})
	}
	if err := emit(map[string]any{
		"sessionUpdate":      "session_message",
		"messageId":          messageID,
		"senderSessionId":    fromSessionID,
		"recipientSessionId": toSessionID,
	}); err != nil {
		return err
	}
	return emit(map[string]any{
		"sessionUpdate": "session_message_chunk",
		"messageId":     messageID,
		"content":       map[string]any{"type": string(BlockTypeText), "text": text},
	})
}
