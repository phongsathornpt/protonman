//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

func registerRemoteRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/ssh/save", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		port, err := strconv.Atoi(strings.TrimSpace(r.FormValue("port")))
		if err != nil || port <= 0 || port > 65535 {
			port = sshconnection.DefaultPort
		}
		authMethod := sshconnection.AuthMethod(strings.TrimSpace(r.FormValue("authMethod")))
		if !authMethod.Valid() {
			authMethod = sshconnection.AuthKey
		}
		profile := sshconnection.Profile{
			ID:              strings.TrimSpace(r.FormValue("id")),
			Name:            strings.TrimSpace(r.FormValue("name")),
			Host:            strings.TrimSpace(r.FormValue("host")),
			Port:            port,
			User:            strings.TrimSpace(r.FormValue("user")),
			AuthMethod:      authMethod,
			PrivateKeyPath:  strings.TrimSpace(r.FormValue("privateKeyPath")),
			RemoteWorkspace: strings.TrimSpace(r.FormValue("remoteWorkspace")),
			KeepAlive:       r.FormValue("keepAlive") == "true",
			ForwardAgent:    r.FormValue("forwardAgent") == "true",
		}
		if _, err := ctrl.SaveSSHConnection(profile); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("SSH host saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/delete", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if err := ctrl.DeleteSSHConnection(strings.TrimSpace(r.FormValue("id"))); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("SSH host removed.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/test", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if err := ctrl.TestSSHConnection(strings.TrimSpace(r.FormValue("id")), r.FormValue("password"), r.FormValue("passphrase")); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH connection succeeded.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/connect", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if err := ctrl.ConnectSSH(strings.TrimSpace(r.FormValue("id")), r.FormValue("password"), r.FormValue("passphrase")); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH host connected.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/disconnect", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if err := ctrl.DisconnectSSH(strings.TrimSpace(r.FormValue("id"))); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH host disconnected.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/open", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id := strings.TrimSpace(r.FormValue("id"))
		if err := ctrl.OpenSSHRemoteSession(id); err != nil {
			ui.setModalStatus("", err.Error())
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		ui.mu.Lock()
		ui.hostID = "ssh:" + id
		ui.view = "session"
		ui.modal = ""
		ui.modalNotice = ""
		ui.modalError = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	// --- Remote Folder Picker ---
	mux.HandleFunc("GET /modals/remote-picker", func(w http.ResponseWriter, r *http.Request) {
		agentID := strings.TrimSpace(r.URL.Query().Get("agent"))
		remotePath := strings.TrimSpace(r.URL.Query().Get("path"))
		listing, err := ctrl.ListRemoteDirectories(agentID, remotePath)
		picker := &model.RemotePickerView{
			AgentID:   agentID,
			Path:      listing.Path,
			Parent:    listing.Parent,
			Truncated: listing.Truncated,
		}
		if picker.Path == "" {
			picker.Path = remotePath
		}
		if err != nil {
			picker.Error = err.Error()
		} else {
			entries := make([]model.RemoteDirItemView, 0, len(listing.Entries))
			for _, e := range listing.Entries {
				entries = append(entries, model.RemoteDirItemView{
					Name:  e.Name,
					Path:  e.Path,
					IsGit: e.IsGit,
				})
			}
			picker.Entries = entries
		}
		ui.mu.Lock()
		ui.modal = "remote-picker"
		ui.remotePicker = picker
		ui.modalNotice = ""
		ui.modalError = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/remote-project/add", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		remotePath := strings.TrimSpace(r.FormValue("path"))
		name := strings.TrimSpace(r.FormValue("name"))
		if err := ctrl.AddRemoteProject(agentID, remotePath, name); err != nil {
			ui.mu.Lock()
			if ui.remotePicker != nil {
				ui.remotePicker.Error = err.Error()
			}
			ui.mu.Unlock()
			renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
			return
		}
		ui.mu.Lock()
		ui.hostID = agentID
		ui.modal = ""
		ui.remotePicker = nil
		ui.modalNotice = ""
		ui.modalError = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})
}
