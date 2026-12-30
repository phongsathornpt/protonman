//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const maxProjectFoldersUI = 16

func initProjectDraft(st *appStore, proj *model.ProjectItem) {
	st.projInitDone = proj.WorkspaceKey
	st.projNameDraft = proj.Name
	st.projNewFolderPath = ""
	st.confirmRemoveProj = ""

	folders := make([]userstores.ProjectFolderSettings, 0, max(len(proj.FolderDetails), len(proj.Folders)))
	if len(proj.FolderDetails) > 0 {
		for _, fd := range proj.FolderDetails {
			access := fd.Access
			if norm, err := userstores.NormalizeFolderAccess(access); err == nil {
				access = norm
			} else {
				access = userstores.FolderAccessReadWrite
			}
			folders = append(folders, userstores.ProjectFolderSettings{
				Path:    fd.Path,
				Label:   fd.Label,
				Primary: fd.Primary,
				Access:  access,
			})
		}
	} else {
		for i, p := range proj.Folders {
			label := "Folder"
			if i == 0 {
				label = "Workspace"
			}
			folders = append(folders, userstores.ProjectFolderSettings{
				Path:    p,
				Label:   label,
				Primary: i == 0,
				Access:  userstores.FolderAccessReadWrite,
			})
		}
	}
	ensureSinglePrimaryFolder(folders)
	st.projFolders = folders
	st.projBaselineName = proj.Name
	st.projBaselineFolders = slices.Clone(folders)
}

func ensureSinglePrimaryFolder(folders []userstores.ProjectFolderSettings) {
	if len(folders) == 0 {
		return
	}
	primaryIdx := -1
	for i := range folders {
		if folders[i].Primary {
			if primaryIdx < 0 {
				primaryIdx = i
			} else {
				folders[i].Primary = false
			}
		}
	}
	if primaryIdx < 0 {
		folders[0].Primary = true
	}
}

func projectDraftDirty(st *appStore) bool {
	if strings.TrimSpace(st.projNameDraft) != strings.TrimSpace(st.projBaselineName) {
		return true
	}
	if strings.TrimSpace(st.projNewFolderPath) != "" {
		return true
	}
	return !slices.Equal(st.projFolders, st.projBaselineFolders)
}

func folderAvailability(proj *model.ProjectItem, path string) (known, available bool) {
	clean := filepath.Clean(strings.TrimSpace(path))
	for _, fd := range proj.FolderDetails {
		if filepath.Clean(strings.TrimSpace(fd.Path)) == clean {
			return true, fd.Available
		}
	}
	return false, false
}

func addProjectFolder(st *appStore, rawPath string) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		st.modalNotice = ""
		st.modalError = "Enter an absolute folder path to add."
		return
	}
	if !filepath.IsAbs(trimmed) {
		st.modalNotice = ""
		st.modalError = "Folder path must be absolute."
		return
	}
	if len(st.projFolders) >= maxProjectFoldersUI {
		st.modalNotice = ""
		st.modalError = fmt.Sprintf("Too many folders (max %d).", maxProjectFoldersUI)
		return
	}
	clean := filepath.Clean(trimmed)
	for _, existing := range st.projFolders {
		if filepath.Clean(strings.TrimSpace(existing.Path)) == clean {
			st.modalNotice = ""
			st.modalError = fmt.Sprintf("Folder %q is already added.", clean)
			return
		}
	}
	label := "Folder"
	if len(st.projFolders) == 0 {
		label = "Workspace"
	}
	st.projFolders = append(st.projFolders, userstores.ProjectFolderSettings{
		Path:    clean,
		Label:   label,
		Primary: len(st.projFolders) == 0,
		Access:  userstores.FolderAccessReadWrite,
	})
	st.projNewFolderPath = ""
	st.modalError = ""
	st.modalNotice = ""
}

