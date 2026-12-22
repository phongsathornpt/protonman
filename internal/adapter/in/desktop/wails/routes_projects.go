//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views"
	"github.com/phongsathornpt/protonman/internal/app"
)

func registerProjectRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	openProjectModal := func(w http.ResponseWriter, r *http.Request, projID string) {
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
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	}
	mux.HandleFunc("GET /modals/project", func(w http.ResponseWriter, r *http.Request) {
		openProjectModal(w, r, r.URL.Query().Get("id"))
	})
	mux.HandleFunc("GET /modals/project/{id}", func(w http.ResponseWriter, r *http.Request) {
		openProjectModal(w, r, r.PathValue("id"))
	})

	mux.HandleFunc("POST /actions/project/toggle", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		projID := strings.TrimSpace(r.FormValue("projectId"))
		openView := r.FormValue("open") == "true"
		snap := ctrl.Snapshot()
		ui.mu.Lock()
		currentExpanded := ui.expandedProjID
		if currentExpanded == "" && !ui.projectCollapsed {
			currentExpanded = snapshotToViewModel(snap, ui, time.Now()).ExpandedProjID
		}
		wasExpanded := !ui.projectCollapsed && currentExpanded == projID
		if openView || !wasExpanded {
			ui.expandedProjID = projID
			ui.projectCollapsed = false
			if openView {
				ui.view = "session"
				ui.timelineLimit = defaultTimelinePageSize
			}
			ui.mu.Unlock()
			if openView {
				ctrl.SelectProject(projID)
			}
		} else {
			ui.expandedProjID = ""
			ui.projectCollapsed = true
			ui.mu.Unlock()
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), openView))
	})

	mux.HandleFunc("POST /actions/project/save", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		key := strings.TrimSpace(r.FormValue("workspaceKey"))
		name := strings.TrimSpace(r.FormValue("name"))
		paths := r.Form["folderPath"]
		accesses := r.Form["folderAccess"]
		primaryIdx, _ := strconv.Atoi(r.FormValue("primaryIndex"))
		folders := make([]app.ProjectFolderSettings, 0, len(paths)+1)
		for i, p := range paths {
			clean := strings.TrimSpace(p)
			if clean == "" {
				continue
			}
			access := app.FolderAccessReadWrite
			if i < len(accesses) && strings.TrimSpace(accesses[i]) == "read_only" {
				access = "read_only"
			}
			folders = append(folders, app.ProjectFolderSettings{
				Path:    clean,
				Primary: i == primaryIdx,
				Access:  access,
			})
		}
		if addPath := strings.TrimSpace(r.FormValue("addFolderPath")); addPath != "" {
			folders = append(folders, app.ProjectFolderSettings{
				Path:    addPath,
				Primary: len(folders) == 0,
				Access:  app.FolderAccessReadWrite,
			})
		}
		if err := ctrl.SaveProjectSettings(app.ProjectWorkspaceSettings{
			WorkspaceKey: key,
			Name:         name,
			Folders:      folders,
		}); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("Project settings saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/project/remove", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		key := strings.TrimSpace(r.FormValue("workspaceKey"))
		if key == "" {
			key = strings.TrimSpace(r.FormValue("projectId"))
		}
		if r.FormValue("cancel") == "true" || key == "" {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
			return
		}
		if r.FormValue("confirm") != "true" {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = key
			ui.modalError = ""
			ui.modalNotice = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
			return
		}
		if err := ctrl.RemoveProject(key); err != nil {
			ui.mu.Lock()
			ui.confirmRemoveProjectKey = ""
			ui.modalError = err.Error()
			ui.modalNotice = ""
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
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
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/project/refresh", func(w http.ResponseWriter, r *http.Request) {
		ctrl.RefreshProjectAvailability()
		ui.setModalStatus("Folder availability checked.", "")
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})
}
