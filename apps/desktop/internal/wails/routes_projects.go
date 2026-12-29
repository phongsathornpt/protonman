//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func registerProjectRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	openProjectModal := func(w http.ResponseWriter, r *http.Request, projID string) {
		ctrl.RefreshProjectAvailability()
		ui.mu.Lock()
		ui.modal = "project"
		ui.settingsTab = "project"
		ui.modalProjectID = strings.TrimSpace(projID)
		ui.confirmRemoveProjectKey = ""
		ui.clearSettingsDetailLocked()
		ui.modalNotice = ""
		ui.modalError = ""
		ui.remotePicker = nil
		ui.imageID = ""
		ui.closePopoversLocked()
		ui.resetSyncDigestsLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	}
	mux.HandleFunc("GET /modals/project", func(w http.ResponseWriter, r *http.Request) {
		openProjectModal(w, r, r.URL.Query().Get("id"))
	})
	mux.HandleFunc("GET /modals/project/{id}", func(w http.ResponseWriter, r *http.Request) {
		openProjectModal(w, r, r.PathValue("id"))
	})

	mux.HandleFunc("POST /actions/project/toggle", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		projID := strings.TrimSpace(r.FormValue("projectId"))
		openView := r.FormValue("open") == "true"
		snap := ctrl.Snapshot()
		var persistIDs []string
		ui.mu.Lock()
		ui.ensureExpandedInitLocked(snap)
		wasExpanded := ui.expandedProjIDs[projID]
		if openView || !wasExpanded {
			if projID != "" {
				ui.expandedProjIDs[projID] = true
				ui.expandedProjID = projID
				ui.projectCollapsed = false
			}
			if openView {
				ui.view = "session"
				ui.timelineLimit = defaultTimelinePageSize
			}
		} else {
			delete(ui.expandedProjIDs, projID)
			if ui.expandedProjID == projID {
				ui.expandedProjID = ""
			}
			ui.projectCollapsed = len(ui.expandedProjIDs) == 0
		}
		persistIDs = ui.expandedIDsListLocked()
		ui.mu.Unlock()
		if openView {
			ctrl.SelectProject(projID)
		}
		ctrl.SetExpandedProjects(persistIDs)
		if openView {
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
			return
		}
		snap = ctrl.Snapshot()
		uvs := func() uiViewSnapshot {
			ui.mu.Lock()
			defer ui.mu.Unlock()
			return ui.viewSnapshotLocked(snap)
		}()
		vm := buildViewModelFromSnapshot(snap, uvs, time.Now(), false)
		syncNativeTermState(ui, vm)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(vm, false))
	})

	mux.HandleFunc("POST /actions/project/save", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		key := strings.TrimSpace(r.FormValue("workspaceKey"))
		name := strings.TrimSpace(r.FormValue("name"))
		paths := r.Form["folderPath"]
		accesses := r.Form["folderAccess"]
		primaryIdx, _ := strconv.Atoi(r.FormValue("primaryIndex"))
		folders := make([]userstores.ProjectFolderSettings, 0, len(paths)+1)
		for i, p := range paths {
			clean := strings.TrimSpace(p)
			if clean == "" {
				continue
			}
			access := userstores.FolderAccessReadWrite
			if i < len(accesses) && strings.TrimSpace(accesses[i]) == "read_only" {
				access = "read_only"
			}
			folders = append(folders, userstores.ProjectFolderSettings{
				Path:    clean,
				Primary: i == primaryIdx,
				Access:  access,
			})
		}
		addPath := strings.TrimSpace(r.FormValue("addFolderPath"))
		if addPath != "" {
			folders = append(folders, userstores.ProjectFolderSettings{
				Path:    addPath,
				Primary: len(folders) == 0,
				Access:  userstores.FolderAccessReadWrite,
			})
		}
		if err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
			WorkspaceKey: key,
			Name:         name,
			Folders:      folders,
		}); err != nil {
			draftFolders := make([]model.ProjectFolderDraft, 0, len(paths))
			for i, p := range paths {
				clean := strings.TrimSpace(p)
				if clean == "" {
					continue
				}
				access := userstores.FolderAccessReadWrite
				if i < len(accesses) && strings.TrimSpace(accesses[i]) == "read_only" {
					access = "read_only"
				}
				draftFolders = append(draftFolders, model.ProjectFolderDraft{
					Path:      clean,
					Access:    access,
					Primary:   i == primaryIdx,
					Available: true,
				})
			}
			ui.mu.Lock()
			ui.formDrafts.Project = &model.ProjectDraft{
				WorkspaceKey:  key,
				Name:          name,
				AddFolderPath: addPath,
				Folders:       draftFolders,
			}
			ui.mu.Unlock()
			ui.setModalStatus("", err.Error())
		} else {
			ui.mu.Lock()
			ui.formDrafts.Project = nil
			ui.mu.Unlock()
			ui.setModalStatus("Project settings saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/project/remove", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		key := strings.TrimSpace(r.FormValue("workspaceKey"))
		if key == "" {
			key = strings.TrimSpace(r.FormValue("projectId"))
		}
		if r.FormValue("cancel") == "true" || key == "" {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		if r.FormValue("confirm") != "true" {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = key
			ui.modalError = ""
			ui.modalNotice = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		if err := ctrl.RemoveProject(key); err != nil {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = ""
			ui.modalError = err.Error()
			ui.modalNotice = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		ui.mu.Lock()
		ui.confirmRemoveProjectKey = ""
		ui.modal = ""
		ui.modalProjectID = ""
		ui.modalNotice = ""
		ui.modalError = ""
		if ui.expandedProjID == key {
			ui.expandedProjID = ""
		}
		ui.view = "home"
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), true))
	})

	mux.HandleFunc("POST /actions/project/refresh", func(w http.ResponseWriter, r *http.Request) {
		ctrl.RefreshProjectAvailability()
		ui.setModalStatus("Folder availability checked.", "")
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}