func saveProjectModal(st *appStore, proj *model.ProjectItem) {
	if pending := strings.TrimSpace(st.projNewFolderPath); pending != "" {
		st.modalNotice = ""
		st.modalError = "Click Add to include the pending folder path, or clear it before saving."
		return
	}
	if len(st.projFolders) == 0 {
		st.modalNotice = ""
		st.modalError = "At least one folder path is required."
		return
	}
	normalized := make([]userstores.ProjectFolderSettings, 0, len(st.projFolders))
	for _, f := range st.projFolders {
		clean := filepath.Clean(strings.TrimSpace(f.Path))
		access, err := userstores.NormalizeFolderAccess(f.Access)
		if err != nil {
			st.modalNotice = ""
			st.modalError = err.Error()
			return
		}
		label := strings.TrimSpace(f.Label)
		if label == "" {
			if f.Primary {
				label = "Workspace"
			} else {
				label = "Folder"
			}
		}
		normalized = append(normalized, userstores.ProjectFolderSettings{
			Path:    clean,
			Label:   label,
			Primary: f.Primary,
			Access:  access,
		})
	}
	ensureSinglePrimaryFolder(normalized)
	name := strings.TrimSpace(st.projNameDraft)
	if st.ctrl != nil {
		err := st.ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
			WorkspaceKey: proj.WorkspaceKey,
			Name:         name,
			Folders:      normalized,
		})
		if err != nil {
			st.modalNotice = ""
			st.modalError = err.Error()
			return
		}
	}
	st.projFolders = slices.Clone(normalized)
	st.projNameDraft = name
	st.projBaselineName = name
	st.projBaselineFolders = slices.Clone(normalized)
	st.modalError = ""
	st.modalNotice = "Saved project settings."
	st.syncNow()
}

