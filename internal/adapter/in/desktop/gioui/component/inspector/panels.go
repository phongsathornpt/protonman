//go:build desktop || desktop_gio

package inspector

import (
	"fmt"
	"image"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type TodoItem struct{ Status, Text string }
type Todo struct {
	SessionID string
	Revision  uint64
	Items     []TodoItem
}

type TodoSource struct {
	SessionID string
	Revision  uint64
	Count     int
	Load      func() []TodoItem
}

type cachedTodoItem struct {
	marker   string
	text     string
	semantic string
}

type todoViewCache struct {
	valid         bool
	sessionID     string
	revision      uint64
	count         int
	completed     int
	percent       int
	revisionLabel string
	progressLabel string
	items         []cachedTodoItem
}
type MemoryEntry struct {
	ID, Kind, Key, Value string
	Confidence           float64
	UsageCount           uint64
}
type Memory struct {
	SessionID string
	Revision  uint64
	Workspace []MemoryEntry
	Global    []MemoryEntry
}

// MemorySource avoids per-frame slice copies when the caller already knows
// whether its cached view is up to date.
type MemorySource struct {
	SessionID      string
	Revision       uint64
	WorkspaceCount int
	GlobalCount    int
	Load           func() Memory
}

type memoryListItem struct {
	isHeader bool
	title    string
	kind     string
	key      string
	value    string
	metadata string
	semantic string
}

type memoryViewCache struct {
	valid        bool
	sessionID    string
	revision     uint64
	workspaceLen int
	globalLen    int
	items        []memoryListItem
}

func (c *Component) LayoutGoal(gtx layout.Context, goal string, chrome Chrome) layout.Dimensions {
	goal = strings.TrimSpace(goal)
	hasGoal := goal != ""
	if !hasGoal {
		goal = "No active goal set"
	}
	goal = compactText(goal, 1200)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return panelTitle(gtx, chrome, "Active Goal") }),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !hasGoal {
						return layout.Dimensions{}
					}
					return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.PrimaryContainer, func(gtx layout.Context) layout.Dimensions {
						return chrome.Inset(gtx, layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "ACTIVE", uikit.TextLabelSmall, font.Bold, chrome.Colors.OnPrimaryContainer, 1)
						})
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			bg, border, textColor := chrome.Colors.SurfaceContainerLowest, chrome.Colors.OutlineVariant, chrome.Colors.OnSurface
			if hasGoal {
				border = chrome.Colors.Primary
			} else {
				textColor = chrome.Colors.OnSurfaceVariant
			}
			return chrome.Inset(gtx, layout.Inset{Top: 8}, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
					return chrome.Inset(gtx, layout.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, goal, uikit.TextTitleSmall, font.Normal, textColor, 8)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								tip := "Goals are managed by the connected agent."
								if hasGoal {
									tip = "Directs autonomous planning, subagents, and task plans."
								}
								return chrome.Inset(gtx, layout.Inset{Top: 6}, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, tip, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
								})
							}),
						)
					})
				})
			})
		}),
	)
}

func (c *Component) LayoutTodo(gtx layout.Context, todo Todo, chrome Chrome) layout.Dimensions {
	return c.LayoutTodoSource(gtx, TodoSource{
		SessionID: todo.SessionID,
		Revision:  todo.Revision,
		Count:     len(todo.Items),
		Load:      func() []TodoItem { return todo.Items },
	}, chrome)
}

