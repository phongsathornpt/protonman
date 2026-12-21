//go:build desktop || desktop_gio

// Package projectsettings owns the desktop Project Settings page: editing a
// project's name and multi-folder workspace paths. Application persistence and
// folder availability checks stay outside this presentation component.
package projectsettings

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

const (
	modalMaxWidthDp     = 1120
	modalMaxHeightDp    = 760
	modalMarginDp       = 24
	modalSidebarWidthDp = 210
)

var folderLabelPresets = []string{"Workspace", "Frontend", "Backend", "Shared", "Folder"}

type Folder struct {
	Path        string
	Label       string
	Description string
	Primary     bool
	Available   bool
}

type Project struct {
	ID           string
	WorkspaceKey string
	Name         string
	Folders      []Folder
}

// Draft is the editable project state emitted on save.
type Draft struct {
	WorkspaceKey string
	Name         string
	Folders      []Folder
}

type Input struct {
	Chrome          uikit.Chrome
	Projects        []Project
	ActiveProjectID string
	Error           string
	OnSelectProject func(string)
	OnBack          func()
	OnClose         func()
	OnSave          func(Draft, bool) error
}

type folderWidgets struct {
	roleButton   *widget.Clickable
	removeButton *widget.Clickable
	labelButtons map[string]*widget.Clickable
}

type Component struct {
	activeProjectID    string
	loaded             bool
	loadedFingerprint  string
	loadedName         string
	loadedFolders      []Folder
	workspaceKey       string
	nameEditor         widget.Editor
	draftFolders       []Folder
	dirty              bool
	showAdd            bool
	addPathEditor      widget.Editor
	addLabel           string
	addError           string
	localError         string
	roleMenuKey        string
	scroll             layout.List
	projectList        layout.List
	projectButtons     map[string]*widget.Clickable
	folderWidgetMap    map[string]*folderWidgets
	scrim              widget.Clickable
	backButton         widget.Clickable
	closeButton        widget.Clickable
	addButton          widget.Clickable
	addConfirmButton   widget.Clickable
	addCancelButton    widget.Clickable
	cancelButton       widget.Clickable
	saveButton         widget.Clickable
	applyButton        widget.Clickable
	newFolderLabelBtns map[string]*widget.Clickable
}

func New() *Component {
	return &Component{
		scroll:             layout.List{Axis: layout.Vertical},
		projectList:        layout.List{Axis: layout.Vertical},
		projectButtons:     make(map[string]*widget.Clickable),
		folderWidgetMap:    make(map[string]*folderWidgets),
		newFolderLabelBtns: make(map[string]*widget.Clickable),
		addLabel:           "Frontend",
	}
}

// Reset clears draft state so the next layout reloads the active project.
func (c *Component) Reset() {
	if c == nil {
		return
	}
	c.loaded = false
	c.loadedFingerprint = ""
	c.activeProjectID = ""
	c.dirty = false
	c.showAdd = false
	c.addError = ""
	c.localError = ""
	c.roleMenuKey = ""
	c.addPathEditor.SetText("")
	c.nameEditor.SetText("")
	c.workspaceKey = ""
}

func (c *Component) Dirty() bool { return c != nil && c.dirty }

// NameEditor returns the project-name editor for host focus management.
func (c *Component) NameEditor() *widget.Editor { return &c.nameEditor }

func (c *Component) Sync(input Input) {
	c.sync(input)
}

func (c *Component) sync(input Input) {
	if c == nil {
		return
	}
	project, ok := findProject(input.Projects, input.ActiveProjectID)
	if !ok {
		if len(input.Projects) == 0 {
			c.loaded = false
			c.activeProjectID = ""
			return
		}
		project = input.Projects[0]
	}
	if c.loaded {
		c.refreshDirty()
	}
	fingerprint := projectFingerprint(project)
	if !c.loaded || c.activeProjectID != project.ID || (c.loadedFingerprint != fingerprint && !c.dirty) {
		c.load(project)
	}
}

func findProject(projects []Project, activeID string) (Project, bool) {
	for _, project := range projects {
		if project.ID == activeID {
			return project, true
		}
	}
	return Project{}, false
}

func (c *Component) load(project Project) {
	c.activeProjectID = project.ID
	c.loaded = true
	c.loadedFingerprint = projectFingerprint(project)
	c.workspaceKey = strings.TrimSpace(project.WorkspaceKey)
	if c.workspaceKey == "" {
		c.workspaceKey = project.ID
	}
	c.nameEditor.SetText(project.Name)
	c.draftFolders = cloneFolders(normalizeDraftFolders(project.Folders))
	c.loadedName = project.Name
	c.loadedFolders = cloneFolders(c.draftFolders)
	c.dirty = false
	c.localError = ""
	c.addError = ""
	c.showAdd = false
	c.roleMenuKey = ""
	c.addPathEditor.SetText("")
	c.addLabel = "Frontend"
	c.pruneWidgetMaps()
}

