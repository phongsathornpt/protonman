//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"encoding/json"
	"hash/fnv"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/rightbar"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/settings"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/sidebar"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/workspace"
)

func registerShellRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		ui.mu.Lock()
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.Page(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("GET /partials/sync", func(w http.ResponseWriter, r *http.Request) {
		snap := ctrl.Snapshot()
		ui.mu.Lock()
		if ui.syncedOnce && snap.Revision == ui.lastSyncedRevision {
			ui.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		gen := ui.syncGen
		prev := ui.syncDigests
		uvs := ui.viewSnapshotLocked(snap)
		ui.mu.Unlock()
		vm := buildViewModelFromSnapshot(snap, uvs, time.Now(), uvs.view == "session")
		syncNativeTermState(ui, vm)
		renderDeltaSync(w, r, ui, snap.Revision, gen, prev, vm)
	})

	mux.HandleFunc("GET /views/home", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.view = "home"
		ui.closePopoversLocked()
		ui.searchOpen = false
		ui.query = ""
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("GET /partials/sidebar", func(w http.ResponseWriter, r *http.Request) {
		renderComponent(w, r, http.StatusOK, views.Sidebar(ui.buildViewModelNoTimeline(ctrl)))
	})

	mux.HandleFunc("GET /partials/search", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.query = r.URL.Query().Get("q")
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.SidebarTree(ui.buildViewModelNoTimeline(ctrl)))
	})

	mux.HandleFunc("POST /actions/sidebar/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.sidebarCollapsed = !ui.sidebarCollapsed
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/projects/collapse", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.projectsCollapsed = !ui.projectsCollapsed
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/pinned/collapse", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.pinnedCollapsed = !ui.pinnedCollapsed
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/filter/clear", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.filterMode = "all"
		ui.agentFilter = ""
		ui.filterOpen = false
		ui.mu.Unlock()
		ctrl.SetFilterMode("all")
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/filter/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.filterOpen = !ui.filterOpen
		if ui.filterOpen {
			ui.switcherOpen = false
			ui.termMenuOpen = false
			ui.composerMenu = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/filter", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		mode := normalizeFilterMode(r.FormValue("mode"))
		ui.mu.Lock()
		ui.filterMode = mode
		ui.filterOpen = false
		ui.mu.Unlock()
		ctrl.SetFilterMode(mode)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/popover/close", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/search/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.searchOpen = !ui.searchOpen
		if ui.searchOpen {
			ui.sidebarCollapsed = false
			ui.closePopoversLocked()
		} else {
			ui.query = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host-switcher/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.switcherOpen = !ui.switcherOpen
		if ui.switcherOpen {
			ui.searchOpen = false
			ui.filterOpen = false
			ui.termMenuOpen = false
			ui.composerMenu = ""
			ui.query = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host-switcher/close", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.switcherOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host/select", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		hostID := strings.TrimSpace(r.FormValue("hostId"))
		ui.mu.Lock()
		ui.hostID = hostID
		ui.expandedProjID = ""
		ui.projectCollapsed = false
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/sessions/show-all", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		projID := strings.TrimSpace(r.FormValue("projectId"))
		ui.mu.Lock()
		if projID != "" {
			if ui.showAllProjIDs == nil {
				ui.showAllProjIDs = make(map[string]bool)
			}
			if ui.showAllProjIDs[projID] {
				delete(ui.showAllProjIDs, projID)
			} else {
				ui.showAllProjIDs[projID] = true
			}
		} else {
			ui.showAllSessions = !ui.showAllSessions
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/theme", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		next := normalizeTheme(r.FormValue("theme"))
		ui.mu.Lock()
		ui.theme = next
		ui.mu.Unlock()
		ctrl.SetTheme(next)
		trig, _ := json.Marshal(map[string]string{"proton:theme": next})
		w.Header().Set("HX-Trigger", string(trig))
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}

func hashBytes(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

func appendSyncPartial(
	r *http.Request,
	outBuf *bytes.Buffer,
	partBuf *bytes.Buffer,
	target string,
	swap string,
	prevHash uint64,
	hasPrev bool,
	renderFn func(*bytes.Buffer) error,
) (uint64, error) {
	partBuf.Reset()
	if err := renderFn(partBuf); err != nil {
		return 0, err
	}
	digest := hashBytes(partBuf.Bytes())
	if hasPrev && digest == prevHash {
		return digest, nil
	}
	outBuf.WriteString(`<hx-partial hx-target="`)
	outBuf.WriteString(html.EscapeString(target))
	outBuf.WriteString(`" hx-swap="`)
	outBuf.WriteString(html.EscapeString(swap))
	outBuf.WriteString(`">`)
	_, _ = outBuf.Write(partBuf.Bytes())
	outBuf.WriteString(`</hx-partial>`)
	return digest, nil
}

func renderDeltaSync(w http.ResponseWriter, r *http.Request, ui *uiState, rev uint64, gen uint64, prev syncDigestSet, vm model.ViewModel) {
	sessID := ""
	if vm.ActiveSession != nil {
		sessID = vm.ActiveSession.ID
	}
	termID := ""
	termRunning := false
	var activeTerm *model.TerminalView
	if vm.RightBarOpen && vm.RightBarTab == "terminal" {
		activeTerm = model.ActiveTerminal(vm)
		if activeTerm != nil {
			termID = activeTerm.ID
			termRunning = activeTerm.Running
		}
	}
	if prev.view != vm.View ||
		prev.sessionID != sessID ||
		prev.rightBarOpen != vm.RightBarOpen ||
		prev.rightBarTab != vm.RightBarTab ||
		prev.termID != termID {
		prev = syncDigestSet{}
	}
	if prev.hasSidebar && prev.sidebarCollapsed != vm.SidebarCollapsed {
		prev.hasSidebar = false
	}
	modalKey := ""
	if vm.Modal == "settings" || vm.Modal == "project" {
		modalKey = vm.Modal + ":" + vm.SettingsTab + ":" + vm.SettingsDetailKind + ":" + vm.SettingsDetailID + ":" + vm.AgentsSubTab + ":" + vm.AuthAgentID
	}
	if prev.modalKey != modalKey {
		prev.hasSettingsNav = false
		prev.hasAuthHost = false
		prev.hasAgentsLive = false
		prev.hasProfilesCatalog = false
		prev.hasUpdatesHost = false
	}
	termRunningFlipped := prev.hasTermScreen && prev.termRunning != termRunning
	next := prev
	next.view = vm.View
	next.sessionID = sessID
	next.rightBarOpen = vm.RightBarOpen
	next.rightBarTab = vm.RightBarTab
	next.sidebarCollapsed = vm.SidebarCollapsed
	next.termID = termID
	next.termRunning = termRunning
	next.modalKey = modalKey

	outBuf := acquireBuffer()
	defer releaseBuffer(outBuf)
	partBuf := acquireBuffer()
	defer releaseBuffer(partBuf)

	renderComp := func(c templ.Component) func(*bytes.Buffer) error {
		return func(buf *bytes.Buffer) error {
			return c.Render(r.Context(), buf)
		}
	}

	var err error
	if !(vm.SidebarCollapsed && prev.hasSidebar && prev.sidebarCollapsed) {
		next.sidebar, err = appendSyncPartial(r, outBuf, partBuf, "#sidebar", "outerMorph", prev.sidebar, prev.hasSidebar, func(buf *bytes.Buffer) error {
			if vm.SidebarCollapsed {
				buf.WriteString(`<aside class="sidebar collapsed" id="sidebar">`)
			} else {
				buf.WriteString(`<aside class="sidebar" id="sidebar">`)
			}
			if err := sidebar.Sidebar(vm).Render(r.Context(), buf); err != nil {
				return err
			}
			buf.WriteString(`</aside>`)
			return nil
		})
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasSidebar = true
	}

	next.topbar, err = appendSyncPartial(r, outBuf, partBuf, "#topbar", "innerMorph", prev.topbar, prev.hasTopbar, renderComp(workspace.Topbar(vm)))
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	next.hasTopbar = true

	next.updatesBanner, err = appendSyncPartial(r, outBuf, partBuf, "#update-banner", "innerMorph", prev.updatesBanner, prev.hasUpdatesBanner, renderComp(workspace.UpdateBanner(vm)))
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	next.hasUpdatesBanner = true

	if vm.View == "session" {
		next.goalStrip, err = appendSyncPartial(r, outBuf, partBuf, "#goal-strip", "outerMorph", prev.goalStrip, prev.hasGoalStrip, renderComp(workspace.GoalStrip(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasGoalStrip = true

		next.timeline, err = appendSyncPartial(r, outBuf, partBuf, "#timeline", "innerMorph", prev.timeline, prev.hasTimeline, renderComp(workspace.TimelineContent(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasTimeline = true

		next.liveAgentsDock, err = appendSyncPartial(r, outBuf, partBuf, "#live-agents-dock", "outerMorph", prev.liveAgentsDock, prev.hasLiveAgentsDock, renderComp(workspace.LiveSubagentsDock(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasLiveAgentsDock = true

		next.inboxDock, err = appendSyncPartial(r, outBuf, partBuf, "#inbox-dock", "innerMorph", prev.inboxDock, prev.hasInboxDock, renderComp(workspace.InboxCards(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasInboxDock = true

		next.attachments, err = appendSyncPartial(r, outBuf, partBuf, "#composer-attachments", "outerMorph", prev.attachments, prev.hasAttachments, renderComp(workspace.DraftAttachmentsRow(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasAttachments = true

		next.composerError, err = appendSyncPartial(r, outBuf, partBuf, "#composer-error", "outerMorph", prev.composerError, prev.hasComposerError, renderComp(workspace.ComposerError(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasComposerError = true

		next.composerControls, err = appendSyncPartial(r, outBuf, partBuf, "#composer-controls", "outerMorph", prev.composerControls, prev.hasComposerControls, renderComp(workspace.ComposerControls(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasComposerControls = true

		next.composerSubmit, err = appendSyncPartial(r, outBuf, partBuf, "#composer-submit", "outerMorph", prev.composerSubmit, prev.hasComposerSubmit, renderComp(workspace.ComposerSubmit(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasComposerSubmit = true

		next.composerBusyHint, err = appendSyncPartial(r, outBuf, partBuf, "#composer-busy-hint", "outerMorph", prev.composerBusyHint, prev.hasComposerBusy, renderComp(workspace.ComposerBusyHint(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasComposerBusy = true
	} else if vm.View == "home" {
		next.home, err = appendSyncPartial(r, outBuf, partBuf, "#home-body", "innerMorph", prev.home, prev.hasHome, renderComp(workspace.HomeBody(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasHome = true
	}

	if vm.RightBarOpen {
		if vm.RightBarTab == "terminal" && !termRunningFlipped {
			next.termHead, err = appendSyncPartial(r, outBuf, partBuf, "#rb-term-head", "outerMorph", prev.termHead, prev.hasTermHead, renderComp(rightbar.RightBarTerminalHeader(vm)))
			if err != nil {
				http.Error(w, "render error", http.StatusInternalServerError)
				return
			}
			next.hasTermHead = true

			next.termErr, err = appendSyncPartial(r, outBuf, partBuf, "#term-err-bar", "outerMorph", prev.termErr, prev.hasTermErr, renderComp(rightbar.RightBarTerminalError(vm)))
			if err != nil {
				http.Error(w, "render error", http.StatusInternalServerError)
				return
			}
			next.hasTermErr = true

			if activeTerm != nil && !vm.NativeTerminal {
				next.termScreen, err = appendSyncPartial(r, outBuf, partBuf, "#term-screen-"+activeTerm.ID, "innerHTML", prev.termScreen, prev.hasTermScreen, renderComp(templ.Raw(activeTerm.SafeHTML)))
				if err != nil {
					http.Error(w, "render error", http.StatusInternalServerError)
					return
				}
				next.hasTermScreen = true
			}
		} else {
			next.rightBar, err = appendSyncPartial(r, outBuf, partBuf, "#rightbar", "outerMorph", prev.rightBar, prev.hasRightBar, renderComp(rightbar.RightBar(vm)))
			if err != nil {
				http.Error(w, "render error", http.StatusInternalServerError)
				return
			}
			next.hasRightBar = true
			next.hasTermHead = false
			next.hasTermErr = false
			next.hasTermScreen = false
		}
	}

	if vm.Modal == "settings" || vm.Modal == "project" {
		next.settingsNav, err = appendSyncPartial(r, outBuf, partBuf, "#settings-modal-nav", "outerMorph", prev.settingsNav, prev.hasSettingsNav, renderComp(settings.SettingsModalNav(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasSettingsNav = true
	}
	if vm.Modal == "settings" && vm.SettingsTab == "auth" {
		next.authHost, err = appendSyncPartial(r, outBuf, partBuf, "#settings-auth-host", "innerMorph", prev.authHost, prev.hasAuthHost, renderComp(settings.AuthTab(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasAuthHost = true
	} else if vm.Modal == "settings" && vm.SettingsTab == "agents" && vm.SettingsDetailKind == "" && model.NonEmpty(vm.AgentsSubTab, "runtimes") == "runtimes" {
		next.agentsLive, err = appendSyncPartial(r, outBuf, partBuf, "#agents-panel-runtimes", "outerMorph", prev.agentsLive, prev.hasAgentsLive, renderComp(settings.AgentRuntimesPanel(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasAgentsLive = true
	} else if vm.Modal == "settings" && vm.SettingsTab == "agents" && vm.SettingsDetailKind == "" && model.NonEmpty(vm.AgentsSubTab, "runtimes") == "profiles" {
		next.profilesCatalog, err = appendSyncPartial(r, outBuf, partBuf, "#profiles-model-catalog", "outerMorph", prev.profilesCatalog, prev.hasProfilesCatalog, renderComp(settings.ProfilesModelCatalog(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasProfilesCatalog = true
	} else if vm.Modal == "settings" && vm.SettingsTab == "agents" && vm.SettingsDetailKind == "edit" {
		if editing := model.FindAgent(vm.Agents, vm.SettingsDetailID); editing != nil {
			next.agentsLive, err = appendSyncPartial(r, outBuf, partBuf, "#agent-detail-live", "innerMorph", prev.agentsLive, prev.hasAgentsLive, renderComp(settings.AgentDetailLive(editing)))
			if err != nil {
				http.Error(w, "render error", http.StatusInternalServerError)
				return
			}
			next.hasAgentsLive = true
		}
	} else if vm.Modal == "settings" && vm.SettingsTab == "about" {
		next.updatesHost, err = appendSyncPartial(r, outBuf, partBuf, "#settings-about-updates", "innerMorph", prev.updatesHost, prev.hasUpdatesHost, renderComp(settings.UpdatesCard(vm)))
		if err != nil {
			http.Error(w, "render error", http.StatusInternalServerError)
			return
		}
		next.hasUpdatesHost = true
	}

	ui.mu.Lock()
	if ui.syncGen == gen {
		ui.syncDigests = next
		ui.lastSyncedRevision = rev
		ui.syncedOnce = true
	}
	ui.mu.Unlock()
	syncNativeTermState(ui, vm)

	if outBuf.Len() == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(outBuf.Bytes())
}