func (c *Component) LayoutTodoSource(gtx layout.Context, source TodoSource, chrome Chrome) layout.Dimensions {
	view := c.cachedTodoView(source)
	children := make([]layout.FlexChild, 0, 2+len(view.items))
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return panelTitle(gtx, chrome, "Task Plan") }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if view.revisionLabel == "" {
					return layout.Dimensions{}
				}
				return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
					return chrome.Inset(gtx, layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, view.revisionLabel, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					})
				})
			}),
		)
	}))
	if len(view.items) == 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return emptyPanel(gtx, chrome, "No task plan active. Protonman coordinates tasks automatically using session TODOs.", 3)
		}))
	} else {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 6, Bottom: 8}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, view.progressLabel, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Inset(gtx, layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = gtx.Dp(6), gtx.Dp(6)
							return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLowest, func(gtx layout.Context) layout.Dimensions {
								width := gtx.Constraints.Max.X * view.percent / 100
								if width < gtx.Dp(6) && view.completed > 0 {
									width = gtx.Dp(6)
								}
								gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
								return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.Primary, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Min} })
							})
						})
					}),
				)
			})
		}))
		for i := range view.items {
			item := view.items[i]
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTodoItem(gtx, item, chrome) }))
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) cachedTodoView(source TodoSource) *todoViewCache {
	cache := &c.todoCache
	if cache.valid &&
		cache.sessionID == source.SessionID &&
		cache.revision == source.Revision &&
		cache.count == source.Count &&
		(cache.revision != 0 || source.Count == 0) {
		return cache
	}
	var rawItems []TodoItem
	if source.Load != nil {
		rawItems = source.Load()
	}
	completed := 0
	items := cache.items[:0]
	for _, raw := range rawItems {
		status := strings.TrimSpace(raw.Status)
		marker := TodoMarker(status)
		if marker == "✓" {
			completed++
		}
		text := compactText(strings.TrimSpace(raw.Text), 500)
		if text == "" {
			text = "Untitled task"
		}
		description := "TODO " + marker + " " + text
		if status != "" {
			description += ", " + status
		}
		items = append(items, cachedTodoItem{
			marker:   marker,
			text:     text,
			semantic: description,
		})
	}
	revisionLabel := ""
	if source.Revision > 0 {
		revisionLabel = fmt.Sprintf("rev %d", source.Revision)
	}
	percent := 0
	progressLabel := ""
	if len(items) > 0 {
		percent = completed * 100 / len(items)
		progressLabel = fmt.Sprintf("%d of %d completed (%d%%)", completed, len(items), percent)
	}
	cache.valid = true
	cache.sessionID = source.SessionID
	cache.revision = source.Revision
	cache.count = len(items)
	cache.completed = completed
	cache.percent = percent
	cache.revisionLabel = revisionLabel
	cache.progressLabel = progressLabel
	cache.items = items
	return cache
}

func layoutTodoItem(gtx layout.Context, item cachedTodoItem, chrome Chrome) layout.Dimensions {
	marker, textColor, border := item.marker, chrome.Colors.OnSurface, chrome.Colors.OutlineVariant
	if marker == "✓" {
		textColor = chrome.Colors.OnSurfaceVariant
	} else if marker == "◐" {
		border = chrome.Colors.Primary
	}
	semantic.DescriptionOp(item.semantic).Add(gtx.Ops)
	return chrome.Inset(gtx, layout.Inset{Top: 3, Bottom: 3}, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLowest, border, 1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Dp(24)
						switch marker {
						case "✓":
							return chrome.ActionIcon(gtx, uikit.IconCheck, 14, chrome.Colors.OnSuccessContainer)
						case "◐":
							return chrome.ActionIcon(gtx, uikit.IconBolt, 14, chrome.Colors.Primary)
						default:
							size := gtx.Dp(8)
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							return chrome.RoundedSurface(gtx, uikit.ShapeFull, chrome.Colors.OutlineVariant, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(size, size)}
							})
						}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, item.text, uikit.TextTitleSmall, font.Normal, textColor, 3)
					}),
				)
			})
		})
	})
}

func (c *Component) LayoutMemory(gtx layout.Context, memory Memory, chrome Chrome) layout.Dimensions {
	return c.LayoutMemorySource(gtx, MemorySource{
		SessionID:      memory.SessionID,
		Revision:       memory.Revision,
		WorkspaceCount: len(memory.Workspace),
		GlobalCount:    len(memory.Global),
		Load:           func() Memory { return memory },
	}, chrome)
}

func (c *Component) LayoutMemorySource(gtx layout.Context, source MemorySource, chrome Chrome) layout.Dimensions {
	total := source.WorkspaceCount + source.GlobalCount
	header := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return panelTitle(gtx, chrome, "Durable Memory") }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
					return chrome.Inset(gtx, layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, fmt.Sprintf("%d stored", total), uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					})
				})
			}),
		)
	})
	if total == 0 {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			header,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return emptyPanel(gtx, chrome, "No workspace or global memory. Protonman captures durable facts and user preferences as you work.", 3)
			}),
		)
	}
	items := c.cachedMemoryItems(source)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		header,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 6, Bottom: 4, Left: 4, Right: 4}, func(gtx layout.Context) layout.Dimensions {
				return c.memoryList.Layout(gtx, len(items), func(gtx layout.Context, index int) layout.Dimensions {
					return layoutMemoryListItem(gtx, items[index], chrome)
				})
			})
		}),
	)
}

func (c *Component) cachedMemoryItems(source MemorySource) []memoryListItem {
	cache := &c.memoryCache
	if cache.valid &&
		cache.sessionID == source.SessionID &&
		cache.revision == source.Revision &&
		cache.workspaceLen == source.WorkspaceCount &&
		cache.globalLen == source.GlobalCount {
		return cache.items
	}
	if cache.sessionID != source.SessionID {
		c.memoryList.Position = layout.Position{}
	}
	var memory Memory
	if source.Load != nil {
		memory = source.Load()
	}
	items := cache.items[:0]
	items = appendMemorySectionItems(items, "Workspace Facts", memory.Workspace)
	items = appendMemorySectionItems(items, "Global Preferences", memory.Global)
	cache.valid = true
	cache.sessionID = source.SessionID
	cache.revision = source.Revision
	cache.workspaceLen = source.WorkspaceCount
	cache.globalLen = source.GlobalCount
	cache.items = items
	return items
}