func cloneFolders(folders []Folder) []Folder {
	if len(folders) == 0 {
		return nil
	}
	return append([]Folder(nil), folders...)
}

func normalizeDraftFolders(folders []Folder) []Folder {
	out := cloneFolders(folders)
	primary := -1
	for index := range out {
		if out[index].Primary {
			if primary < 0 {
				primary = index
			} else {
				out[index].Primary = false
			}
		}
		if strings.TrimSpace(out[index].Label) == "" {
			if out[index].Primary {
				out[index].Label = "Workspace"
			} else {
				out[index].Label = "Folder"
			}
		}
	}
	if len(out) > 0 && primary < 0 {
		out[0].Primary = true
		if strings.TrimSpace(out[0].Label) == "" {
			out[0].Label = "Workspace"
		}
	}
	return out
}

func projectFingerprint(project Project) string {
	var b strings.Builder
	b.WriteString(project.ID)
	b.WriteByte('\x00')
	b.WriteString(project.WorkspaceKey)
	b.WriteByte('\x00')
	b.WriteString(project.Name)
	for _, folder := range project.Folders {
		b.WriteByte('\x1e')
		b.WriteString(folder.Path)
		b.WriteByte('\x1f')
		b.WriteString(folder.Label)
		b.WriteByte('\x1f')
		b.WriteString(folder.Description)
		if folder.Primary {
			b.WriteString("\x1fP")
		}
		if folder.Available {
			b.WriteString("\x1fA")
		}
	}
	return b.String()
}

func foldersEqual(left, right []Folder) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Path != right[index].Path ||
			left[index].Label != right[index].Label ||
			left[index].Description != right[index].Description ||
			left[index].Primary != right[index].Primary {
			return false
		}
	}
	return true
}

func (c *Component) refreshDirty() {
	c.dirty = c.nameEditor.Text() != c.loadedName || !foldersEqual(c.draftFolders, c.loadedFolders)
}

func (c *Component) pruneWidgetMaps() {
	live := make(map[string]struct{}, len(c.draftFolders))
	for _, folder := range c.draftFolders {
		live[folder.Path] = struct{}{}
	}
	for key := range c.folderWidgetMap {
		if _, ok := live[key]; !ok {
			delete(c.folderWidgetMap, key)
		}
	}
}

func (c *Component) projectButton(id string) *widget.Clickable {
	if c.projectButtons == nil {
		c.projectButtons = make(map[string]*widget.Clickable)
	}
	btn := c.projectButtons[id]
	if btn == nil {
		if len(c.projectButtons) > 128 {
			clear(c.projectButtons)
		}
		btn = new(widget.Clickable)
		c.projectButtons[id] = btn
	}
	return btn
}

func (c *Component) folderWidgets(path string) *folderWidgets {
	if c.folderWidgetMap == nil {
		c.folderWidgetMap = make(map[string]*folderWidgets)
	}
	entry := c.folderWidgetMap[path]
	if entry == nil {
		entry = &folderWidgets{labelButtons: make(map[string]*widget.Clickable)}
		c.folderWidgetMap[path] = entry
	}
	if entry.roleButton == nil {
		entry.roleButton = new(widget.Clickable)
	}
	if entry.removeButton == nil {
		entry.removeButton = new(widget.Clickable)
	}
	return entry
}

func (c *Component) newFolderLabelButton(label string) *widget.Clickable {
	if c.newFolderLabelBtns == nil {
		c.newFolderLabelBtns = make(map[string]*widget.Clickable)
	}
	btn := c.newFolderLabelBtns[label]
	if btn == nil {
		btn = new(widget.Clickable)
		c.newFolderLabelBtns[label] = btn
	}
	return btn
}

func (c *Component) draft() Draft {
	return Draft{
		WorkspaceKey: c.workspaceKey,
		Name:         strings.TrimSpace(c.nameEditor.Text()),
		Folders:      cloneFolders(c.draftFolders),
	}
}

