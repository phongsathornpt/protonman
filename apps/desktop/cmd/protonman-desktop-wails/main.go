//go:build desktop_wails

package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	sshout "github.com/phongsathornpt/protonman/apps/desktop/internal/ssh"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	terminaladapter "github.com/phongsathornpt/protonman/apps/desktop/internal/terminal"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	wailsdesktop "github.com/phongsathornpt/protonman/apps/desktop/internal/wails"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type updatePrefsAdapter struct {
	prefs *preferences.DesktopPreferences
}

func (a updatePrefsAdapter) LoadPreferences() updateservice.Preferences {
	if a.prefs == nil {
		return updateservice.DefaultPreferences()
	}
	_, _ = a.prefs.Load(context.Background())
	raw := a.prefs.Snapshot().Updates
	out := updateservice.DefaultPreferences()
	if raw.AutoCheck != nil {
		out.AutoCheck = *raw.AutoCheck
	}
	out.AutoDownload = raw.AutoDownload
	out.Channel = updateservice.NormalizeChannel(raw.Channel)
	out.SkippedVersion = raw.SkippedVersion
	out.LastETag = raw.LastETag
	if raw.LastCheckedAt != "" {
		if ts, err := time.Parse(time.RFC3339, raw.LastCheckedAt); err == nil {
			out.LastCheckedAt = ts
		}
	}
	return out
}

func (a updatePrefsAdapter) SavePreferences(p updateservice.Preferences) error {
	if a.prefs == nil {
		return nil
	}
	autoCheck := p.AutoCheck
	lastChecked := ""
	if !p.LastCheckedAt.IsZero() {
		lastChecked = p.LastCheckedAt.UTC().Format(time.RFC3339)
	}
	return a.prefs.SetUpdates(context.Background(), preferences.DesktopUpdatesPreferences{
		AutoCheck:      &autoCheck,
		AutoDownload:   p.AutoDownload,
		Channel:        string(updateservice.NormalizeChannel(string(p.Channel))),
		SkippedVersion: p.SkippedVersion,
		LastCheckedAt:  lastChecked,
		LastETag:       p.LastETag,
	})
}

const desktopWailsUsage = "usage: protonman-desktop [--version] [--help]"

func maybeStartPProf() {
	addr := envconfig.Value(envconfig.Pprof)
	if addr == "" {
		return
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") && !strings.HasPrefix(addr, "localhost:") && !strings.HasPrefix(addr, "[::1]:") {
		log.Printf("ignoring PROTONMAN_PPROF=%q: only loopback addresses are accepted", addr)
		return
	}
	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Printf("pprof endpoint: %v", err)
		}
	}()
}

func handleDesktopCLI(args []string, stdout io.Writer) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "--version", "-version":
		fmt.Fprintf(stdout, "%s Desktop %s\n", buildinfo.Name, buildinfo.Version())
		return true
	case "-h", "--help":
		fmt.Fprintln(stdout, desktopWailsUsage)
		return true
	default:
		return false
	}
}

func main() {
	updateservice.MaybeRunHelper()
	if handleDesktopCLI(os.Args[1:], os.Stdout) {
		return
	}
	// Memory-first P0 tuning: 48 MiB heap limit keeps Go resident footprint low
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(48 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	maybeStartPProf()

	integrations := userstores.NewMCPIntegrations(userstores.NewUserMCPIntegrationsStore(""))
	preferences := preferences.NewDesktopPreferences(preferences.NewUserDesktopPreferencesStore(""))
	projectSettings := userstores.NewProjectSettings(userstores.NewUserProjectSettingsStore(""))
	sshConnections := sshservice.NewSSHConnections(sshservice.NewUserSSHConnectionsStore(""), sshout.NewConnector())
	defer sshConnections.Close()
	terminals := terminalservice.NewTerminals(terminaladapter.NewPTYFactory(), terminalservice.TerminalPolicy{
		MaxInstances:    runtimepolicy.TerminalMaxInstances,
		DefaultCols:     runtimepolicy.TerminalDefaultCols,
		DefaultRows:     runtimepolicy.TerminalDefaultRows,
		MinCols:         runtimepolicy.TerminalMinCols,
		MinRows:         runtimepolicy.TerminalMinRows,
		MaxCols:         runtimepolicy.TerminalMaxCols,
		MaxRows:         runtimepolicy.TerminalMaxRows,
		ScrollbackLines: runtimepolicy.TerminalScrollbackLines,
		ReadBufferBytes: runtimepolicy.TerminalReadBufferBytes,
	})
	updates := updateservice.New(updateservice.Options{
		CurrentVersion: buildinfo.Version(),
		Store:          updatePrefsAdapter{prefs: preferences},
	})
	defer updates.Close()
	if err := wailsdesktop.Run(context.Background(), integrations, preferences, projectSettings, sshConnections, updates, terminals); err != nil {
		log.Fatal(err)
	}
}