func appendMemorySectionItems(dst []memoryListItem, title string, entries []MemoryEntry) []memoryListItem {
	if len(entries) == 0 {
		return dst
	}
	headerIndex := len(dst)
	dst = append(dst, memoryListItem{
		isHeader: true,
		title:    strings.ToUpper(title),
	})
	added := 0
	for _, entry := range entries {
		if item, ok := buildMemoryListItem(entry); ok {
			dst = append(dst, item)
			added++
		}
	}
	if added == 0 {
		return dst[:headerIndex]
	}
	return dst
}

func buildMemoryListItem(entry MemoryEntry) (memoryListItem, bool) {
	key := strings.TrimSpace(entry.Key)
	value := compactText(strings.TrimSpace(entry.Value), 1200)
	if key == "" {
		key = strings.TrimSpace(entry.ID)
	}
	key = compactText(key, 240)
	if key == "" && value == "" {
		return memoryListItem{}, false
	}
	description := "Memory "
	if entry.Kind != "" {
		description += entry.Kind + " "
	}
	description += key
	if value != "" {
		description += ": " + value
	}
	kind := strings.ToUpper(entry.Kind)
	if kind == "" {
		kind = "FACT"
	}
	metadata := memoryMetadata(entry)
	if metadata != "" {
		metadata = metadata
	}
	return memoryListItem{
		kind:     kind,
		key:      key,
		value:    value,
		metadata: metadata,
		semantic: description,
	}, true
}

func layoutMemoryListItem(gtx layout.Context, item memoryListItem, chrome Chrome) layout.Dimensions {
	if item.isHeader {
		return chrome.Inset(gtx, layout.Inset{Top: 6, Bottom: 2}, func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, item.title, uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
		})
	}
	semantic.DescriptionOp(item.semantic).Add(gtx.Ops)
	return chrome.Inset(gtx, layout.Inset{Top: 3, Bottom: 3}, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLowest, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}, func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, 3)
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SecondaryContainer, func(gtx layout.Context) layout.Dimensions {
								return chrome.Inset(gtx, layout.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, item.kind, uikit.TextLabelSmall, font.Bold, chrome.Colors.OnSecondaryContainer, 1)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Inset(gtx, layout.Inset{Left: 6}, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, item.key, uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
							})
						}),
					)
				}))
				if item.value != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Inset(gtx, layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, item.value, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 5)
						})
					}))
				}
				if item.metadata != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Inset(gtx, layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, item.metadata, uikit.TextLabelSmall, font.Normal, chrome.Colors.Outline, 1)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		})
	})
}

func memoryMetadata(entry MemoryEntry) string {
	parts := make([]string, 0, 2)
	if entry.Confidence > 0 {
		parts = append(parts, fmt.Sprintf("%.0f%% confidence", entry.Confidence*100))
	}
	if entry.UsageCount > 0 {
		parts = append(parts, fmt.Sprintf("%d uses", entry.UsageCount))
	}
	return strings.Join(parts, " · ")
}

func panelTitle(gtx layout.Context, chrome Chrome, title string) layout.Dimensions {
	return chrome.Label(gtx, title, uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 2)
}

func emptyPanel(gtx layout.Context, chrome Chrome, text string, lines int) layout.Dimensions {
	return chrome.Inset(gtx, layout.Inset{Top: 8}, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerLowest, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, text, uikit.TextTitleSmall, font.Normal, chrome.Colors.OnSurfaceVariant, lines)
			})
		})
	})
}

func compactText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	if maxRunes <= 0 {
		return value
	}
	count, prefixEnd := 0, 0
	for index := 0; index < len(value); {
		if count == maxRunes {
			if maxRunes == 1 {
				return "…"
			}
			return strings.TrimSpace(value[:prefixEnd]) + "…"
		}
		_, width := utf8.DecodeRuneInString(value[index:])
		index += width
		count++
		if count == maxRunes-1 {
			prefixEnd = index
		}
	}
	return value
}

func CompactText(value string, maxRunes int) string { return compactText(value, maxRunes) }

func TodoMarker(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "complete", "done":
		return "✓"
	case "in_progress", "in-progress", "doing":
		return "◐"
	default:
		return "○"
	}
}