// Layout renders the centered Project Settings modal over a dimmed backdrop.
func (c *Component) Layout(gtx layout.Context, input Input) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	c.sync(input)
	c.refreshDirty()
	if strings.TrimSpace(input.Error) != "" {
		c.localError = strings.TrimSpace(input.Error)
	}
	chrome := input.Chrome
	if chrome.Colors.Surface.A == 0 {
		chrome = fallbackChrome(chrome)
	}

	// Dim backdrop. A clickable overlay consumes pointer input so the
	// underlying workspace cannot be interacted with while the modal is open.
	backdrop := func(gtx layout.Context) layout.Dimensions {
		paint.FillShape(gtx.Ops, scrimColor(chrome), clip.Rect{Max: gtx.Constraints.Max}.Op())
		return c.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})
	}
	if len(input.Projects) == 0 {
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Expanded(backdrop),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return c.layoutEmpty(gtx, chrome, input)
			}),
		)
	}

	maxWidth := min(gtx.Constraints.Max.X-2*gtx.Dp(modalMarginDp), gtx.Dp(modalMaxWidthDp))
	maxHeight := min(gtx.Constraints.Max.Y-2*gtx.Dp(modalMarginDp), gtx.Dp(modalMaxHeightDp))
	if maxWidth < 360 {
		maxWidth = max(320, gtx.Constraints.Max.X-2*gtx.Dp(12))
	}
	if maxHeight < 320 {
		maxHeight = max(280, gtx.Constraints.Max.Y-2*gtx.Dp(12))
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(backdrop),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(maxWidth, maxHeight)
			gtx.Constraints.Max = image.Pt(maxWidth, maxHeight)
			border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
			return chrome.RoundedSurface(gtx, uikit.ShapeExtraLarge, chrome.Colors.Surface, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Pt(maxWidth, maxHeight)
				gtx.Constraints.Max = image.Pt(maxWidth, maxHeight)
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutSidebar(gtx, chrome, input)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w := max(1, gtx.Dp(1))
						gtx.Constraints.Min = image.Pt(w, maxHeight)
						gtx.Constraints.Max = image.Pt(w, maxHeight)
						paint.FillShape(gtx.Ops, border, clip.Rect{Max: image.Pt(w, maxHeight)}.Op())
						return layout.Dimensions{Size: image.Pt(w, maxHeight)}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return c.layoutMain(gtx, chrome, input)
					}),
				)
			})
		}),
	)
}

func (c *Component) layoutEmpty(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
	return chrome.RoundedSurface(gtx, uikit.ShapeExtraLarge, chrome.Colors.Surface, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 22, Bottom: 22, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Project Settings", unit.Sp(22), font.SemiBold, chrome.Colors.OnSurface, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6, Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "No projects are available yet. Start a session from a workspace first.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return projectActionButton(gtx, chrome, &c.backButton, "Back to workspace", projectActionSecondary, 28, func() {
						call(input.OnBack)
					})
				}),
			)
		})
	})
}

func (c *Component) layoutSidebar(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	width := gtx.Dp(unit.Dp(modalSidebarWidthDp))
	height := gtx.Constraints.Max.Y
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	paint.FillShape(gtx.Ops, chrome.Colors.SurfaceContainerLow, clip.Rect{Max: image.Pt(width, height)}.Op())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconFolder, 15, chrome.Colors.Primary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Projects", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(input.Projects) == 0 {
				return layout.Dimensions{}
			}
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.projectList.Layout(gtx, len(input.Projects), func(gtx layout.Context, index int) layout.Dimensions {
					project := input.Projects[index]
					return c.layoutProjectListItem(gtx, chrome, input, project, project.ID == c.activeProjectID)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := max(1, gtx.Dp(1))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutSidebarNavButton(gtx, chrome, input)
			})
		}),
	)
}

func (c *Component) layoutProjectListItem(gtx layout.Context, chrome uikit.Chrome, input Input, project Project, active bool) layout.Dimensions {
	btn := c.projectButton(project.ID)
	if btn.Clicked(gtx) && input.OnSelectProject != nil {
		input.OnSelectProject(project.ID)
	}
	height := gtx.Dp(40)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	background := color.NRGBA{}
	if active {
		background = chrome.Colors.SurfaceContainerHigh
	} else if btn.Hovered() {
		background = chrome.Colors.SurfaceContainer
	}
	name := strings.TrimSpace(project.Name)
	if name == "" {
		name = project.ID
	}
	monogram := projectMonogram(name)
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(active).Add(gtx.Ops)
	semantic.DescriptionOp("Project settings for " + name).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertical(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return badgeBox(gtx, chrome, monogram, chrome.Colors.PrimaryContainer, chrome.Colors.Primary, 22)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, name, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, folderCountLabel(len(project.Folders)), unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
					)
				})
			})
		})
	})
}

func (c *Component) layoutSidebarNavButton(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	btn := &c.backButton
	if btn.Clicked(gtx) && input.OnBack != nil {
		input.OnBack()
	}
	height := gtx.Dp(32)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	bg := color.NRGBA{}
	if btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHigh
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertical(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconChevronLeft, 14, chrome.Colors.OnSurfaceVariant)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Back to workspace", uikit.TextLabelMedium, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
							})
						}),
					)
				})
			})
		})
	})
}

