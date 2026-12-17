//go:build desktop || desktop_gio

package settings

import (
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// AuthMethodItem is one advertised ACP authentication method.
type AuthMethodItem struct {
	ID          string
	Name        string
	Type        string
	Description string
}

func (m AuthMethodItem) terminal() bool {
	return strings.EqualFold(strings.TrimSpace(m.Type), "terminal")
}

// AuthAccountItem is one display-only account reported by auth/status.
type AuthAccountItem struct {
	Label        string
	Description  string
	Name         string
	Email        string
	Organization string
	Active       bool
	HasActive    bool
}

// AuthenticationInput drives the Authentication settings page.
type AuthenticationInput struct {
	State           string
	StatusSupported bool
	LogoutSupported bool
	Busy            bool
	Progress        string
	Error           string
	Methods         []AuthMethodItem
	Accounts        []AuthAccountItem
	Chrome          Chrome
	OnAuthenticate  func(string)
	OnLogout        func()
	OnRefresh       func()
}

// LayoutAuthentication renders authentication status, reported accounts, and
// the sign-in methods advertised during ACP initialize.
func (c *Component) LayoutAuthentication(gtx layout.Context, input AuthenticationInput) layout.Dimensions {
	chrome := input.Chrome
	state := normalizeAuthenticationState(input.State)
	stateLabel, stateTitle, stateDescription, badgeBG, badgeFG := authenticationPresentation(state, input.StatusSupported, chrome)
	enabled := !input.Busy

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsSectionLabel(gtx, chrome, "AUTHENTICATION STATUS")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutAuthenticationStatusCard(gtx, input, state, stateLabel, stateTitle, stateDescription, badgeBG, badgeFG, enabled)
			})
		}),
	}

	if len(input.Accounts) > 0 {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsSectionLabel(gtx, chrome, "ACCOUNTS")
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutAuthenticationAccountsCard(gtx, chrome, input.Accounts)
				})
			}),
		)
	}

	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsSectionLabel(gtx, chrome, "SIGN-IN METHODS")
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutAuthenticationMethodsCard(gtx, input, state, enabled)
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutAuthenticationStatusCard(
	gtx layout.Context,
	input AuthenticationInput,
	state, stateLabel, stateTitle, stateDescription string,
	badgeBG, badgeFG color.NRGBA,
	enabled bool,
) layout.Dimensions {
	chrome := input.Chrome
	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsBadge(gtx, chrome, stateLabel, badgeBG, badgeFG)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, stateTitle, uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, stateDescription, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					actions := make([]layout.FlexChild, 0, 2)
					actions = append(actions, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, &c.authRefreshButton, "Refresh", input.StatusSupported && enabled, 32, settingsActionSecondary, input.OnRefresh)
					}))
					if input.LogoutSupported && state == "authenticated" {
						actions = append(actions, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &c.authLogoutButton, "Sign out", enabled, 32, settingsActionDanger, input.OnLogout)
							})
						}))
					}
					return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, actions...)
					})
				}),
			)
		}),
	}
	if input.Busy {
		progress := strings.TrimSpace(input.Progress)
		if progress == "" {
			progress = "Working…"
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconBolt, 12, chrome.Colors.Primary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, progress, uikit.TextLabelSmall, font.Medium, chrome.Colors.Primary, 2)
						})
					}),
				)
			})
		}))
	}
	if errorText := strings.TrimSpace(input.Error); errorText != "" {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsInlineWarning(gtx, chrome, errorText)
			})
		}))
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 16, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

func (c *Component) layoutAuthenticationAccountsCard(gtx layout.Context, chrome Chrome, accounts []AuthAccountItem) layout.Dimensions {
	rows := make([]layout.FlexChild, 0, len(accounts)*2)
	for index, account := range accounts {
		account := account
		if index > 0 {
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 10}.Layout(gtx, chrome.Divider)
			}))
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutAuthenticationAccountRow(gtx, chrome, account)
		}))
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