type RuntimePanelInput struct {
	ProviderEditor         *widget.Editor
	ModelEditor            *widget.Editor
	ApplyButton            *widget.Clickable
	ReasoningButtons       map[string]*widget.Clickable
	LowConcurrencyButtons  map[string]*widget.Clickable
	PermissionModeButtons  map[string]*widget.Clickable
	ReasoningChoices       []string
	LowConcurrencyChoices  []string
	PermissionModeChoices  []string
	SelectedReasoning      string
	SelectedLowConcurrency string
	SelectedPermissionMode string
	Enabled                bool
	Updating               bool
	Chrome                 Chrome
	OnSetModel             func(provider, model string)
	OnSetReasoning         func(level string)
	OnSetLowConcurrency    func(val string)
	OnSetPermissionMode    func(mode string)
}

func (c *Component) LayoutRuntime(gtx layout.Context, input RuntimePanelInput) layout.Dimensions {
	chrome := input.Chrome
	enabled := input.Enabled
	for enabled {
		if _, ok := input.ProviderEditor.Update(gtx); !ok {
			break
		}
	}
	for enabled {
		if _, ok := input.ModelEditor.Update(gtx); !ok {
			break
		}
	}
	status := "Changes apply to future turns"
	if input.Updating {
		status = "Updating runtime…"
	} else if !enabled {
		status = "Runtime controls are read-only while the session is busy"
	}
	provider := strings.TrimSpace(input.ProviderEditor.Text())
	model := strings.TrimSpace(input.ModelEditor.Text())

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return panelTitle(gtx, chrome, "Model & Reasoning")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Editor(gtx, "Provider", input.ProviderEditor, enabled)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Editor(gtx, "Model", input.ModelEditor, enabled)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}, func(gtx layout.Context) layout.Dimensions {
				return chrome.PrimaryButton(gtx, input.ApplyButton, "Apply model", enabled && provider != "" && model != "", func() {
					if input.OnSetModel != nil {
						input.OnSetModel(provider, model)
					}
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, "Reasoning", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutChoiceGrid(gtx, choiceGridInput{
				Values: input.ReasoningChoices, Selected: input.SelectedReasoning, Buttons: input.ReasoningButtons,
				Enabled: enabled, Chrome: chrome, OnSelect: input.OnSetReasoning,
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, "Low concurrency", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutChoiceGrid(gtx, choiceGridInput{
				Values: input.LowConcurrencyChoices, Selected: input.SelectedLowConcurrency, Buttons: input.LowConcurrencyButtons,
				Enabled: enabled, Chrome: chrome, OnSelect: input.OnSetLowConcurrency,
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, "Permission mode", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			mode := input.SelectedPermissionMode
			if mode == "" {
				mode = "ask"
			}
			return c.layoutChoiceGrid(gtx, choiceGridInput{
				Values: input.PermissionModeChoices, Selected: mode, Buttons: input.PermissionModeButtons,
				Enabled: enabled, Chrome: chrome, OnSelect: input.OnSetPermissionMode,
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, status, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		}),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// choiceGridInput groups the state for a grid of mutually exclusive choices.
// The widget map is owned by the caller so selection state survives re-layout.
type choiceGridInput struct {
	Values   []string
	Selected string
	Buttons  map[string]*widget.Clickable
	Enabled  bool
	Chrome   Chrome
	OnSelect func(string)
}

func (c *Component) layoutChoiceGrid(gtx layout.Context, in choiceGridInput) layout.Dimensions {
	chrome := in.Chrome
	children := make([]layout.FlexChild, 0, (len(in.Values)+1)/2)
	for index := 0; index < len(in.Values); index += 2 {
		first := in.Values[index]
		second := ""
		if index+1 < len(in.Values) {
			second = in.Values[index+1]
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 3, Bottom: 3, Left: 3, Right: 3}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return c.layoutChoiceButton(gtx, first, first == in.Selected, in)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if second == "" {
							return layout.Dimensions{}
						}
						return c.layoutChoiceButton(gtx, second, second == in.Selected, in)
					}),
				)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutChoiceButton(gtx layout.Context, value string, selected bool, in choiceGridInput) layout.Dimensions {
	button := in.Buttons[value]
	if button == nil {
		button = new(widget.Clickable)
		in.Buttons[value] = button
	}
	if in.Enabled && button.Clicked(gtx) && in.OnSelect != nil {
		in.OnSelect(value)
	}
	if !in.Enabled {
		gtx = gtx.Disabled()
	}
	chrome := in.Chrome
	background := chrome.Colors.Surface
	foreground := chrome.Colors.OnSurface
	border := chrome.Colors.OutlineVariant
	borderWidth := unit.Dp(1)
	if selected {
		background = chrome.Colors.PrimaryContainer
		foreground = chrome.Colors.OnPrimaryContainer
		border = chrome.Colors.Primary
		borderWidth = unit.Dp(2)
	} else if in.Enabled && button.Hovered() {
		background = chrome.Colors.SurfaceContainerHighest
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, background, border, int(borderWidth), func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, value, uikit.TextLabelSmall, font.Medium, foreground, 1)
			})
		})
	})
}