func (c *Component) layoutMain(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutHeader(gtx, chrome, input)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := max(1, gtx.Dp(1))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.layoutBody(gtx, chrome, input)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutFooter(gtx, chrome, input)
		}),
	)
}

func (c *Component) layoutHeader(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	return uikit.Inset{Top: 20, Bottom: 14, Left: 24, Right: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Project Settings", unit.Sp(24), font.Medium, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Manage project folders used to debug the frontend, backend, and shared services in one session.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.closeButtonLayout(gtx, chrome, input)
			}),
		)
	})
}

func (c *Component) closeButtonLayout(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	btn := &c.closeButton
	if btn.Clicked(gtx) {
		call(input.OnClose)
	}
	size := gtx.Dp(28)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	bg := color.NRGBA{}
	if btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHigh
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Close Project Settings").Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, uikit.IconClose, 15, chrome.Colors.OnSurfaceVariant)
			})
		})
	})
}

func (c *Component) layoutBody(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	return c.scroll.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return uikit.Inset{Top: 16, Bottom: 16, Left: 22, Right: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutMetadataFields(gtx, chrome)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutFoldersCard(gtx, chrome)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if err := strings.TrimSpace(c.displayError(input)); err != "" {
						return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if chrome.ActionIcon == nil {
										return layout.Dimensions{}
									}
									return chrome.ActionIcon(gtx, uikit.IconWarning, 13, chrome.Colors.OnErrorContainer)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, err, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 3)
									})
								}),
							)
						})
					}
					return layout.Dimensions{}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutDebugContext(gtx, chrome)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutInfoCard(gtx, chrome)
					})
				}),
			)
		})
	})
}

func (c *Component) displayError(input Input) string {
	if err := strings.TrimSpace(c.localError); err != "" {
		return err
	}
	return strings.TrimSpace(input.Error)
}

func (c *Component) layoutMetadataFields(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	half := max(0, (gtx.Constraints.Max.X-gtx.Dp(12))/2)
	if gtx.Constraints.Max.X < gtx.Dp(520) {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutNameField(gtx, chrome, gtx.Constraints.Max.X)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutWorkspaceKeyField(gtx, chrome, gtx.Constraints.Max.X)
				})
			}),
		)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = half
			gtx.Constraints.Max.X = half
			return c.layoutNameField(gtx, chrome, half)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Spacer{Width: unit.Dp(12)}.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = half
			gtx.Constraints.Max.X = half
			return c.layoutWorkspaceKeyField(gtx, chrome, half)
		}),
	)
}

func (c *Component) layoutNameField(gtx layout.Context, chrome uikit.Chrome, width int) layout.Dimensions {
	gtx.Constraints.Min.X = width
	gtx.Constraints.Max.X = width
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Project name", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return projectInputBox(gtx, chrome, 36, true, func(gtx layout.Context) layout.Dimensions {
				ed := material.Editor(chrome.Material, &c.nameEditor, "Project name")
				ed.TextSize = uikit.TextLabelMedium
				ed.Color = chrome.Colors.OnSurface
				ed.HintColor = chrome.Colors.OnSurfaceVariant
				ed.SelectionColor = chrome.Colors.PrimaryContainer
				return ed.Layout(gtx)
			})
		}),
	)
}

func (c *Component) layoutWorkspaceKeyField(gtx layout.Context, chrome uikit.Chrome, width int) layout.Dimensions {
	gtx.Constraints.Min.X = width
	gtx.Constraints.Max.X = width
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Workspace key", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return projectInputBox(gtx, chrome, 36, false, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, c.workspaceKey, uikit.TextLabelMedium, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
	)
}

func projectInputBox(gtx layout.Context, chrome uikit.Chrome, heightDp int, focusedBorder bool, content layout.Widget) layout.Dimensions {
	height := gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	if focusedBorder && chrome.Material != nil {
		border = uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	}
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, border, 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Max.Y = height
		return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return centerVertical(gtx, content)
		})
	})
}

func (c *Component) layoutFoldersCard(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		rows := make([]layout.FlexChild, 0, len(c.draftFolders)*3+4)
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Folder paths", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return badgeBox(gtx, chrome, folderCountLabel(len(c.draftFolders)), chrome.Colors.SurfaceContainerHigh, chrome.Colors.OnSurfaceVariant, 20)
					}),
				)
			})
		}))
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return cardDivider(gtx, chrome)
		}))
		for index := range c.draftFolders {
			index := index
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if index > 0 {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutFolderRow(gtx, chrome, index, gtx.Constraints.Max.X)
						}),
					)
				}
				return c.layoutFolderRow(gtx, chrome, index, gtx.Constraints.Max.X)
			}))
			if c.roleMenuKey == c.draftFolders[index].Path {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutRoleMenu(gtx, chrome, index)
				}))
			}
		}
		if c.showAdd {
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutAddFolderForm(gtx, chrome) }),
				)
			}))
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutAddFolderRow(gtx, chrome) }),
			)
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}

