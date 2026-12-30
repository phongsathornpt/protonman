package updateservice

import "time"

// State represents the high-level OTA update lifecycle phase.
type State string

const (
	StateIdle        State = "idle"
	StateChecking    State = "checking"
	StateUpToDate    State = "up-to-date"
	StateAvailable   State = "available"
	StateDownloading State = "downloading"
	StateVerifying   State = "verifying"
	StateReady       State = "ready"
	StateApplying    State = "applying"
	StateError       State = "error"
)

// InstallKind classifies how the running Desktop executable is installed.
type InstallKind string

const (
	InstallMacOSApp    InstallKind = "macos-app"
	InstallDualBinary  InstallKind = "dual-binary"
	InstallDevBuild    InstallKind = "dev-build"
	InstallReadOnlyDMG InstallKind = "read-only-dmg"
	InstallTransloc    InstallKind = "translocated"
	InstallNonWritable InstallKind = "non-writable"
	InstallUnsupported InstallKind = "unsupported-platform"
)

// Channel controls whether prerelease tags are considered during update checks.
type Channel string

const (
	ChannelStable     Channel = "stable"
	ChannelPrerelease Channel = "prerelease"
)

// NormalizeChannel returns a valid Channel value, defaulting to ChannelStable.
func NormalizeChannel(raw string) Channel {
	if raw == string(ChannelPrerelease) {
		return ChannelPrerelease
	}
	return ChannelStable
}

// Preferences holds persisted desktop update settings.
type Preferences struct {
	AutoCheck      bool      `json:"autoCheck"`
	AutoDownload   bool      `json:"autoDownload"`
	Channel        Channel   `json:"channel"`
	SkippedVersion string    `json:"skippedVersion,omitempty"`
	LastCheckedAt  time.Time `json:"lastCheckedAt,omitempty"`
	LastETag       string    `json:"lastETag,omitempty"`
}

// DefaultPreferences returns the default desktop update preferences.
func DefaultPreferences() Preferences {
	return Preferences{
		AutoCheck:    true,
		AutoDownload: false,
		Channel:      ChannelStable,
	}
}

// PreferencesStore abstracts persistence for update preferences.
type PreferencesStore interface {
	LoadPreferences() Preferences
	SavePreferences(Preferences) error
}

// ReleaseInfo describes a verified candidate release available for download.
type ReleaseInfo struct {
	Tag         string    `json:"tag"`
	Version     string    `json:"version"`
	Channel     Channel   `json:"channel"`
	Notes       string    `json:"notes,omitempty"`
	AssetName   string    `json:"assetName"`
	AssetURL    string    `json:"assetUrl"`
	AssetSize   int64     `json:"assetSize,omitempty"`
	SHA256      string    `json:"sha256,omitempty"`
	KeyID       string    `json:"keyId,omitempty"`
	HTMLURL     string    `json:"htmlUrl,omitempty"`
	PublishedAt time.Time `json:"publishedAt,omitempty"`
}

// PostUpdateNotice reports the outcome of a recent helper swap on next launch.
type PostUpdateNotice struct {
	Kind     string `json:"kind"` // "updated" | "rolled_back" | "failed"
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
	Message  string `json:"message,omitempty"`
}

// Target describes the resolved installation location and update eligibility.
type Target struct {
	Kind                   InstallKind
	Executable             string
	AppBundlePath          string // set when Kind == InstallMacOSApp
	BinDir                 string // parent dir containing protonman-desktop + libexec/protonman
	GOOS                   string
	GOARCH                 string
	CanCheck               bool
	CanUpdate              bool
	ExternalBinaryOverride bool
	Reason                 string
	InstallHint            string
}

// Snapshot is an immutable view of update state exposed to controller and UI.
type Snapshot struct {
	State                  State
	CurrentVersion         string
	InstallKind            InstallKind
	CanCheck               bool
	CanUpdate              bool
	SigningConfigured      bool
	ExternalBinaryOverride bool
	UnsupportedReason      string
	InstallHint            string
	Available              *ReleaseInfo
	BytesWritten           int64
	BytesTotal             int64
	ProgressPercent        int
	Error                  string
	LastCheckedAt          time.Time
	Notice                 *PostUpdateNotice
	Preferences            Preferences
	DisabledByEnv          bool
	StagedPath             string
}

// HasBadge reports whether the Settings navigation should show an update dot.
func (s Snapshot) HasBadge() bool {
	return s.State == StateAvailable || s.State == StateReady
}
