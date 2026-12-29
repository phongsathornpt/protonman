//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/workspace"
)

func registerSessionRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/session/pin", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		if sessID != "" {
			ctrl.TogglePinSession(sessID, agentID)
		}
		ui.mu.Lock()
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/menu", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		scope := strings.TrimSpace(r.FormValue("scope"))
		if scope != "pinned" {
			scope = ""
		}
		ui.mu.Lock()
		if ui.sessionMenuID == sessID && ui.sessionMenuScope == scope {
			ui.closePopoversLocked()
		} else {
			ui.closePopoversLocked()
			ui.sessionMenuID = sessID
			ui.sessionMenuScope = scope
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/rename-start", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		scope := strings.TrimSpace(r.FormValue("scope"))
		if scope != "pinned" {
			scope = ""
		}
		ui.mu.Lock()
		ui.closePopoversLocked()
		ui.renamingSessionID = sessID
		ui.renamingSessionScope = scope
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/rename-cancel", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.renamingSessionID = ""
		ui.renamingSessionScope = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/rename", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		title := strings.TrimSpace(r.FormValue("title"))
		if sessID != "" && title == "" {
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		if sessID != "" && title != "" {
			ctrl.RenameSession(sessID, title, agentID)
		}
		ui.mu.Lock()
		ui.renamingSessionID = ""
		ui.renamingSessionScope = ""
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/delete", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		confirmed := r.FormValue("confirm") == "true"
		if sessID == "" {
			ui.mu.Lock()
			ui.closePopoversLocked()
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		if !confirmed {
			ui.mu.Lock()
			ui.sessionMenuID = sessID
			ui.confirmDeleteID = sessID
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		snap := ctrl.Snapshot()
		deletingActive := snap.State.ActiveSessionID == sessID
		ctrl.DeleteSessionAsync(sessID, agentID)
		ui.mu.Lock()
		ui.closePopoversLocked()
		ui.clearDraftLocked(agentID, sessID)
		if ui.renamingSessionID == sessID {
			ui.renamingSessionID = ""
		}
		if deletingActive {
			ui.view = "home"
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), deletingActive))
	})

	mux.HandleFunc("POST /actions/session/select", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		hostID := strings.TrimSpace(r.FormValue("hostId"))
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		projID := strings.TrimSpace(r.FormValue("projectId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		if agentID == "" {
			agentID = hostID
		}
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		snap := ctrl.Snapshot()
		var persistIDs []string
		shouldPersist := false
		ui.mu.Lock()
		if strings.HasPrefix(agentID, "ssh:") {
			ui.hostID = agentID
		} else if hostID != "" && strings.HasPrefix(hostID, "ssh:") {
			ui.hostID = hostID
		} else {
			ui.hostID = controller.ProtonmanAgentID
		}
		if projID != "" {
			ui.ensureExpandedInitLocked(snap)
			if !ui.expandedProjIDs[projID] {
				ui.expandedProjIDs[projID] = true
				shouldPersist = true
			}
			ui.expandedProjID = projID
			ui.projectCollapsed = false
			if shouldPersist {
				persistIDs = ui.expandedIDsListLocked()
			}
		}
		ui.view = "session"
		ui.closePopoversLocked()
		ui.searchOpen = false
		ui.query = ""
		ui.setDraftErrorLocked(draftKeyFor(agentID, sessID), "")
		ui.timelineLimit = defaultTimelinePageSize
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		if shouldPersist {
			ctrl.SetExpandedProjects(persistIDs)
		}
		ctrl.SelectSessionForAgent(agentID, sessID)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/session/new", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		reqProjectID := strings.TrimSpace(r.FormValue("projectId"))
		reqAgentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		snap := ctrl.Snapshot()
		isRemoteProject := false
		if reqProjectID != "" {
			for _, p := range snap.State.Projects {
				if p.ID != reqProjectID {
					continue
				}
				if strings.HasPrefix(strings.TrimSpace(p.DefaultAgentID), "ssh:") {
					isRemoteProject = true
				}
				for _, aid := range p.AgentIDs {
					if strings.HasPrefix(strings.TrimSpace(aid), "ssh:") {
						isRemoteProject = true
					}
				}
				break
			}
		}
		targetAgentID := reqAgentID
		if targetAgentID == "" && !isRemoteProject {
			ui.mu.Lock()
			filterAgent := strings.ToLower(strings.TrimSpace(ui.agentFilter))
			ui.mu.Unlock()
			if filterAgent != "" {
				targetAgentID = filterAgent
			} else {
				targetAgentID = strings.ToLower(strings.TrimSpace(snap.SelectedAgentID))
			}
		}
		if !isRemoteProject && targetAgentID != "" && targetAgentID != controller.ProtonmanAgentID {
			for _, a := range snap.CLIAgents {
				if a.ID == targetAgentID && a.State != "connected" && a.State != "auth_required" {
					ui.mu.Lock()
					ui.closePopoversLocked()
					ui.setDraftErrorLocked(ui.activeDraftKeyLocked(snap), a.DisplayName+" is not connected yet ("+model.AgentStateLabel(a.State)+").")
					ui.mu.Unlock()
					renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
					return
				}
			}
		}
		var persistIDs []string
		shouldPersist := false
		ui.mu.Lock()
		ui.view = "session"
		if reqProjectID != "" {
			ui.ensureExpandedInitLocked(snap)
			if !ui.expandedProjIDs[reqProjectID] {
				ui.expandedProjIDs[reqProjectID] = true
				shouldPersist = true
			}
			ui.expandedProjID = reqProjectID
			ui.projectCollapsed = false
			if shouldPersist {
				persistIDs = ui.expandedIDsListLocked()
			}
		}
		ui.closePopoversLocked()
		ui.setDraftErrorLocked(newDraftKey, "")
		ui.timelineLimit = defaultTimelinePageSize
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		if shouldPersist {
			ctrl.SetExpandedProjects(persistIDs)
		}
		if strings.EqualFold(strings.TrimSpace(r.FormValue("worktree")), "true") {
			ctrl.NewSessionInWorktree(reqProjectID, targetAgentID)
		} else {
			ctrl.NewSessionInProject(reqProjectID, targetAgentID)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("GET /partials/composer/suggest", func(w http.ResponseWriter, r *http.Request) {
		trigger := strings.TrimSpace(r.URL.Query().Get("trigger"))
		query := r.URL.Query().Get("q")
		snap := ctrl.Snapshot()
		workDir, _, isLocal, commands, skills := activeSessionContext(snap)
		var items []model.ComposerSuggestItem
		heading := ""
		emptyMsg := ""
		switch trigger {
		case "slash":
			trimmedQ := strings.TrimLeft(query, " \t")
			lowerQ := strings.ToLower(trimmedQ)
			if strings.HasPrefix(lowerQ, "skill ") || strings.HasPrefix(lowerQ, "skills ") {
				_, rest, _ := strings.Cut(trimmedQ, " ")
				heading = "Skills"
				emptyMsg = "No matching skills"
				items = buildSkillSuggestions(skills, rest)
			} else {
				heading = "Commands"
				emptyMsg = "No matching commands"
				items = buildSlashSuggestions(commands, query)
			}
		case "mention":
			heading = "Mention agent or file"
			emptyMsg = "No matching agents or files"
			items = buildMentionSuggestions(workDir, isLocal, query)
		default:
			w.WriteHeader(http.StatusOK)
			return
		}
		renderComponent(w, r, http.StatusOK, workspace.ComposerSuggestMenu(trigger, heading, emptyMsg, items))
	})

	mux.HandleFunc("POST /actions/prompt/send", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		text := strings.TrimSpace(r.FormValue("prompt"))
		snap := ctrl.Snapshot()
		key := ui.activeDraftKey(snap)
		ui.mu.Lock()
		atts := append([]desktopstate.AttachmentState(nil), ui.draftAttachmentsBySession[key]...)
		ui.mu.Unlock()
		if text != "" || len(atts) > 0 {
			paths := make([]string, 0, len(atts))
			for _, a := range atts {
				if p := strings.TrimSpace(a.Path); p != "" {
					paths = append(paths, p)
				}
			}
			expanded := controller.ExpandedPrompt{
				DisplayText: text,
				TurnPrompt:  text,
				ImagePaths:  paths,
				Attachments: atts,
			}
			if strings.Contains(text, "@") {
				workDir, _, isLocal, _, _ := activeSessionContext(snap)
				if isLocal {
					exp, err := controller.ExpandPrompt(text, workDir, paths)
					if err != nil {
						ui.setDraftError(key, err.Error())
						w.Header().Set("X-Proton-Keep-Draft", "1")
						ui.resetSyncDigests()
						renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
						return
					}
					expanded = exp
					if len(atts) > 0 {
						expanded.Attachments = atts
					}
				}
			}
			_ = ui.takeDraftAttachments(key)
			ui.setDraftError(key, "")
			ctrl.SendExpandedPrompt(expanded)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/prompt/cancel", func(w http.ResponseWriter, r *http.Request) {
		ctrl.CancelPrompt()
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/skills/toggle", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		skillName := strings.TrimSpace(r.FormValue("name"))
		sessID := strings.TrimSpace(ctrl.Snapshot().State.ActiveSessionID)
		if sessID != "" && skillName != "" {
			ctrl.ToggleSkill(sessID, skillName)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/permission", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		reqID := strings.TrimSpace(r.FormValue("requestId"))
		optID := strings.TrimSpace(r.FormValue("optionId"))
		if reqID != "" && optID != "" {
			ctrl.ResolvePermission(reqID, optID)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/question", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		reqID := strings.TrimSpace(r.FormValue("requestId"))
		status := strings.ToLower(strings.TrimSpace(r.FormValue("status")))
		nav := strings.ToLower(strings.TrimSpace(r.FormValue("nav")))
		if reqID != "" {
			if status == "declined" {
				ui.mu.Lock()
				delete(ui.questionDrafts, reqID)
				ui.mu.Unlock()
				ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{Status: "declined"})
			} else if nav == "prev" {
				ui.mu.Lock()
				if ui.questionDrafts != nil {
					draft := ui.questionDrafts[reqID]
					if draft.step > 0 {
						draft.step--
						ui.questionDrafts[reqID] = draft
					}
				}
				ui.mu.Unlock()
			} else if answer := strings.TrimSpace(r.FormValue("answer")); answer != "" {
				snap := ctrl.Snapshot()
				var matched *desktopstate.QuestionRequest
				for i := range snap.State.QuestionInbox {
					if snap.State.QuestionInbox[i].RequestID == reqID {
						matched = &snap.State.QuestionInbox[i]
						break
					}
				}
				if matched == nil || len(matched.Questions) <= 1 {
					ui.mu.Lock()
					delete(ui.questionDrafts, reqID)
					ui.mu.Unlock()
					ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{Status: "answered", Answer: answer})
				} else {
					total := len(matched.Questions)
					ui.mu.Lock()
					if ui.questionDrafts == nil {
						ui.questionDrafts = make(map[string]questionDraftState)
					}
					draft := ui.questionDrafts[reqID]
					if len(draft.answers) < total {
						grown := make([]string, total)
						copy(grown, draft.answers)
						draft.answers = grown
					}
					step := min(max(0, draft.step), total-1)
					draft.answers[step] = answer
					if step+1 < total {
						draft.step = step + 1
						ui.questionDrafts[reqID] = draft
						ui.mu.Unlock()
					} else {
						answers := make([]desktopstate.QuestionAnswerItem, total)
						for i := range total {
							answers[i] = desktopstate.QuestionAnswerItem{
								Question: matched.Questions[i].Question,
								Answer:   draft.answers[i],
							}
						}
						delete(ui.questionDrafts, reqID)
						ui.mu.Unlock()
						ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{
							Status:  "answered",
							Answer:  answers[0].Answer,
							Answers: answers,
						})
					}
				}
			}
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/composer/menu", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		switch name {
		case "agent", "model", "reasoning", "permission":
		default:
			name = ""
		}
		ui.mu.Lock()
		if name == "" || ui.composerMenu == name {
			ui.closePopoversLocked()
		} else {
			ui.closePopoversLocked()
			ui.composerMenu = name
		}
		ui.mu.Unlock()
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.ComposerMenuResponse(ui.buildViewModelNoTimeline(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/model", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		provider := strings.TrimSpace(r.FormValue("provider"))
		modelName := strings.TrimSpace(r.FormValue("model"))
		if provider == "" && modelName != "" {
			if parsedProvider, parsedModel, found := strings.Cut(modelName, "|"); found {
				provider = strings.TrimSpace(parsedProvider)
				modelName = strings.TrimSpace(parsedModel)
			}
		}
		ui.mu.Lock()
		ui.composerMenu = ""
		ui.mu.Unlock()
		if modelName != "" {
			ctrl.SetRuntimeModel(provider, modelName)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.RuntimeActionResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/reasoning", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		ui.mu.Lock()
		ui.composerMenu = ""
		ui.mu.Unlock()
		if val := strings.TrimSpace(r.FormValue("reasoning")); val != "" {
			ctrl.SetRuntimeReasoning(val)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.RuntimeActionResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/permission-mode", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		ui.mu.Lock()
		ui.composerMenu = ""
		ui.mu.Unlock()
		if mode := strings.TrimSpace(r.FormValue("mode")); mode != "" {
			ctrl.SetRuntimePermissionMode(mode)
		}
		ui.resetSyncDigests()
		renderComponent(w, r, http.StatusOK, views.RuntimeActionResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/timeline/more", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.timelineLimit = min(maxTimelinePageSize, ui.timelineLimit+defaultTimelinePageSize)
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})
}