func (c *Component) layoutAuthenticationAccountRow(gtx layout.Context, chrome Chrome, account AuthAccountItem) layout.Dimensions {
	label := strings.TrimSpace(account.Label)
	if label == "" {
		label = strings.TrimSpace(account.Name)
	}
	if label == "" {
		label = "Account"
	}
	header := make([]layout.FlexChild, 0, 2)
	header = append(header, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return chrome.Label(gtx, label, uikit.TextLabelLarge, font.SemiBold, chrome.Colors.OnSurface, 1)
	}))
	if account.HasActive && account.Active {
		header = append(header, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsBadge(gtx, chrome, "Active", chrome.Colors.SuccessContainer, chrome.Colors.OnSuccessContainer)
			})
		}))
	}
	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, header...)
		}),
	}
	if description := strings.TrimSpace(account.Description); description != "" {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, description, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			})
		}))
	}
	details := make([]string, 0, 3)
	if name := strings.TrimSpace(account.Name); name != "" && name != label {
		details = append(details, name)
	}
	if email := strings.TrimSpace(account.Email); email != "" {
		details = append(details, email)
	}
	if organization := strings.TrimSpace(account.Organization); organization != "" {
		details = append(details, organization)
	}
	if len(details) > 0 {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, strings.Join(details, " · "), uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (c *Component) layoutAuthenticationMethodsCard(gtx layout.Context, input AuthenticationInput, state string, enabled bool) layout.Dimensions {
	chrome := input.Chrome
	methods := make([]AuthMethodItem, 0, len(input.Methods))
	for _, method := range input.Methods {
		if strings.TrimSpace(method.ID) != "" {
			methods = append(methods, method)
		}
	}
	if len(methods) == 0 {
		message := "This agent did not advertise any authentication methods."
		if state == "unauthenticated" {
			message = "Sign-in is required, but this agent did not advertise any authentication methods."
		}
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, message, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
			})
		})
	}
	rows := make([]layout.FlexChild, 0, len(methods)*2)
	for index, method := range methods {
		method := method
		if index > 0 {
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 10}.Layout(gtx, chrome.Divider)
			}))
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutAuthenticationMethodRow(gtx, chrome, method, state, enabled, input.OnAuthenticate)
		}))
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

func (c *Component) layoutAuthenticationMethodRow(gtx layout.Context, chrome Chrome, method AuthMethodItem, state string, enabled bool, onAuthenticate func(string)) layout.Dimensions {
	name := strings.TrimSpace(method.Name)
	if name == "" {
		name = strings.TrimSpace(method.ID)
	}
	header := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, name, uikit.TextLabelLarge, font.SemiBold, chrome.Colors.OnSurface, 1)
		}),
	}
	if method.terminal() {
		header = append(header, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsBadge(gtx, chrome, "Terminal", chrome.Colors.PrimaryContainer, chrome.Colors.OnPrimaryContainer)
			})
		}))
	}
	info := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, header...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				description := strings.TrimSpace(method.Description)
				if description == "" && method.terminal() {
					description = "Opens the configured agent in a terminal window for interactive sign-in."
				}
				if description == "" {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, description, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
				})
			}),
		)
	}
	buttonLabel := "Sign in"
	if !enabled {
		buttonLabel = "Signing in…"
	}
	variant := settingsActionSecondary
	if state == "unauthenticated" {
		variant = settingsActionPrimary
	}
	methodID := method.ID
	button := c.AuthMethodButton(methodID)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, info),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, button, buttonLabel, enabled, 32, variant, func() {
					if onAuthenticate != nil {
						onAuthenticate(methodID)
					}
				})
			})
		}),
	)
}

func normalizeAuthenticationState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "authenticated", "unauthenticated", "not_required", "unknown":
		return strings.ToLower(strings.TrimSpace(state))
	default:
		return ""
	}
}

func authenticationPresentation(state string, statusSupported bool, chrome Chrome) (label, title, description string, badgeBG, badgeFG color.NRGBA) {
	switch state {
	case "authenticated":
		return "Active", "Signed in",
			"Credentials are configured for this agent. New sessions can start without signing in again.",
			chrome.Colors.SuccessContainer, chrome.Colors.OnSuccessContainer
	case "unauthenticated":
		return "Action needed", "Sign in required",
			"The agent needs authentication before it can start new sessions. Choose an available sign-in method below.",
			chrome.Colors.WarningContainer, chrome.Colors.OnWarningContainer
	case "not_required":
		return "Ready", "No sign-in required",
			"This agent does not require authentication for new sessions.",
			uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant
	case "unknown":
		return "Unknown", "Status unknown",
			"The agent could not determine its current authentication state.",
			uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant
	default:
		if !statusSupported {
			return "Unsupported", "Status unavailable",
				"This agent does not advertise the ACP auth/status capability.",
				uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant
		}
		return "Checking", "Status pending",
			"The agent has not reported its authentication status yet. Refresh to query it again.",
			uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant
	}
}
