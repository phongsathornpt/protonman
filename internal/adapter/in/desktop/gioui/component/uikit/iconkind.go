//go:build desktop || desktop_gio

package uikit

// IconKind is the host-side drawing variant for an Icon. Components request
// icons by name; only the host knows the vector data, so the resolution table
// lives here beside the vocabulary it resolves.
type IconKind uint8

const (
	KindSidebar IconKind = iota
	KindInspector
	KindSearch
	KindFilter
	KindImage
	KindAdd
	KindSend
	KindStop
	KindClose
	KindChevronDown
	KindChevronLeft
	KindChevronRight
	KindChevronUp
	KindMaximize
	KindRestore
	KindKebab
	KindStar
	KindSettings
	KindCompose
	KindFolder
	KindArchive
	KindDiscord
	KindBrandLogo
	KindTerminal
	KindCheck
	KindCopy
	KindTrash
	KindEdit
	KindInfo
	KindQuestion
	KindBolt
	KindWarning
	KindEye
	KindEyeOff
	KindMinimize
	KindWindowMaximize
	KindWindowRestore
	KindHome
	KindClock
	KindServer
	KindFolderOpen
	KindFolderPlus
	KindLock
	KindSliders
)

// ResolveIconKind maps a component-requested icon onto its drawing variant. An
// unmapped icon falls back to the close glyph rather than failing the frame, so
// adding a name to the vocabulary can never render an empty element.
func ResolveIconKind(icon Icon) IconKind {
	if kind, ok := iconKindByName[icon]; ok {
		return kind
	}
	return KindClose
}

var iconKindByName = map[Icon]IconKind{
	IconSidebar:      KindSidebar,
	IconInspector:    KindInspector,
	IconSend:         KindSend,
	IconStop:         KindStop,
	IconBrandLogo:    KindBrandLogo,
	IconSearch:       KindSearch,
	IconFilter:       KindFilter,
	IconImage:        KindImage,
	IconClose:        KindClose,
	IconChevronDown:  KindChevronDown,
	IconChevronLeft:  KindChevronLeft,
	IconChevronRight: KindChevronRight,
	IconChevronUp:    KindChevronUp,
	IconMaximize:     KindMaximize,
	IconRestore:      KindRestore,
	IconKebab:        KindKebab,
	IconStar:         KindStar,
	IconSettings:     KindSettings,
	IconCompose:      KindCompose,
	IconFolder:       KindFolder,
	IconArchive:      KindArchive,
	IconDiscord:      KindDiscord,
	IconTerminal:     KindTerminal,
	IconCheck:        KindCheck,
	IconCopy:         KindCopy,
	IconTrash:        KindTrash,
	IconPlus:         KindAdd,
	IconEdit:         KindEdit,
	IconInfo:         KindInfo,
	IconQuestion:     KindQuestion,
	IconBolt:         KindBolt,
	IconWarning:      KindWarning,
	IconEye:          KindEye,
	IconEyeOff:       KindEyeOff,
	IconMinimize:     KindMinimize,
	IconHome:         KindHome,
	IconClock:        KindClock,
	IconServer:       KindServer,
	IconFolderOpen:   KindFolderOpen,
	IconFolderPlus:   KindFolderPlus,
	IconLock:         KindLock,
	IconSliders:      KindSliders,
}
