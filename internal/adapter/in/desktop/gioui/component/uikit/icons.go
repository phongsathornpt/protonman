//go:build desktop || desktop_gio

package uikit

// Icon identifies a glyph rendered by the host's icon painter.
//
// Components request icons by name so they never carry icon path data or a
// dependency on the shell's icon table. The host maps an Icon onto its own
// drawing implementation; an unmapped icon must fall back to something neutral
// rather than failing the frame.
type Icon string

// The icon vocabulary used across the desktop frontend.
const (
	IconSidebar      Icon = "sidebar"
	IconInspector    Icon = "inspector"
	IconSend         Icon = "send"
	IconStop         Icon = "stop"
	IconBrandLogo    Icon = "brand-logo"
	IconSearch       Icon = "search"
	IconFilter       Icon = "filter"
	IconImage        Icon = "image"
	IconClose        Icon = "close"
	IconChevronDown  Icon = "chevron-down"
	IconChevronLeft  Icon = "chevron-left"
	IconChevronRight Icon = "chevron-right"
	IconChevronUp    Icon = "chevron-up"
	IconMaximize     Icon = "maximize"
	IconRestore      Icon = "restore"
	IconKebab        Icon = "kebab"
	IconStar         Icon = "star"
	IconSettings     Icon = "settings"
	IconCompose      Icon = "compose"
	IconEdit         Icon = "edit"
	IconFolder       Icon = "folder"
	IconArchive      Icon = "archive"
	IconDiscord      Icon = "discord"
	IconTerminal     Icon = "terminal"
	IconCheck        Icon = "check"
	IconCopy         Icon = "copy"
	IconTrash        Icon = "trash"
	IconPlus         Icon = "plus"
	IconInfo         Icon = "info"
	IconQuestion     Icon = "question"
	IconBolt         Icon = "bolt"
	IconWarning      Icon = "warning"
	IconEye          Icon = "eye"
	IconEyeOff       Icon = "eye-off"
	IconMinimize     Icon = "minimize"
	IconHome         Icon = "home"
	IconClock        Icon = "clock"
	IconServer       Icon = "server"
	IconFolderOpen   Icon = "folder-open"
	IconFolderPlus   Icon = "folder-plus"
	IconLock         Icon = "lock"
	IconSliders      Icon = "sliders"
)
