//go:build desktop || desktop_gio

package shell

import (
	"slices"
	"strings"

	"gioui.org/layout"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Synchronizes controller snapshot state into the render caches and widget sets
// before a frame is laid out.
func (s *Shell) syncConversation(state desktopstate.State) {
	s.activeSessionTitle = ""
	for _, session := range state.Sessions {
		if session.ID == state.ActiveSessionID && (state.ActiveAgentID == "" || session.AgentID == state.ActiveAgentID) {
			s.activeSessionTitle = strings.TrimSpace(session.Title)
			break
		}
	}
	if state.ActiveSessionID == s.activeSessionID && state.ActiveAgentID == s.activeSessionAgentID {
		s.syncPermissionButtons(state)
		return
	}
	if s.activeSessionID != "" {
		s.closeImageViewer()
	}
	clear(s.viewerAttachmentButtons)
	if s.activeSessionID != "" {
		previousRef := desktopstate.SessionRef{AgentID: s.activeSessionAgentID, SessionID: s.activeSessionID}
		previousKey := controller.SessionRefStorageKey(previousRef)
		s.sessionScrollPositions.Put(previousRef, s.conversationUI.Timeline().Position)
		if draft := s.conversationUI.Editor().Text(); strings.TrimSpace(draft) != "" {
			s.rememberComposerDraft(previousKey, draft)
		} else {
			s.forgetComposerDraft(previousKey)
		}
		if len(s.composerImages) > 0 {
			s.rememberComposerImageDraft(previousKey, s.composerImages)
		} else {
			s.forgetComposerImageDraft(previousKey, false)
		}
	}
	s.activeSessionID = state.ActiveSessionID
	s.activeSessionAgentID = state.ActiveAgentID
	activeRef := desktopstate.SessionRef{AgentID: state.ActiveAgentID, SessionID: state.ActiveSessionID}
	activeKey := controller.SessionRefStorageKey(activeRef)
	s.setComposerText(s.takeComposerDraft(activeKey))
	s.composerImages = s.takeComposerImageDraft(activeKey)
	s.closePopovers()
	s.tailFollowBeforeOverlay = false
	if position, ok := s.sessionScrollPositions.Get(activeRef); ok {
		s.conversationUI.Timeline().Position = position
	} else {
		s.conversationUI.Timeline().Position = layout.Position{}
	}
	s.inspectorComponent.ResetVisibility()
	s.focusComposerPending = true
	// Fresh shaper per session: drops the previous session's shaping/glyph
	// caches instead of accumulating them across long multi-session use.
	s.theme.Material.Shaper = uikit.NewShaper()
	s.runtimeComponent.Widgets().RuntimeEditorKey = ""
	clear(s.conversationResponseCache)
	s.conversationResponseBytes = 0
	s.conversationResponseOrder = s.conversationResponseOrder[:0]
	clear(s.conversationExpanded)
	clear(s.conversationPage)
	clear(s.conversationExpandButtons)
	clear(s.toolOutputPages)
	s.expansionOrder.Reset()
	clear(s.conversationThinkingExpanded)
	clear(s.conversationThinkingButtons)
	s.conversationThinkingCache.Reset()
	s.conversationDescriptions.Reset()
	s.numberedTextCache.Reset()
	s.transcriptCache = transcriptRowsCache{}
	clear(s.activityExpanded)
	clear(s.activityPageAll)
	clear(s.activityButtons)
	clear(s.subagentExpanded)
	clear(s.subagentButtons)
	s.toolDiffCache.Reset()
	s.rightBarToolCache.Reset()
	clear(s.permissionButtons)
	clear(s.permissionCopiedAt)
	clear(s.toolExpanded)
	clear(s.toolExpandButtons)
	clear(s.messageCopyButtons)
	clear(s.messageCopiedAt)
	clear(s.codeCopyButtons)
	clear(s.codeCopiedAt)
	clear(s.userRetryButtons)
	s.conversationUI.ResetMentionButtons()
	clear(s.runtimeComponent.Widgets().AgentModelButtons)
	clear(s.runtimeComponent.Widgets().PopoverReasoningButtons)
	clear(s.runtimeComponent.Widgets().PopoverPermissionModeButtons)
	clear(s.questionStates)
	s.activeQuestionRequestID = ""
	s.permissionButtonRevision = 0
	s.permissionButtonRevisionSet = false
	s.mentionStateDirty = true
	// Session-scoped composer state must not leak into the next session:
	// errors and mention popups from the previous session would otherwise
	// render (and insert) here.
	s.composerError = ""
	s.mentionActive = false
	s.mentionDismissed = false
	s.mentionDismissedQuery = ""
}

func (s *Shell) syncPermissionButtons(state desktopstate.State) {
	if s.syncRevision != 0 && s.permissionButtonRevisionSet && s.permissionButtonRevision == s.syncRevision {
		return
	}
	live := s.permissionButtonLive
	if live == nil {
		live = make(map[string]struct{}, len(state.PermissionInbox))
		s.permissionButtonLive = live
	}
	clear(live)
	for _, request := range state.PermissionInbox {
		live[request.RequestID] = struct{}{}
	}
	for requestID := range s.permissionButtons {
		if _, ok := live[requestID]; !ok {
			delete(s.permissionButtons, requestID)
			delete(s.permissionRawToggles, requestID)
			delete(s.permissionRawClickable, requestID)
			delete(s.permissionCopyButtons, requestID)
			delete(s.permissionCopiedAt, requestID)
		}
	}
	if s.syncRevision != 0 {
		s.permissionButtonRevision = s.syncRevision
		s.permissionButtonRevisionSet = true
	}
}

// timelineItemRevMatches compares by revision when both items are versioned
// (the common case: controller-minted Revs), falling back to full equality
// for unversioned items. Revision equality plus ID equality implies content
// equality because every content mutation mints a fresh Rev.
func timelineItemRevMatches(a, b desktopstate.TimelineItem) bool {
	if a.Rev != 0 && b.Rev != 0 {
		return a.Rev == b.Rev && a.ID == b.ID
	}
	return a.Kind == b.Kind &&
		a.ID == b.ID &&
		a.Title == b.Title &&
		a.Text == b.Text &&
		a.Status == b.Status &&
		a.Streaming == b.Streaming &&
		a.Rev == b.Rev &&
		a.Historical == b.Historical &&
		a.StartedAt.Equal(b.StartedAt) &&
		a.FinishedAt.Equal(b.FinishedAt) &&
		slices.Equal(a.Attachments, b.Attachments)
}

func (s *Shell) conversationDescription(key conversationCacheKey, item desktopstate.TimelineItem) string {
	if cached, ok := s.conversationDescriptions.Get(key); ok && timelineItemRevMatches(cached.source, item) {
		return cached.description
	}
	description := conversationItemDescription(item)
	s.conversationDescriptions.Put(key, descriptionCacheEntry{source: retainedDescriptionSource(item), description: description})
	return description
}

// retainedDescriptionSource strips the payload text when the item is
// revision-versioned: cache hits compare by Rev+ID (see
// timelineItemRevMatches), so retaining the full text per entry only pins
// memory (512 entries × potentially megabyte-sized texts).
func retainedDescriptionSource(item desktopstate.TimelineItem) desktopstate.TimelineItem {
	if item.Rev == 0 {
		return item
	}
	return desktopstate.TimelineItem{Kind: item.Kind, ID: item.ID, Rev: item.Rev}
}