func cardDivider(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	h := max(1, gtx.Dp(1))
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	gtx.Constraints.Min = image.Pt(w, h)
	gtx.Constraints.Max = image.Pt(w, h)
	paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.6), clip.Rect{Max: image.Pt(w, h)}.Op())
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (c *Component) layoutFolderRow(gtx layout.Context, chrome uikit.Chrome, index, width int) layout.Dimensions {
	folder := &c.draftFolders[index]
	widgets := c.folderWidgets(folder.Path)
	gtx.Constraints.Min.X = width
	gtx.Constraints.Max.X = width
	return uikit.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(34)
				gtx.Constraints.Min = image.Pt(size, size)
				gtx.Constraints.Max = image.Pt(size, size)
				return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerHigh, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), 1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Pt(size, size)
					gtx.Constraints.Max = image.Pt(size, size)
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconFolder, 16, chrome.Colors.OnSurfaceVariant)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return monoLabel(gtx, chrome, displayFolderPath(folder.Path), uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurface, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if folder.Primary {
											return badgeBox(gtx, chrome, "Primary", chrome.Colors.PrimaryContainer, chrome.Colors.Primary, 18)
										}
										return badgeBox(gtx, chrome, folder.Label, roleBadgeBackground(chrome, folder.Label), roleBadgeForeground(chrome, folder.Label), 18)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										desc := folder.Description
										if strings.TrimSpace(desc) == "" {
											desc = defaultFolderDescription(folder.Label, folder.Primary)
										}
										return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										state := " · unavailable"
										color := chrome.Colors.OnErrorContainer
										if folder.Available {
											state = " · available"
											color = chrome.Colors.OnSurfaceVariant
										}
										return chrome.Label(gtx, state, unit.Sp(11), font.Normal, color, 1)
									}),
								)
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if widgets.roleButton.Clicked(gtx) {
					if c.roleMenuKey == folder.Path {
						c.roleMenuKey = ""
					} else {
						c.roleMenuKey = folder.Path
					}
				}
				label := strings.TrimSpace(folder.Label)
				if label == "" {
					label = "Folder"
				}
				return projectSmallSelectButton(gtx, chrome, widgets.roleButton, label, "Change folder role")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if folder.Primary {
					return layout.Dimensions{}
				}
				if widgets.removeButton.Clicked(gtx) {
					c.removeFolder(index)
				}
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return projectIconButton(gtx, chrome, widgets.removeButton, uikit.IconTrash, "Remove folder")
				})
			}),
		)
	})
}

func (c *Component) layoutRoleMenu(gtx layout.Context, chrome uikit.Chrome, index int) layout.Dimensions {
	if index < 0 || index >= len(c.draftFolders) {
		return layout.Dimensions{}
	}
	folder := &c.draftFolders[index]
	widgets := c.folderWidgets(folder.Path)
	return uikit.Inset{Top: 2, Bottom: 8, Left: 56, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		row := make([]layout.FlexChild, 0, len(folderLabelPresets))
		for _, label := range folderLabelPresets {
			label := label
			btn := widgets.labelButtons[label]
			if btn == nil {
				btn = new(widget.Clickable)
				widgets.labelButtons[label] = btn
			}
			if btn.Clicked(gtx) {
				c.setFolderLabel(index, label)
				c.roleMenuKey = ""
			}
			active := strings.EqualFold(folder.Label, label)
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					bg := chrome.Colors.SurfaceContainerLow
					fg := chrome.Colors.OnSurfaceVariant
					if active {
						bg = chrome.Colors.PrimaryContainer
						fg = chrome.Colors.OnPrimaryContainer
					}
					if btn.Hovered() {
						bg = chrome.Colors.SurfaceContainerHigh
					}
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5, Bottom: 5, Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, fg, 1)
							})
						})
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, row...)
	})
}