func renderProjectModal(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	proj := vm.ModalProject
	if proj == nil {
		ui.Column(c).Fill().Padding(20).Gap(12).Children(func() {
			ui.Text(c, "Project not found").FontSize(14).TextColor(tok.FG)
			actionButton(c, tok, "Close", "default", func() { st.closeModal(true) })
		})
		return
	}
	if st.projInitDone != proj.WorkspaceKey {
		initProjectDraft(st, proj)
	}

	hostSubtitle := model.NonEmpty(vm.ModalProjectHostName, "This Mac")
	hostDotState := "online"
	if vm.ModalProjectHostRemote {
		if vm.ModalProjectHostOnline {
			hostSubtitle += " · Remote · Online"
		} else {
			hostSubtitle += " · Remote · Offline"
			hostDotState = "offline"
		}
	} else {
		hostSubtitle += " · Local workspace"
	}

	ui.Column(c).Fill().Children(func() {
		// Unified header matching Settings modal chrome.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 18).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Grow(1).MinWidth(0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(radiusSM).Background(tok.SurfaceContainer).Border(1, tok.BorderSubtle).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
					icon(c, "i-folder", 14, tok.Primary)
				})
				ui.Column(c).Gap(1).Grow(1).MinWidth(0).Clip().Children(func() {
					ui.Text(c, "Project Settings").FontSize(14).FontWeight(600).TextColor(tok.FG)
					ui.Row(c).AlignItems(ui.Center).Gap(6).FillWidth().MinWidth(0).Children(func() {
						statusDot(c, tok, hostDotState, 6)
						ui.Text(c, hostSubtitle).Grow(1).MinWidth(0).FontSize(11.5).TextColor(tok.Faint).SingleLine().Ellipsis("…")
					})
				})
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				kbdCap(c, "Esc")
				ghostIconBtn(c, "i-close", "Close project settings", func() { st.closeModal(true) })
			})
		})

		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(16, 18).Gap(14).Children(func() {
				if st.modalError != "" {
					feedback.Alert(c, st.modalError, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
				} else if st.modalNotice != "" {
					feedback.Alert(c, st.modalNotice, feedback.AlertProps{Type: feedback.Success, Variant: feedback.Soft}).FillWidth()
				}

				// General section.
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionLabel(c, tok, "GENERAL")
					formField(c, tok, "Name", func() {
						field.Input(c, &st.projNameDraft, field.InputProps{
							Placeholder: "Display name for this project",
						}).Label("Project name")
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, "Workspace key").FontSize(11.5).TextColor(tok.Faint).Shrink(0)
						ui.Text(c, proj.WorkspaceKey).Grow(1).MinWidth(0).Font("monospace").FontSize(11).TextColor(tok.Muted).SingleLine().TruncateMiddle()
					})
				})

				// Folders section.
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).MinWidth(0).Children(func() {
							sectionLabel(c, tok, fmt.Sprintf("FOLDERS · %d/%d", len(st.projFolders), maxProjectFoldersUI))
							ui.Text(c, "Primary folder is the default cwd").FontSize(11).TextColor(tok.Faint).SingleLine().Ellipsis("…")
						})
						if !vm.ModalProjectHostRemote && st.pickFolders != nil && len(st.projFolders) < maxProjectFoldersUI {
							actionButton(c, tok, "Browse…", "default", func() {
								go func() {
									paths, err := st.pickFolders()
									st.post(func() {
										if err != nil {
											st.modalNotice = ""
											st.modalError = err.Error()
											st.requestInvalidate()
											return
										}
										for _, p := range paths {
											addProjectFolder(st, p)
										}
										st.requestInvalidate()
									})
								}()
							})
						}
					})

					removeIdx := -1
					primaryIdx := -1
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						for i := range st.projFolders {
							folder := &st.projFolders[i]
							c.Key("pf:" + folder.Path)
							known, avail := folderAvailability(proj, folder.Path)
							dotState := "idle"
							if known {
								if avail {
									dotState = "online"
								} else {
									dotState = "warn"
								}
							}
							layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
								FillWidth().
								Padding(10, 12).
								Gap(8).
								Children(func() {
									// Top line: availability dot + path + primary/unavailable tags.
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
										statusDot(c, tok, dotState, 6)
										ui.Text(c, folder.Path).Grow(1).MinWidth(0).Font("monospace").FontSize(11.5).TextColor(tok.FG).SingleLine().TruncateMiddle()
										if known && !avail {
											badgePill(c, "Missing", "warn")
										}
										if folder.Primary {
											badgePill(c, "Primary", "accent")
										}
									})
									// Controls line: label + access + set primary + remove.
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
										ui.Box(c).Width(148).Shrink(0).Children(func() {
											field.Input(c, &folder.Label, field.InputProps{
												Placeholder: "Label",
												Size:        theme.Small,
											}).Label(fmt.Sprintf("Folder label %d", i+1))
										})
										ui.Box(c).Width(126).Shrink(0).Children(func() {
											field.Select(c, &folder.Access, field.SelectProps{
												Size: theme.Small,
												Options: []field.SelectOption{
													{Value: userstores.FolderAccessReadWrite, Label: "Read / write"},
													{Value: userstores.FolderAccessReadOnly, Label: "Read only"},
												},
											}).Label(fmt.Sprintf("Folder access %d", i+1))
										})
										ui.Box(c).Grow(1)
										if !folder.Primary {
											idx := i
											actionButton(c, tok, "Set primary", "default", func() {
												primaryIdx = idx
											})
										}
										if len(st.projFolders) > 1 {
											idx := i
											ghostIconBtn(c, "i-trash", "Remove folder", func() {
												removeIdx = idx
											})
										}
									})
								})
						}
					})
					if primaryIdx >= 0 && primaryIdx < len(st.projFolders) {
						for i := range st.projFolders {
							st.projFolders[i].Primary = (i == primaryIdx)
						}
						st.modalError = ""
						st.modalNotice = ""
					}
					if removeIdx >= 0 && removeIdx < len(st.projFolders) && len(st.projFolders) > 1 {
						wasPrimary := st.projFolders[removeIdx].Primary
						st.projFolders = slices.Delete(st.projFolders, removeIdx, removeIdx+1)
						if wasPrimary {
							ensureSinglePrimaryFolder(st.projFolders)
						}
						st.modalError = ""
						st.modalNotice = ""
					}

					// Inline add-folder bar.
					if len(st.projFolders) < maxProjectFoldersUI {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							var addInp ui.Element
							ui.Box(c).Grow(1).MinWidth(0).Children(func() {
								addInp = field.Input(c, &st.projNewFolderPath, field.InputProps{
									Placeholder: "/absolute/path/to/folder",
									Size:        theme.Small,
								}).Label("Add folder path")
							})
							if addInp.Submitted() {
								addProjectFolder(st, st.projNewFolderPath)
							}
							actionButton(c, tok, "Add", "default", func() {
								addProjectFolder(st, st.projNewFolderPath)
							})
						})
					}
				})

				// Connected runtimes section.
				if len(vm.ModalProjectRuntimes) > 0 {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						sectionLabel(c, tok, fmt.Sprintf("RUNTIMES · %d", len(vm.ModalProjectRuntimes)))
						layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
							FillWidth().
							Children(func() {
								for i, rt := range vm.ModalProjectRuntimes {
									if i > 0 {
										hDivider(c)
									}
									stateTone := "ok"
									switch rt.State {
									case "failed", "error", "offline":
										stateTone = "danger"
									case "auth_required", "starting", "working", "running":
										stateTone = "warn"
									}
									sessLabel := "No sessions"
									if rt.SessionCount == 1 {
										sessLabel = "1 session"
									} else if rt.SessionCount > 1 {
										sessLabel = fmt.Sprintf("%d sessions", rt.SessionCount)
									}
									folderSupport := "Primary only"
									if rt.SupportsAdditionalDirectories {
										folderSupport = "Multi-folder"
									}
									ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(9, 12).Gap(10).Children(func() {
										ui.Row(c).AlignItems(ui.Center).Gap(8).Grow(1).MinWidth(0).Children(func() {
											icon(c, agentIconID(rt.ID), 14, tok.Primary)
											ui.Text(c, rt.DisplayName).FontSize(12.5).FontWeight(500).TextColor(tok.FG).SingleLine().Ellipsis("…")
											badgePill(c, model.NonEmpty(rt.StateLabel, rt.State), stateTone)
										})
										ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
											ui.Text(c, sessLabel).FontSize(11).TextColor(tok.Faint).NoWrap()
											badgePill(c, folderSupport, "")
										})
									})
								}
							})
					})
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)

		// Footer with inline remove confirmation + unsaved indicator.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 18).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(10).Children(func() {
			if st.confirmRemoveProj == proj.WorkspaceKey {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "Remove project?").FontSize(12).FontWeight(500).TextColor(tok.Danger).NoWrap()
					actionButton(c, tok, "Keep", "default", func() {
						st.confirmRemoveProj = ""
					})
					actionButton(c, tok, "Confirm remove", "danger", func() {
						if st.ctrl != nil {
							if err := st.ctrl.RemoveProject(proj.WorkspaceKey); err != nil {
								st.confirmRemoveProj = ""
								st.modalNotice = ""
								st.modalError = err.Error()
								return
							}
						}
						st.closeModal(true)
					})
				})
			} else {
				actionButton(c, tok, "Remove project", "danger", func() {
					st.confirmRemoveProj = proj.WorkspaceKey
				})
			}

			ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if projectDraftDirty(st) {
					badgePill(c, "Unsaved", "warn")
				}
				actionButton(c, tok, "Cancel", "ghost", func() { st.closeModal(true) })
				actionButton(c, tok, "Save", "primary", func() {
					saveProjectModal(st, proj)
				})
			})
		})
	})
}
