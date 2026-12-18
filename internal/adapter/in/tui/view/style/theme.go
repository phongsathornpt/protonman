package style

import (
	"charm.land/lipgloss/v2"
)

const (
	GlyphPrompt      = UnicodePrompt
	GlyphMark        = UnicodeMark
	GlyphTool        = UnicodeTool
	GlyphSep         = " · "
	GlyphToolSuccess = UnicodeToolSuccess
	GlyphToolError   = UnicodeToolError
	GlyphToolDenied  = UnicodeToolDenied
	GlyphWeb         = UnicodeWeb
	GlyphRead        = UnicodeRead
	GlyphDir         = UnicodeDir
	GlyphSearch      = UnicodeSearch
	GlyphExec        = UnicodeExec
	GlyphEdit        = UnicodeEdit
	GlyphSkill       = UnicodeSkill
	GlyphAgent       = UnicodeAgent
	GlyphGeneric     = UnicodeGeneric
	GlyphTodoPending = UnicodeTodoPending
	GlyphTodoActive  = UnicodeTodoActive
	// GlyphBrand is the compact Protonman terminal mark.
	GlyphBrand = UnicodeBrand
)

// MeasureProse caps prose line length so long model output stays readable on
// ultra-wide terminals. Fenced code, tables, and tool output keep the full
// available width because their alignment carries meaning.
const MeasureProse = 100

