//go:build desktop || desktop_gio

package inspector

import (
	"fmt"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type Skill struct {
	Name, Scope, Description string
	Active                   bool
	Resources                []string
}

type SkillsInput struct {
	SessionID string
	Revision  uint64
	Count     int
	Skills    []Skill
	Load      func() []Skill
	Chrome    Chrome
	OnToggle  func(sessionID, skillName string)
}

type cachedSkillCard struct {
	name          string
	scopeUpper    string
	description   string
	resourcesText string
	active        bool
	searchName    string
	searchDesc    string
	button        *widget.Clickable
}

type skillsViewCache struct {
	valid       bool
	sessionID   string
	revision    uint64
	count       int
	activeCount int
	activeLabel string
	cards       []cachedSkillCard

	filterText string
	filtered   []cachedSkillCard
}

// LayoutSkills owns filtering and toggle widgets for the inspector skills tab.
func (c *Component) LayoutSkills(gtx layout.Context, input SkillsInput) layout.Dimensions {
	chrome := input.Chrome
	total, activeLabel, filtered := c.cachedSkillsView(input)
	header := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Agent Skills", uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 2)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
					return chrome.Inset(gtx, layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, activeLabel, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					})
				})
			}),
		)
	})
	searchBox := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return chrome.Inset(gtx, layout.Inset{Top: 8, Bottom: 6}, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(28)
			return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerHighest, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
				return chrome.Inset(gtx, layout.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
					c.skillSearch.SingleLine = true
					c.skillSearch.MaxLen = 128
					ed := material.Editor(chrome.Material, &c.skillSearch, "Filter skills…")
					ed.TextSize, ed.Color, ed.HintColor = uikit.TextLabelSmall, chrome.Colors.OnSurface, chrome.Colors.OnSurfaceVariant
					return ed.Layout(gtx)
				})
			})
		})
	})
	if total == 0 {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			header,
			searchBox,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.skillEmpty(gtx, "No agent skills discovered. Add skills to ~/.protonman/skills/ or .protonman/skills/ in your workspace.", chrome, 3)
			}),
		)
	}
	if len(filtered) == 0 {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			header,
			searchBox,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.skillEmpty(gtx, "No skills match the current filter.", chrome, 2)
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		header,
		searchBox,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.skillsList.Layout(gtx, len(filtered), func(gtx layout.Context, index int) layout.Dimensions {
				return c.layoutSkillCard(gtx, input, filtered[index])
			})
		}),
	)
}

func (c *Component) cachedSkillsView(input SkillsInput) (int, string, []cachedSkillCard) {
	count := input.Count
	if count == 0 && input.Load == nil {
		count = len(input.Skills)
	}
	cache := &c.skillsCache
	dataMatched := cache.valid &&
		cache.sessionID == input.SessionID &&
		cache.revision == input.Revision &&
		cache.count == count &&
		(input.Load != nil || cache.revision != 0 || count == 0)

	if !dataMatched {
		if cache.sessionID != input.SessionID {
			c.skillsList.Position = layout.Position{}
		}
		skills := input.Skills
		if input.Load != nil {
			skills = input.Load()
			count = len(skills)
		}
		if c.skillButtons == nil {
			c.skillButtons = make(map[string]*widget.Clickable, len(skills))
		}
		cards := cache.cards[:0]
		active := 0
		for _, skill := range skills {
			if skill.Active {
				active++
			}
			button := c.skillButtons[skill.Name]
			if button == nil {
				button = new(widget.Clickable)
				c.skillButtons[skill.Name] = button
			}
			description := strings.TrimSpace(skill.Description)
			if description == "" {
				description = "No description provided."
			}
			resourcesText := ""
			if len(skill.Resources) > 0 {
				resourcesText = fmt.Sprintf("%d bundled resources", len(skill.Resources))
			}
			cards = append(cards, cachedSkillCard{
				name:          skill.Name,
				scopeUpper:    strings.ToUpper(skill.Scope),
				description:   description,
				resourcesText: resourcesText,
				active:        skill.Active,
				searchName:    strings.ToLower(skill.Name),
				searchDesc:    strings.ToLower(skill.Description),
				button:        button,
			})
		}
		cache.valid = true
		cache.sessionID = input.SessionID
		cache.revision = input.Revision
		cache.count = count
		cache.activeCount = active
		cache.activeLabel = fmt.Sprintf("%d/%d active", active, count)
		cache.cards = cards
		cache.filterText = ""
		cache.filtered = nil
	}

	filter := strings.ToLower(strings.TrimSpace(c.skillSearch.Text()))
	if filter == "" {
		cache.filterText = ""
		return cache.count, cache.activeLabel, cache.cards
	}
	if !dataMatched || cache.filterText != filter || cache.filtered == nil {
		filtered := cache.filtered[:0]
		for _, card := range cache.cards {
			if strings.Contains(card.searchName, filter) || strings.Contains(card.searchDesc, filter) {
				filtered = append(filtered, card)
			}
		}
		cache.filterText = filter
		cache.filtered = filtered
	}
	return cache.count, cache.activeLabel, cache.filtered
}

func (c *Component) skillEmpty(gtx layout.Context, text string, chrome Chrome, lines int) layout.Dimensions {
	return chrome.Inset(gtx, layout.Inset{Top: 8}, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerLowest, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, text, uikit.TextTitleSmall, font.Normal, chrome.Colors.OnSurfaceVariant, lines)
			})
		})
	})
}

func (c *Component) layoutSkillCard(gtx layout.Context, input SkillsInput, card cachedSkillCard) layout.Dimensions {
	if card.button.Clicked(gtx) && input.OnToggle != nil {
		input.OnToggle(input.SessionID, card.name)
	}
	toggleLabel, toggleBg, toggleFg := "Enable", input.Chrome.Colors.SurfaceContainerHigh, input.Chrome.Colors.OnSurfaceVariant
	if card.active {
		toggleLabel, toggleBg, toggleFg = "Active", input.Chrome.Colors.PrimaryContainer, input.Chrome.Colors.OnPrimaryContainer
	}
	chrome := input.Chrome
	return chrome.Inset(gtx, layout.Inset{Top: 3, Bottom: 3}, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLowest, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Inset(gtx, layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, card.name, uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Inset(gtx, layout.Inset{Left: 6}, func(gtx layout.Context) layout.Dimensions {
									return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
										return chrome.Inset(gtx, layout.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, card.scopeUpper, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										})
									})
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return card.button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.RoundedSurface(gtx, uikit.ShapeSmall, toggleBg, func(gtx layout.Context) layout.Dimensions {
										return chrome.Inset(gtx, layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, toggleLabel, uikit.TextLabelSmall, font.SemiBold, toggleFg, 1)
										})
									})
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Inset(gtx, layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, card.description, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if card.resourcesText == "" {
							return layout.Dimensions{}
						}
						return chrome.Inset(gtx, layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, card.resourcesText, uikit.TextLabelSmall, font.Normal, chrome.Colors.Outline, 1)
						})
					}),
				)
			})
		})
	})
}
