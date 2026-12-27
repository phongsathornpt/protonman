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

func buildSSHConfigHostViews(entries []sshconnection.ConfigHostEntry) []model.SSHConfigHostView {
	if len(entries) == 0 {
		return nil
	}
	out := make([]model.SSHConfigHostView, 0, len(entries))
	for _, entry := range entries {
		alias := strings.TrimSpace(entry.Alias)
		if alias == "" {
			continue
		}
		out = append(out, model.SSHConfigHostView{
			Alias:    alias,
			HostName: strings.TrimSpace(entry.HostName),
			User:     strings.TrimSpace(entry.User),
			Port:     entry.Port,
		})
	}
	return out
}

// Remote SSH routes stay registered even when model.SSHHostMenuEnabled is false
// because the flag gates UI menu visibility only; remote handlers remain covered
// by phase4_test.go.
func registerRemoteRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/ssh/save", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		rawAuth := strings.TrimSpace(r.FormValue("authMethod"))
		rawPort := strings.TrimSpace(r.FormValue("port"))
		sshDraft := &model.SSHDraft{
			ID:              strings.TrimSpace(r.FormValue("id")),
			Name:            strings.TrimSpace(r.FormValue("name")),
			AuthMethod:      rawAuth,
			ConfigHost:      strings.TrimSpace(r.FormValue("configHost")),
			Host:            strings.TrimSpace(r.FormValue("host")),
			Port:            rawPort,
			User:            strings.TrimSpace(r.FormValue("user")),
			PrivateKeyPath:  strings.TrimSpace(r.FormValue("privateKeyPath")),
			RemoteWorkspace: strings.TrimSpace(r.FormValue("remoteWorkspace")),
			KeepAlive:       r.FormValue("keepAlive") == "true",
			ForwardAgent:    r.FormValue("forwardAgent") == "true",
		}
		authMethod := sshconnection.AuthKey
		if rawAuth != "" {
			candidate := sshconnection.AuthMethod(rawAuth)
			if !candidate.Valid() {
				ui.mu.Lock()
				ui.formDrafts.SSH = sshDraft
				ui.mu.Unlock()
				ui.setModalStatus("", "Unsupported SSH authentication method.")
				renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
				return
			}
			authMethod = candidate
		}
		sshDraft.AuthMethod = string(authMethod)
		port := 0
		if rawPort != "" {
			parsed, err := strconv.Atoi(rawPort)
			if err != nil || parsed < 1 || parsed > 65535 {
				ui.mu.Lock()
				ui.formDrafts.SSH = sshDraft
				ui.mu.Unlock()
				ui.setModalStatus("", "SSH port must be between 1 and 65535.")
				renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
				return
			}
			port = parsed
		} else if authMethod != sshconnection.AuthConfig {
			port = sshconnection.DefaultPort
		}
		profile := sshconnection.Profile{
			ID:              sshDraft.ID,
			Name:            sshDraft.Name,
			Host:            sshDraft.Host,
			Port:            port,
			User:            sshDraft.User,
			AuthMethod:      authMethod,
			ConfigHost:      sshDraft.ConfigHost,
			PrivateKeyPath:  sshDraft.PrivateKeyPath,
			RemoteWorkspace: sshDraft.RemoteWorkspace,
			KeepAlive:       sshDraft.KeepAlive,
			ForwardAgent:    sshDraft.ForwardAgent,
		}
		if _, err := ctrl.SaveSSHConnection(profile); err != nil {
			ui.mu.Lock()
			ui.formDrafts.SSH = sshDraft
			ui.mu.Unlock()
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("SSH host saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/delete", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		if err := ctrl.DeleteSSHConnection(strings.TrimSpace(r.FormValue("id"))); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("SSH host removed.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/test", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		if err := ctrl.TestSSHConnection(strings.TrimSpace(r.FormValue("id")), r.FormValue("password"), r.FormValue("passphrase")); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH connection succeeded.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/connect", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		if err := ctrl.ConnectSSH(strings.TrimSpace(r.FormValue("id")), r.FormValue("password"), r.FormValue("passphrase")); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH host connected.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		if err := ctrl.DisconnectSSH(strings.TrimSpace(r.FormValue("id"))); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("SSH host disconnected.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/ssh/open", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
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
		if !parseFormOrBadRequest(w, r) {
			return
		}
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