// Styles consume semantic color tokens from semantic.go. Keep component
// styling here and palette decisions in palette.go so changing the product
// palette does not require touching renderers.
var (
	BrandStyle     = lipgloss.NewStyle().Bold(true).Foreground(AccentAssistant)
	BrandMarkStyle = lipgloss.NewStyle().Foreground(AccentAssistant)
	// BrandLogoLineStyles matches the four-line header mark gradient in the Phase 1 reference.
	BrandLogoLineStyles = [4]lipgloss.Style{
		lipgloss.NewStyle().Bold(true).Foreground(DefaultDarkPalette.Brand),
		lipgloss.NewStyle().Bold(true).Foreground(DefaultDarkPalette.BrandAccent),
		lipgloss.NewStyle().Bold(true).Foreground(DefaultDarkPalette.BrandHover),
		lipgloss.NewStyle().Bold(true).Foreground(DefaultDarkPalette.BrandStrong),
	}
	UserStyle               = lipgloss.NewStyle().Foreground(AccentUser)
	AssistantStyle          = lipgloss.NewStyle().Foreground(ColorTextPrimary)
	ToolStyle               = lipgloss.NewStyle().Foreground(AccentTool)
	SystemStyle             = lipgloss.NewStyle().Foreground(AccentSystem)
	MutedStyle              = lipgloss.NewStyle().Foreground(ColorTextMuted)
	InfoStyle               = lipgloss.NewStyle().Foreground(AccentInfo)
	WarningStyle            = lipgloss.NewStyle().Foreground(WarningColor)
	SuccessStyle            = lipgloss.NewStyle().Foreground(AccentSuccess)
	ErrorStyle              = lipgloss.NewStyle().Foreground(AccentError)
	PlanStyle               = lipgloss.NewStyle().Foreground(AccentPlan)
	CommandStyle            = lipgloss.NewStyle().Foreground(CommandColor)
	FocusStyle              = lipgloss.NewStyle().Foreground(ColorFocus)
	SelectionStyle          = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)
	ActivityStyle           = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)
	PaneTitleStyle          = lipgloss.NewStyle().Bold(true).Foreground(ColorTextPrimary)
	TodoPendingStyle        = lipgloss.NewStyle().Foreground(ColorTextMuted)
	TodoActiveStyle         = lipgloss.NewStyle().Foreground(ColorFocus)
	TodoCompletedStyle      = lipgloss.NewStyle().Foreground(ColorSuccess)
	TodoSelectedStyle       = lipgloss.NewStyle().Bold(true).Foreground(ColorTextPrimary)
	ToolTargetStyle         = lipgloss.NewStyle().Bold(true).Foreground(ColorTextSecondary)
	ToolDirStyle            = lipgloss.NewStyle().Foreground(AccentTool)
	ToolSummaryStyle        = lipgloss.NewStyle().Foreground(ColorTextMuted)
	ToolExcerptStyle        = lipgloss.NewStyle().Foreground(ColorTextMuted).Italic(true)
	ToolFoldStyle           = lipgloss.NewStyle().Italic(true).Foreground(ColorTextMuted)
	DiffAddStyle            = lipgloss.NewStyle().Foreground(AccentSuccess)
	DiffDeleteStyle         = lipgloss.NewStyle().Foreground(AccentError)
	DiffHunkStyle           = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	BodyStyle               = lipgloss.NewStyle().Foreground(ColorTextPrimary)
	MarkdownHeadingStyle    = lipgloss.NewStyle().Bold(true).Foreground(ColorPrimary)
	MarkdownCodeStyle       = lipgloss.NewStyle().Foreground(CommandColor)
	MarkdownCodeGutterStyle = lipgloss.NewStyle().Foreground(ColorTextMuted)
	MarkdownCodeHeaderStyle = lipgloss.NewStyle().Foreground(ColorTextMuted)
	SyntaxKeywordStyle      = lipgloss.NewStyle().Foreground(ColorPrimary)
	SyntaxStringStyle       = lipgloss.NewStyle().Foreground(ColorSuccess)
	SyntaxCommentStyle      = lipgloss.NewStyle().Foreground(ColorTextMuted).Italic(true)
	SyntaxNumberStyle       = lipgloss.NewStyle().Foreground(ColorWarning)
	SyntaxTypeStyle         = lipgloss.NewStyle().Foreground(ColorInfo)
	SyntaxFunctionStyle     = lipgloss.NewStyle().Foreground(ColorInfo)
	SyntaxOperatorStyle     = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	SyntaxTextStyle         = lipgloss.NewStyle().Foreground(ColorTextPrimary)
	MarkdownQuoteStyle      = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	MarkdownBulletStyle     = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	MarkdownBoldStyle       = lipgloss.NewStyle().Bold(true)
	ModalStyle              = lipgloss.NewStyle().Padding(0, 1)
	ThoughtHeaderStyle      = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	ThoughtBodyStyle        = lipgloss.NewStyle().Foreground(ColorTextMuted)
	DiffFrameStyle          = lipgloss.NewStyle().Foreground(ColorBorder)
	NavHighlightStyle       = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)

	// Composer Card styles
	ComposerBorderNormal       = lipgloss.NewStyle().Foreground(ColorBorder)
	ComposerBorderFocused      = lipgloss.NewStyle().Foreground(ColorBorderFocus)
	ComposerBorderBash         = lipgloss.NewStyle().Foreground(CommandColor)
	ComposerBorderPlan         = lipgloss.NewStyle().Foreground(AccentPlan)
	ComposerBorderWarning      = lipgloss.NewStyle().Foreground(ColorWarning)
	ComposerBorderError        = lipgloss.NewStyle().Foreground(ColorDanger)
	ComposerBadgeStyle         = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	ComposerBadgeActiveStyle   = lipgloss.NewStyle().Foreground(ColorFocus).Bold(true)
	ComposerBadgeBashStyle     = lipgloss.NewStyle().Foreground(CommandColor).Bold(true)
	ComposerBadgePlanStyle     = lipgloss.NewStyle().Foreground(AccentPlan).Bold(true)
	ComposerAttachmentPill     = lipgloss.NewStyle().Foreground(ColorTextPrimary).Background(ColorBorderSubtle).Padding(0, 1)
	ComposerAttachmentRemove   = lipgloss.NewStyle().Foreground(ColorTextMuted).Bold(true)
	ComposerKeyHintStyle       = lipgloss.NewStyle().Foreground(ColorTextMuted)
	ComposerContextMetricStyle = lipgloss.NewStyle().Foreground(ColorTextSecondary)

	// Question card styles (Antigravity-inspired flat numbered list card).
	QuestionBorderStyle   = lipgloss.NewStyle().Foreground(ColorBorder)
	QuestionHeaderStyle   = lipgloss.NewStyle().Bold(true).Foreground(AccentInfo)
	QuestionPromptStyle   = lipgloss.NewStyle().Bold(true).Foreground(ColorTextPrimary)
	QuestionSubtitleStyle = lipgloss.NewStyle().Foreground(ColorTextMuted)
	QuestionActionStyle   = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)

	// Shared settings card chrome (provider/model settings panes).
	SettingsBorderStyle     = lipgloss.NewStyle().Foreground(ColorBorder)
	SettingsHeaderStyle     = lipgloss.NewStyle().Bold(true).Foreground(ColorPrimary)
	SettingsSubtitleStyle   = lipgloss.NewStyle().Foreground(ColorTextMuted)
	SettingsLabelStyle      = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	SettingsLabelFocusStyle = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)
	SettingsActionStyle     = lipgloss.NewStyle().Bold(true).Foreground(ColorFocus)
)

// Heading scale. Type size is fixed by the terminal, so hierarchy comes from
// weight plus the text-color ladder: MarkdownHeadingStyle is the level-one
// heading, and levels two and three step down that ladder.
var (
	MarkdownH2Style     = lipgloss.NewStyle().Bold(true).Foreground(DefaultDarkPalette.BrandStrong)
	MarkdownH3Style     = lipgloss.NewStyle().Bold(true).Foreground(ColorTextMuted)
	MarkdownItalicStyle = lipgloss.NewStyle().Italic(true).Foreground(ColorTextSecondary)
)
