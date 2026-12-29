//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

func buildUpdatesView(snap controller.Snapshot, ui uiViewSnapshot, now time.Time) model.UpdatesView {
	us := snap.Updates
	state := string(us.State)
	if state == "" {
		state = string(updateservice.StateIdle)
	}
	channel := string(us.Preferences.Channel)
	if channel == "" {
		channel = string(updateservice.ChannelStable)
	}
	lastChecked := ""
	if !us.LastCheckedAt.IsZero() {
		lastChecked = relativeActivity(us.LastCheckedAt, now)
	}
	view := model.UpdatesView{
		State:                  state,
		CurrentVersion:         model.NonEmpty(us.CurrentVersion, "dev"),
		InstallKind:            string(us.InstallKind),
		InstallLabel:           installKindLabel(us.InstallKind),
		CanCheck:               us.CanCheck,
		CanUpdate:              us.CanUpdate,
		SigningConfigured:      us.SigningConfigured,
		ExternalBinaryOverride: us.ExternalBinaryOverride,
		UnsupportedReason:      us.UnsupportedReason,
		InstallHint:            us.InstallHint,
		AutoCheck:              us.Preferences.AutoCheck,
		AutoDownload:           us.Preferences.AutoDownload,
		Channel:                channel,
		SkippedVersion:         us.Preferences.SkippedVersion,
		LastCheckedText:        lastChecked,
		BytesWritten:           us.BytesWritten,
		BytesTotal:             us.BytesTotal,
		ProgressPercent:        us.ProgressPercent,
		ProgressText:           formatUpdateProgress(us.BytesWritten, us.BytesTotal, us.ProgressPercent),
		Error:                  us.Error,
		DisabledByEnv:          us.DisabledByEnv,
		HasBadge:               us.HasBadge(),
		ConfirmStopBusy:        ui.confirmUpdateBusy,
		BusySessions:           ui.updateBusySessions,
		BusyTerminals:          ui.updateBusyTerminals,
	}
	if us.Available != nil {
		view.HasAvailable = true
		view.AvailableTag = us.Available.Tag
		view.AvailableVersion = us.Available.Version
		view.AvailableNotes = us.Available.Notes
		view.AvailableHTMLURL = us.Available.HTMLURL
		view.AvailableSize = model.FormatBytes(us.Available.AssetSize)
		if us.Available.AssetSize <= 0 {
			view.AvailableSize = ""
		}
	}
	if us.Notice != nil {
		view.NoticeKind = us.Notice.Kind
		view.NoticeVersion = us.Notice.Version
		view.NoticeMessage = us.Notice.Message
	}
	return view
}

func installKindLabel(kind updateservice.InstallKind) string {
	switch kind {
	case updateservice.InstallMacOSApp:
		return "App Bundle"
	case updateservice.InstallDualBinary:
		return "CLI Bundle"
	case updateservice.InstallDevBuild:
		return "Dev Build"
	case updateservice.InstallReadOnlyDMG:
		return "Disk Image"
	case updateservice.InstallTransloc:
		return "Translocated"
	case updateservice.InstallNonWritable:
		return "Read-only"
	case updateservice.InstallUnsupported:
		return "Unsupported"
	default:
		return "Unknown"
	}
}

func formatUpdateProgress(written, total int64, pct int) string {
	if total > 0 {
		return fmt.Sprintf("%s / %s (%d%%)", model.FormatBytes(written), model.FormatBytes(total), pct)
	}
	if written > 0 {
		return model.FormatBytes(written)
	}
	return ""
}

func parseBusyUpdateError(err error) (sessions, terminals int, ok bool) {
	if err == nil {
		return 0, 0, false
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "busy:") {
		return 0, 0, false
	}
	_, err2 := fmt.Sscanf(msg, "busy:%d:%d", &sessions, &terminals)
	return sessions, terminals, err2 == nil
}