func (c *Component) layoutAddFolderForm(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Folder path", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return projectInputBox(gtx, chrome, 34, true, func(gtx layout.Context) layout.Dimensions {
						ed := material.Editor(chrome.Material, &c.addPathEditor, "/absolute/path/to/folder")
						ed.TextSize = uikit.TextLabelMedium
						ed.Color = chrome.Colors.OnSurface
						ed.HintColor = chrome.Colors.OnSurfaceVariant
						ed.SelectionColor = chrome.Colors.PrimaryContainer
						return ed.Layout(gtx)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					labels := make([]layout.FlexChild, 0, len(folderLabelPresets)+1)
					labels = append(labels, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Role", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
					}))
					for _, label := range folderLabelPresets {
						label := label
						if label == "Workspace" {
							continue
						}
						btn := c.newFolderLabelButton(label)
						if btn.Clicked(gtx) {
							c.addLabel = label
						}
						active := strings.EqualFold(c.addLabel, label)
						labels = append(labels, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								bg := chrome.Colors.SurfaceContainerLow
								fg := chrome.Colors.OnSurfaceVariant
								if active {
									bg = chrome.Colors.PrimaryContainer
									fg = chrome.Colors.OnPrimaryContainer
								}
								if btn.Hovered() {
									bg = chrome.Colors.SurfaceContainerHigh
								}
								return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, label, unit.Sp(11), font.Medium, fg, 1)
										})
									})
								})
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, labels...)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if strings.TrimSpace(c.addError) == "" {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, c.addError, unit.Sp(11), font.Normal, chrome.Colors.OnErrorContainer, 2)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return projectActionButton(gtx, chrome, &c.addConfirmButton, "Add folder", projectActionPrimary, 28, func() {
								c.addFolderFromInput()
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return projectActionButton(gtx, chrome, &c.addCancelButton, "Cancel", projectActionGhost, 28, func() {
									c.showAdd = false
									c.addError = ""
									c.addPathEditor.SetText("")
								})
							})
						}),
					)
				})
			}),
		)
	})
}

func (c *Component) layoutAddFolderRow(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Add another local folder to make it available for file context and terminals.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return projectActionButton(gtx, chrome, &c.addButton, "+ Add folder path", projectActionSecondary, 28, func() {
						if c.showAdd {
							c.showAdd = false
							c.addError = ""
							return
						}
						c.showAdd = true
						c.addError = ""
						c.addPathEditor.SetText("")
						c.addLabel = "Frontend"
					})
				})
			}),
		)
	})
}

func (c *Component) layoutDebugContext(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	secondary := make([]Folder, 0, len(c.draftFolders))
	for _, folder := range c.draftFolders {
		if !folder.Primary {
			secondary = append(secondary, folder)
		}
	}
	if len(secondary) == 0 {
		return layout.Dimensions{}
	}
	if len(secondary) > 4 {
		secondary = secondary[:4]
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "DEBUG CONTEXT", unit.Sp(11), font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
	}
	for start := 0; start < len(secondary); start += 2 {
		start := start
		end := min(start+2, len(secondary))
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cols := make([]layout.FlexChild, 0, 3)
			for index := start; index < end; index++ {
				index := index
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return c.layoutDebugTile(gtx, chrome, secondary[index])
				}))
				if index+1 < end {
					cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx)
					}))
				}
			}
			if end-start == 1 {
				cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }))
			}
			return uikit.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutDebugTile(gtx layout.Context, chrome uikit.Chrome, folder Folder) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return uikit.Inset{Top: 11, Bottom: 11, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return statusDotBox(gtx, roleBadgeForeground(chrome, folder.Label))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, folder.Label, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurface, 1)
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return monoLabel(gtx, chrome, filepath.Base(filepath.Clean(folder.Path)), unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					desc := folder.Description
					if strings.TrimSpace(desc) == "" {
						desc = defaultFolderDescription(folder.Label, false)
					}
					return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
					})
				}),
			)
		})
	})
}

func (c *Component) layoutInfoCard(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.PrimaryContainer, 0.18), uikit.WithAlpha(chrome.Colors.Primary, 0.35), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return uikit.Inset{Top: 11, Bottom: 11, Left: 13, Right: 13}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if chrome.ActionIcon == nil {
						return layout.Dimensions{}
					}
					return chrome.ActionIcon(gtx, uikit.IconInfo, 15, chrome.Colors.Primary)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "One project, multiple folders. The primary folder is sent as the session working directory. Additional folders are shared with agents that support extra directories; if the primary folder is missing, new sessions stay blocked until it is available again.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 4)
					})
				}),
			)
		})
	})
}

func (c *Component) layoutFooter(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	h := max(1, gtx.Dp(1))
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	border := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 10, Left: 22, Right: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Changes apply to new sessions. Existing sessions keep their original folder context.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return projectActionButton(gtx, chrome, &c.cancelButton, "Cancel", projectActionGhost, 28, func() {
							c.localError = ""
							c.Reset()
							call(input.OnClose)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return projectActionButton(gtx, chrome, &c.saveButton, "Save", projectActionSecondary, 28, func() {
								c.submit(input, false)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return projectActionButton(gtx, chrome, &c.applyButton, "Save & Apply", projectActionPrimary, 28, func() {
								c.submit(input, true)
							})
						})
					}),
				)
			})
		}),
	)
	return border
}

func (c *Component) submit(input Input, apply bool) {
	if input.OnSave == nil {
		return
	}
	if err := input.OnSave(c.draft(), apply); err != nil {
		c.localError = err.Error()
		return
	}
	c.localError = ""
	c.loadedName = c.nameEditor.Text()
	c.loadedFolders = cloneFolders(c.draftFolders)
	c.dirty = false
}

