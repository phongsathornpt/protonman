//go:build desktop_wails

package controller

import (
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"strings"
	"time"
)

type messageStreamBuffer struct {
	agentID   string
	sessionID string
	itemID    string
	kind      desktopstate.TimelineKind
	// index caches the buffer item's position in the session timeline so a
	// stream flush can update it without rescanning the whole timeline. It is
	// repaired whenever retention pruning shifts the timeline.
	index     int
	text      strings.Builder
	truncated bool
	timer     *time.Timer
}

type compactionSummaryState struct {
	sessionID string
	agentID   string
	text      string
}

type messageStreamKey struct {
	agentID   string
	sessionID string
	kind      string
	// messageID separates back-to-back messages of the same kind (history
	// replay sends whole messages; without it they merge into one item).
	// Empty for live streams, which have no per-message ID from the sender.
	messageID string
}

func timelineItemSize(item desktopstate.TimelineItem) int {
	size := timelineItemOverhead + len(item.ID) + len(item.Title) + len(item.Status) + len(item.Text) + len(item.ToolKind) + len(item.RawInput) + len(item.RawOutput)
	for _, loc := range item.Locations {
		size += len(loc)
	}
	return size
}

func (c *controller) appendMessageChunkLocked(sessionID, kind string, event desktopstate.Event) {
	streamKey := messageStreamKey{agentID: event.AgentID, sessionID: sessionID, kind: kind}
	chunkText := event.Item.Text
	if c.messageStreamBuffers == nil {
		c.messageStreamBuffers = make(map[messageStreamKey]*messageStreamBuffer)
	}
	buffer := c.messageStreamBuffers[streamKey]
	ensureItem := func() {
		found := false
		if session := desktopstateSessionPointer(&c.state, sessionID, event.AgentID); session != nil {
			for _, item := range session.Timeline {
				if item.ID == event.Item.ID && item.Kind == event.Item.Kind {
					found = true
					break
				}
			}
		}
		if !found {
			event.Item.Text = ""
			c.applyTimelineEventLocked(event)
		}
	}
	if buffer == nil {
		buffer = &messageStreamBuffer{agentID: event.AgentID, sessionID: sessionID, itemID: event.Item.ID, kind: event.Item.Kind, index: -1}
		c.messageStreamBuffers[streamKey] = buffer
		ensureItem()
	} else if buffer.itemID != event.Item.ID {
		// A new message on the same kind stream: finalize the previous
		// item's buffered text before buffering this message's chunks, so
		// back-to-back messages never merge into one item.
		c.flushMessageStreamLocked(buffer)
		buffer.itemID = event.Item.ID
		buffer.kind = event.Item.Kind
		buffer.index = -1
		if buffer.text.Cap() > messageStreamRetainCapBytes {
			buffer.text = strings.Builder{}
		} else {
			buffer.text.Reset()
		}
		buffer.truncated = false
		ensureItem()
	}
	buffer.append(chunkText)
	if buffer.timer == nil {
		buffer.timer = time.AfterFunc(messageStreamFlushInterval, func() {
			c.flushMessageStream(streamKey, buffer)
		})
	}
}

func (buffer *messageStreamBuffer) append(text string) {
	if text == "" {
		return
	}
	if buffer.text.Len()+len(text) <= maxMessageStreamBytes {
		buffer.text.WriteString(text)
		return
	}
	if len(text) >= messageStreamTrimTarget {
		retained := suffixBytes(text, messageStreamTrimTarget)
		buffer.text = strings.Builder{}
		buffer.text.Grow(len(retained))
		buffer.text.WriteString(retained)
	} else {
		keepFromCurrent := messageStreamTrimTarget - len(text)
		tail := strings.Clone(suffixBytes(buffer.text.String(), keepFromCurrent))
		buffer.text = strings.Builder{}
		buffer.text.Grow(len(tail) + len(text))
		buffer.text.WriteString(tail)
		buffer.text.WriteString(text)
	}
	buffer.truncated = true
}

func (c *controller) flushMessageStream(streamKey messageStreamKey, expected *messageStreamBuffer) {
	if c.ctx != nil && c.ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	if c.messageStreamBuffers[streamKey] != expected {
		c.mu.Unlock()
		return
	}
	expected.timer = nil
	if c.flushMessageStreamLocked(expected) {
		c.revision++
		c.timelineRevision++
		// Snapshot lazily advances the cache when the UI next paints. Doing
		// no eager copy here batches multiple flushes between frames into one
		// timeline snapshot update (and does no work while hidden).
		c.mu.Unlock()
		c.notify()
		return
	}
	c.mu.Unlock()
}

