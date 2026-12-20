//go:build desktop || desktop_gio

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

	desktopgio "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	sshout "github.com/phongsathornpt/protonman/internal/adapter/out/ssh"
	terminaladapter "github.com/phongsathornpt/protonman/internal/adapter/out/terminal"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
	"github.com/phongsathornpt/protonman/internal/base/envconfig"
	"github.com/phongsathornpt/protonman/internal/base/runtimepolicy"
)

// maybeStartPProf serves a loopback heap profile endpoint when
// PROTONMAN_PPROF is set to a loopback address (e.g. 127.0.0.1:6060).
// Memory investigations need in-process profiles; the guard refuses
// non-loopback binds so the endpoint can never be exposed remotely.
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

const desktopCLIUsage = "usage: protonman-desktop-gio [--version] [--help]"

// handleDesktopCLI serves release smoke checks without initializing Gio or
// requiring a display. It reports whether the process should exit.
func handleDesktopCLI(args []string, stdout io.Writer) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "--version", "-version":
		fmt.Fprintf(stdout, "%s Desktop %s\n", buildinfo.Name, buildinfo.Version())
		return true
	case "-h", "--help":
		fmt.Fprintln(stdout, desktopCLIUsage)
		return true
	default:
		return false
	}
}

func main() {
	if handleDesktopCLI(os.Args[1:], os.Stdout) {
		return
	}
	// Soft heap limit: live heap at idle is ~44MB (static font faces, no
	// variable-font gvar parse), but transient startup churn (session list
	// parse, snapshot clones) inflated peak footprint past 500MB under the
	// default GC target. The limit keeps the runtime returning memory
	// instead of retaining arena headroom. Explicit GOMEMLIMIT/GOGC
	// environment values always win.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(64 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	maybeStartPProf()
	integrations := app.NewMCPIntegrations(config.NewUserMCPIntegrationsStore(""))
	preferences := app.NewDesktopPreferences(config.NewUserDesktopPreferencesStore(""))
	projectSettings := app.NewProjectSettings(config.NewUserDesktopProjectSettingsStore(""))
	sshConnections := app.NewSSHConnections(config.NewUserSSHConnectionsStore(""), sshout.NewConnector())
	terminals := app.NewTerminals(terminaladapter.NewPTYFactory(), app.TerminalPolicy{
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
	go func() {
		if err := desktopgio.Run(context.Background(), integrations, preferences, projectSettings, sshConnections, terminals); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	desktopgio.Main()
}