func (c *Component) addFolderFromInput() {
	raw := strings.TrimSpace(c.addPathEditor.Text())
	if raw == "" {
		c.addError = "Folder path is required"
		return
	}
	if !filepath.IsAbs(raw) {
		c.addError = "Folder path must be absolute"
		return
	}
	clean := filepath.Clean(raw)
	for _, folder := range c.draftFolders {
		if folder.Path == clean {
			c.addError = "This folder is already in the project"
			return
		}
	}
	label := strings.TrimSpace(c.addLabel)
	if label == "" {
		label = "Folder"
	}
	c.draftFolders = append(c.draftFolders, Folder{
		Path:        clean,
		Label:       label,
		Description: defaultFolderDescription(label, false),
		Primary:     false,
		Available:   true,
	})
	c.addError = ""
	c.showAdd = false
	c.addPathEditor.SetText("")
	c.addLabel = "Frontend"
	c.refreshDirty()
}

func (c *Component) removeFolder(index int) {
	if index < 0 || index >= len(c.draftFolders) || c.draftFolders[index].Primary {
		return
	}
	c.draftFolders = append(c.draftFolders[:index], c.draftFolders[index+1:]...)
	c.roleMenuKey = ""
	c.pruneWidgetMaps()
	c.refreshDirty()
}

func (c *Component) setFolderLabel(index int, label string) {
	if index < 0 || index >= len(c.draftFolders) {
		return
	}
	folder := &c.draftFolders[index]
	oldDefault := defaultFolderDescription(folder.Label, folder.Primary)
	if strings.TrimSpace(folder.Description) == "" || strings.TrimSpace(folder.Description) == oldDefault {
		folder.Description = defaultFolderDescription(label, folder.Primary)
	}
	folder.Label = label
	c.refreshDirty()
}

func defaultFolderDescription(label string, primary bool) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "workspace":
		if primary {
			return "ACP cwd · project root"
		}
		return "Workspace folder"
	case "frontend":
		return "Debug target · dev server at :5173"
	case "backend":
		return "Debug target · API server at :8080"
	case "shared":
		return "Shared library or service"
	default:
		if primary {
			return "ACP cwd · project root"
		}
		return "Additional local folder"
	}
}

func displayFolderPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(trimmed, home) {
		if trimmed == home {
			return "~"
		}
		if strings.HasPrefix(trimmed, home+string(filepath.Separator)) {
			return "~" + trimmed[len(home):]
		}
	}
	return trimmed
}

func folderCountLabel(count int) string {
	if count == 1 {
		return "1 folder"
	}
	return intString(count) + " folders"
}

func intString(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	idx := len(buf)
	for value > 0 {
		idx--
		buf[idx] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		idx--
		buf[idx] = '-'
	}
	return string(buf[idx:])
}

func projectMonogram(name string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) >= 2 {
		first := []rune(parts[0])
		second := []rune(parts[1])
		if len(first) > 0 && len(second) > 0 {
			return strings.ToUpper(string(first[0]) + string(second[0]))
		}
	}
	runes := []rune(strings.TrimSpace(name))
	if len(runes) == 0 {
		return "?"
	}
	if len(runes) == 1 {
		return strings.ToUpper(string(runes[0]))
	}
	return strings.ToUpper(string(runes[:2]))
}

func roleBadgeBackground(chrome uikit.Chrome, label string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "frontend":
		return chrome.Colors.SuccessContainer
	case "backend":
		return chrome.Colors.WarningContainer
	case "shared":
		return chrome.Colors.PrimaryContainer
	default:
		return chrome.Colors.SurfaceContainerHigh
	}
}

func roleBadgeForeground(chrome uikit.Chrome, label string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "frontend":
		return chrome.Colors.OnSuccessContainer
	case "backend":
		return chrome.Colors.OnWarningContainer
	case "shared":
		return chrome.Colors.OnPrimaryContainer
	default:
		return chrome.Colors.OnSurfaceVariant
	}
}

func scrimColor(chrome uikit.Chrome) color.NRGBA {
	if chrome.Colors.Surface.R < 0x80 {
		return color.NRGBA{R: 8, G: 8, B: 16, A: 190}
	}
	return color.NRGBA{R: 18, G: 20, B: 34, A: 118}
}