func (c *controller) flushMessageStreamLocked(buffer *messageStreamBuffer) bool {
	session := desktopstateSessionPointer(&c.state, buffer.sessionID, buffer.agentID)
	if session == nil {
		return false
	}
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	index := timelineItemIndex(session, buffer)
	if index < 0 {
		return false
	}
	item := &session.Timeline[index]
	next := buffer.text.String()
	changed := item.Text != next
	grown := 0
	if changed {
		if c.timelineBytes == nil {
			c.timelineBytes = make(map[string]int)
		}
		if _, ok := c.timelineBytes[sessionKey]; !ok {
			c.timelineBytes[sessionKey] = timelineSize(session.Timeline)
		}
		grown = len(next) - len(item.Text)
		c.timelineBytes[sessionKey] += grown
		item.Text = next
	}
	if buffer.truncated && !session.HistoryTruncated {
		session.HistoryTruncated = true
		changed = true
	}
	if !item.Streaming {
		item.Streaming = true
		changed = true
	}
	if changed {
		item.Rev = c.nextItemRev()
		if grown > 4096 || c.timelineBytes[sessionKey] > maxSessionTimelineBytes || len(session.Timeline) > maxSessionTimelineItems {
			c.pruneSessionTimelineTrustedLocked(session)
		}
	}
	return changed
}

// timelineItemIndex returns the current position of a stream buffer's item in
// the session timeline. It trusts the buffer's cached index and repairs it when
// the timeline shifted (for example after retention pruning), so a per-frame
// stream flush never has to rescan the full timeline.
func timelineItemIndex(session *desktopstate.SessionState, buffer *messageStreamBuffer) int {
	if buffer.index >= 0 && buffer.index < len(session.Timeline) {
		if item := session.Timeline[buffer.index]; item.ID == buffer.itemID && item.Kind == buffer.kind {
			return buffer.index
		}
	}
	for index := range session.Timeline {
		if item := session.Timeline[index]; item.ID == buffer.itemID && item.Kind == buffer.kind {
			buffer.index = index
			return index
		}
	}
	buffer.index = -1
	return -1
}

func (c *controller) flushMessageStreamsLocked(sessionID string, agentIDs ...string) {
	for streamKey, buffer := range c.messageStreamBuffers {
		if streamKey.sessionID != sessionID || len(agentIDs) > 0 && agentIDs[0] != "" && streamKey.agentID != agentIDs[0] {
			continue
		}
		if buffer.timer != nil {
			buffer.timer.Stop()
			buffer.timer = nil
		}
		c.flushMessageStreamLocked(buffer)
	}
}

func coalesceStagedMessageChunks(events []desktopstate.Event) []desktopstate.Event {
	type messageAccumulator struct {
		index int
		text  strings.Builder
	}
	accumulators := make(map[string]*messageAccumulator)
	coalesced := make([]desktopstate.Event, 0, len(events))
	for _, event := range events {
		item := event.Item
		if (event.Kind == desktopstate.EventTimelineAppended || event.Kind == desktopstate.EventTimelineUpserted) &&
			(item.Kind == desktopstate.TimelineUser || item.Kind == desktopstate.TimelineAssistant) && item.ID != "" {
			key := string(item.Kind) + "\x00" + item.ID
			accumulator := accumulators[key]
			if accumulator == nil {
				event.Item.Text = ""
				event.Item.Streaming = false
				accumulator = &messageAccumulator{index: len(coalesced)}
				accumulators[key] = accumulator
				coalesced = append(coalesced, event)
			}
			accumulator.text.WriteString(item.Text)
			continue
		}
		coalesced = append(coalesced, event)
	}
	for _, accumulator := range accumulators {
		coalesced[accumulator.index].Item.Text = accumulator.text.String()
	}
	return coalesced
}

// streamBufferForItemLocked finds the live buffer for a timeline item.
// Buffers are keyed by (agent, session, kind) while messageStreams may carry
// a per-message ID, so key equality is not guaranteed — match on the item the
// buffer is accumulating. Caller must hold c.mu.
func (c *controller) streamBufferForItemLocked(itemID string) (*messageStreamBuffer, messageStreamKey) {
	for key, buffer := range c.messageStreamBuffers {
		if buffer.itemID == itemID {
			return buffer, key
		}
	}
	return nil, messageStreamKey{}
}

func (c *controller) clearMessageStreamsLocked(sessionID string, agentIDs ...string) {
	agentID := ""
	if len(agentIDs) > 0 {
		agentID = agentIDs[0]
	}
	session := desktopstateSessionPointer(&c.state, sessionID, agentID)
	for streamKey := range c.messageStreams {
		if streamKey.sessionID != sessionID || agentID != "" && streamKey.agentID != "" && streamKey.agentID != agentID {
			continue
		}
		itemID := c.messageStreams[streamKey]
		buffer, bufferKey := c.streamBufferForItemLocked(itemID)
		if buffer != nil {
			if buffer.timer != nil {
				buffer.timer.Stop()
				buffer.timer = nil
			}
			c.flushMessageStreamLocked(buffer)
			delete(c.messageStreamBuffers, bufferKey)
		}
		if session != nil {
			index := -1
			if buffer != nil {
				index = timelineItemIndex(session, buffer)
			}
			if index < 0 {
				for candidate := range session.Timeline {
					if session.Timeline[candidate].ID == itemID {
						index = candidate
						break
					}
				}
			}
			if index >= 0 && session.Timeline[index].Streaming {
				session.Timeline[index].Streaming = false
				if !session.Timeline[index].StartedAt.IsZero() && session.Timeline[index].FinishedAt.IsZero() {
					session.Timeline[index].FinishedAt = time.Now().UTC()
				}
				session.Timeline[index].Rev = c.nextItemRev()
			}
		}
		delete(c.messageStreams, streamKey)
	}
}
