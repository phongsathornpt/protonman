//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const maxProjectFoldersUI = 16

func initProjectDraft(st *appStore, proj *model.ProjectItem) {
	st.projInitDone = proj.WorkspaceKey
	st.projNameDraft.Set(proj.Name)
	st.projNewFolderPath.Set("")
	st.confirmRemoveProj.Set("")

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
	st.projRev.Update(func(n int) int { return n + 1 })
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
	if strings.TrimSpace(st.projNameDraft.Get()) != strings.TrimSpace(st.projBaselineName) {
		return true
	}
	if strings.TrimSpace(st.projNewFolderPath.Get()) != "" {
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
		st.modalNotice.Set("")
		st.modalError.Set("Enter an absolute folder path to add.")
		return
	}
	if !filepath.IsAbs(trimmed) {
		st.modalNotice.Set("")
		st.modalError.Set("Folder path must be absolute.")
		return
	}
	if len(st.projFolders) >= maxProjectFoldersUI {
		st.modalNotice.Set("")
		st.modalError.Set(fmt.Sprintf("Too many folders (max %d).", maxProjectFoldersUI))
		return
	}
	clean := filepath.Clean(trimmed)
	for _, existing := range st.projFolders {
		if filepath.Clean(strings.TrimSpace(existing.Path)) == clean {
			st.modalNotice.Set("")
			st.modalError.Set(fmt.Sprintf("Folder %q is already added.", clean))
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
	st.projNewFolderPath.Set("")
	st.modalError.Set("")
	st.modalNotice.Set("")
	st.projRev.Update(func(n int) int { return n + 1 })
}

func saveProjectModal(st *appStore, proj *model.ProjectItem) {
	if pending := strings.TrimSpace(st.projNewFolderPath.Peek()); pending != "" {
		st.modalNotice.Set("")
		st.modalError.Set("Click Add to include the pending folder path, or clear it before saving.")
		return
	}
	if len(st.projFolders) == 0 {
		st.modalNotice.Set("")
		st.modalError.Set("At least one folder path is required.")
		return
	}
	normalized := make([]userstores.ProjectFolderSettings, 0, len(st.projFolders))
	for _, f := range st.projFolders {
		clean := filepath.Clean(strings.TrimSpace(f.Path))
		access, err := userstores.NormalizeFolderAccess(f.Access)
		if err != nil {
			st.modalNotice.Set("")
			st.modalError.Set(err.Error())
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
	name := strings.TrimSpace(st.projNameDraft.Peek())
	if st.ctrl == nil {
		st.projFolders = slices.Clone(normalized)
		st.projNameDraft.Set(name)
		st.projBaselineName = name
		st.projBaselineFolders = slices.Clone(normalized)
		st.modalError.Set("")
		st.modalNotice.Set("Saved project settings.")
		st.projRev.Update(func(n int) int { return n + 1 })
		st.syncNow()
		return
	}
	targetProjID := st.modalProjectID.Peek()
	gen := st.projModalGenSnapshot()
	payload := userstores.ProjectWorkspaceSettings{
		WorkspaceKey: proj.WorkspaceKey,
		Name:         name,
		Folders:      slices.Clone(normalized),
	}
	st.runAsync(func() error {
		return st.ctrl.SaveProjectSettings(payload)
	}, func(err error) {
		if st.modal.Peek() != "project" || st.modalProjectID.Peek() != targetProjID || st.projModalGenSnapshot() != gen {
			st.syncNow()
			return
		}
		if err != nil {
			st.modalNotice.Set("")
			st.modalError.Set(err.Error())
			return
		}
		st.projFolders = slices.Clone(normalized)
		st.projNameDraft.Set(name)
		st.projBaselineName = name
		st.projBaselineFolders = slices.Clone(normalized)
		st.modalError.Set("")
		st.modalNotice.Set("Saved project settings.")
		st.projRev.Update(func(n int) int { return n + 1 })
		st.syncNow()
	})
}

func renderProjectModal(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	proj := vm.ModalProject
	if proj == nil {
		ui.Column().Style(styleFull, s.Padding(20), s.Gap(12)).Children(func() {
			ui.Text("Project not found").Style(s.FontSize(14), s.TextColor(tok.FG))
			actionButton(st, "Close", "default", func() { st.closeModal(true) })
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

	ui.Column().Style(styleFull).Children(func() {
		// Unified header matching Settings modal chrome.
		ui.Row().Style(styleRowBetween, s.Padding(12, 18), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Box().Style(s.Width(30), s.Height(30), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					icon("i-folder", 14, tok.Primary)
				})
				ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
					ui.Text("Project Settings").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
					ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
						statusDot(st, hostDotState, 6)
						ui.Text(hostSubtitle).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(tok.Faint), styleTruncate)
					})
				})
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				kbdCap(st, "Esc")
				ghostIconBtn(st, "i-close", "Close project settings", func() { st.closeModal(true) })
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 18), s.Gap(14)).Children(func() {
				if errMsg := st.modalError.Get(); errMsg != "" {
					alertBanner(st, errMsg, "error")
				} else if notice := st.modalNotice.Get(); notice != "" {
					alertBanner(st, notice, "success")
				}

				// General section.
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					sectionLabel(st, "GENERAL")
					formFieldReq(st, "Name", false, "", func() {
						ui.TextInput(st.projNameDraft).
							Placeholder("Display name for this project").
							Label("Project name").
							Style(s.Width(s.Fill))
					})
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Overflow(s.Clip)).Children(func() {
						ui.Text("Workspace key").Style(s.FontSize(11.5), s.TextColor(tok.Faint), s.NoShrink(true))
						ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text(proj.WorkspaceKey).Style(s.Width(s.Fill), s.Font(fontMono), s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
						})
					})
				})

				// Folders section.
				ui.Dynamic(func() {
					_ = st.projRev.Get()
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
								sectionLabel(st, fmt.Sprintf("FOLDERS · %d/%d", len(st.projFolders), maxProjectFoldersUI))
								ui.Text("Primary folder is the default cwd").Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
							})
							if !vm.ModalProjectHostRemote && st.pickFolders != nil && len(st.projFolders) < maxProjectFoldersUI {
								actionButton(st, "Browse…", "default", func() {
									targetProjID := st.modalProjectID.Peek()
									gen := st.projModalGenSnapshot()
									go func() {
										paths, err := st.pickFolders()
										st.post(func() {
											if st.modal.Peek() != "project" || st.modalProjectID.Peek() != targetProjID || st.projModalGenSnapshot() != gen {
												return
											}
											if err != nil {
												st.modalNotice.Set("")
												st.modalError.Set(err.Error())
												return
											}
											for _, p := range paths {
												addProjectFolder(st, p)
											}
										})
									}()
								})
							}
						})

						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							for i := range st.projFolders {
								idx := i
								folder := st.projFolders[idx]
								known, avail := folderAvailability(proj, folder.Path)
								dotState := "idle"
								if known {
									if avail {
										dotState = "online"
									} else {
										dotState = "warn"
									}
								}
								cardBox(st, func() {
									ui.Column().Key("pf:"+folder.Path).Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8)).Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Overflow(s.Clip)).Children(func() {
											statusDot(st, dotState, 6)
											ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
												ui.Text(folder.Path).Style(s.Width(s.Fill), s.Font(fontMono), s.FontSize(11.5), s.TextColor(tok.FG), styleTruncate)
											})
											if known && !avail {
												badgePill(st, "Missing", "warn")
											}
											if folder.Primary {
												badgePill(st, "Primary", "accent")
											}
										})
										labelSig := ui.NewSignal(folder.Label)
										accessSig := ui.NewSignal(folder.Access)
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
											ui.TextInput(labelSig).
												Placeholder("Label").
												Label(fmt.Sprintf("Folder label %d", idx+1)).
												OnChange(func() {
													if idx < len(st.projFolders) {
														st.projFolders[idx].Label = labelSig.Peek()
														st.projRev.Update(func(n int) int { return n + 1 })
													}
												}).
												Style(s.Width(148), s.NoShrink(true), s.FontSize(12))
											ui.SelectNamed(accessSig, []string{userstores.FolderAccessReadWrite, userstores.FolderAccessReadOnly}, func(v string) string {
												if v == userstores.FolderAccessReadOnly {
													return "Read-only"
												}
												return "Read & write"
											}).
												Label(fmt.Sprintf("Folder access %d", idx+1)).
												OnChange(func() {
													if idx < len(st.projFolders) {
														st.projFolders[idx].Access = accessSig.Peek()
														st.projRev.Update(func(n int) int { return n + 1 })
													}
												}).
												Style(s.Width(136), s.NoShrink(true), s.FontSize(12))
											ui.Box().Style(s.Grow(1))
											if !folder.Primary {
												actionButton(st, "Set primary", "default", func() {
													for j := range st.projFolders {
														st.projFolders[j].Primary = (j == idx)
													}
													st.modalError.Set("")
													st.modalNotice.Set("")
													st.projRev.Update(func(n int) int { return n + 1 })
												})
											}
											if len(st.projFolders) > 1 {
												ghostIconBtn(st, "i-trash", "Remove folder", func() {
													if len(st.projFolders) <= 1 || idx >= len(st.projFolders) {
														return
													}
													wasPrimary := st.projFolders[idx].Primary
													st.projFolders = slices.Delete(st.projFolders, idx, idx+1)
													if wasPrimary {
														ensureSinglePrimaryFolder(st.projFolders)
													}
													st.modalError.Set("")
													st.modalNotice.Set("")
													st.projRev.Update(func(n int) int { return n + 1 })
												})
											}
										})
									})
								})
							}
						})

						if len(st.projFolders) < maxProjectFoldersUI {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.TextInput(st.projNewFolderPath).
									OnSubmit(func() { addProjectFolder(st, st.projNewFolderPath.Peek()) }).
									Placeholder("/absolute/path/to/folder").
									Label("Add folder path").
									Style(s.Grow(1), s.MinWidth(0), s.FontSize(12))
								actionButton(st, "Add", "default", func() {
									addProjectFolder(st, st.projNewFolderPath.Peek())
								})
							})
						}
					})
				})

				// Connected runtimes section.
				if len(vm.ModalProjectRuntimes) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						sectionLabel(st, fmt.Sprintf("RUNTIMES · %d", len(vm.ModalProjectRuntimes)))
						cardBox(st, func() {
							for i, rt := range vm.ModalProjectRuntimes {
								if i > 0 {
									hDivider(st)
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
								ui.Row().Key("proj-rt:"+rt.ID).Style(styleRowBetween, s.Padding(9, 12), s.Gap(10)).Children(func() {
									ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
										icon(agentIconID(rt.ID), 14, tok.Primary)
										ui.Text(rt.DisplayName).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
										badgePill(st, model.NonEmpty(rt.StateLabel, rt.State), stateTone)
									})
									ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
										ui.Text(sessLabel).Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoWrap(true))
										badgePill(st, folderSupport, "")
									})
								})
							}
						})
					})
				}
			})
		})

		// Footer with inline remove confirmation + unsaved indicator.
		ui.Row().Style(styleRowBetween, s.Padding(12, 18), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(10)).Children(func() {
			if st.confirmRemoveProj.Get() == proj.WorkspaceKey {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("Remove project?").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Danger), s.NoWrap(true))
					actionButton(st, "Keep", "default", func() {
						st.confirmRemoveProj.Set("")
					})
					actionButton(st, "Confirm remove", "danger", func() {
						if st.ctrl == nil {
							st.closeModal(true)
							return
						}
						wsKey := proj.WorkspaceKey
						targetProjID := st.modalProjectID.Peek()
						gen := st.projModalGenSnapshot()
						st.runAsync(func() error {
							return st.ctrl.RemoveProject(wsKey)
						}, func(err error) {
							if st.modal.Peek() != "project" || st.modalProjectID.Peek() != targetProjID || st.projModalGenSnapshot() != gen {
								st.syncNow()
								return
							}
							if err != nil {
								st.confirmRemoveProj.Set("")
								st.modalNotice.Set("")
								st.modalError.Set(err.Error())
								return
							}
							st.closeModal(true)
						})
					})
				})
			} else {
				actionButton(st, "Remove project", "danger", func() {
					st.confirmRemoveProj.Set(proj.WorkspaceKey)
				})
			}

			ui.Dynamic(func() {
				_ = st.projRev.Get()
				dirty := projectDraftDirty(st)
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					if dirty {
						badgePill(st, "Unsaved", "warn")
					}
					actionButton(st, "Cancel", "ghost", func() { st.closeModal(true) })
					actionButton(st, "Save", "primary", func() {
						saveProjectModal(st, proj)
					})
				})
			})
		})
	})
}