func fallbackChrome(chrome uikit.Chrome) uikit.Chrome {
	colors := uikit.ColorsForMode("mocha")
	chrome.Colors = colors
	if chrome.RoundedSurface == nil {
		chrome.RoundedSurface = func(gtx layout.Context, radius unit.Dp, background color.NRGBA, content layout.Widget) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := content(gtx)
			call := macro.Stop()
			cl := clip.RRect{Rect: image.Rectangle{Max: dims.Size}, SE: gtx.Dp(radius), SW: gtx.Dp(radius), NW: gtx.Dp(radius), NE: gtx.Dp(radius)}.Push(gtx.Ops)
			paint.Fill(gtx.Ops, background)
			call.Add(gtx.Ops)
			cl.Pop()
			return dims
		}
	}
	if chrome.BorderSurface == nil {
		chrome.BorderSurface = func(gtx layout.Context, radius unit.Dp, background, border color.NRGBA, borderWidth int, content layout.Widget) layout.Dimensions {
			dims := chrome.RoundedSurface(gtx, radius, background, content)
			if borderWidth > 0 {
				widget.Border{Color: border, CornerRadius: radius, Width: unit.Dp(borderWidth)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: dims.Size}
				})
			}
			return dims
		}
	}
	if chrome.Label == nil {
		chrome.Label = func(gtx layout.Context, value string, size unit.Sp, weight font.Weight, color color.NRGBA, maxLines int) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			paint.ColorOp{Color: color}.Add(gtx.Ops)
			return widget.Label{MaxLines: maxLines}.Layout(gtx, uikit.FallbackShaper(), font.Font{Weight: weight}, size, value, macro.Stop())
		}
	}
	if chrome.Material == nil {
		chrome.Material = uikit.FallbackTheme()
	}
	return chrome
}

func centerVertical(gtx layout.Context, content layout.Widget) layout.Dimensions {
	return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(content))
}

func monoLabel(gtx layout.Context, chrome uikit.Chrome, value string, size unit.Sp, weight font.Weight, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	face := font.Font{Weight: weight}
	if chrome.MonoFont != nil {
		face = chrome.MonoFont(weight)
	}
	var shaper *text.Shaper
	if chrome.Material != nil {
		shaper = chrome.Material.Shaper
	}
	if shaper == nil {
		shaper = uikit.FallbackShaper()
	}
	return widget.Label{MaxLines: maxLines}.Layout(gtx, shaper, face, size, value, macro.Stop())
}

func badgeBox(gtx layout.Context, chrome uikit.Chrome, label string, bg, fg color.NRGBA, heightDp int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min.Y = h
	gtx.Constraints.Max.Y = h
	return chrome.RoundedSurface(gtx, uikit.ShapeFull, bg, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = h
		return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return centerVertical(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(10), font.SemiBold, fg, 1)
			})
		})
	})
}

func statusDotBox(gtx layout.Context, tint color.NRGBA) layout.Dimensions {
	size := gtx.Dp(6)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	paint.FillShape(gtx.Ops, tint, clip.Ellipse{Max: image.Pt(size, size)}.Op(gtx.Ops))
	return layout.Dimensions{Size: image.Pt(size, size)}
}

type projectActionVariant uint8

const (
	projectActionSecondary projectActionVariant = iota
	projectActionPrimary
	projectActionGhost
)

func projectActionButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label string, variant projectActionVariant, heightDp int, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	h := gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min.Y = h
	bg := chrome.Colors.SurfaceContainerHigh
	fg := chrome.Colors.OnSurface
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	switch variant {
	case projectActionPrimary:
		bg = chrome.Colors.Primary
		fg = chrome.Colors.OnPrimary
		border = color.NRGBA{}
	case projectActionGhost:
		bg = color.NRGBA{}
		fg = chrome.Colors.OnSurfaceVariant
		border = color.NRGBA{}
	}
	if variant != projectActionPrimary && btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
		fg = chrome.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = h
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, boolInt(border.A > 0), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = h
			return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertical(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(11), font.SemiBold, fg, 1)
				})
			})
		})
	})
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func projectSmallSelectButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label, description string) layout.Dimensions {
	h := gtx.Dp(28)
	gtx.Constraints.Min.Y = h
	w := gtx.Dp(104)
	gtx.Constraints.Min.X = w
	gtx.Constraints.Max.X = w
	bg := chrome.Colors.SurfaceContainerHigh
	fg := chrome.Colors.OnSurface
	if btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = h
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = h
			return uikit.Inset{Left: 9, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertical(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, label, unit.Sp(11), font.Medium, fg, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconChevronDown, 11, chrome.Colors.OnSurfaceVariant)
						}),
					)
				})
			})
		})
	})
}

func projectIconButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, icon uikit.Icon, description string) layout.Dimensions {
	size := gtx.Dp(28)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	bg := color.NRGBA{}
	fg := chrome.Colors.OnSurfaceVariant
	if btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
		fg = chrome.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.8), 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 14, fg)
			})
		})
	})
}

func call(fn func()) {
	if fn != nil {
		fn()
	}
}
