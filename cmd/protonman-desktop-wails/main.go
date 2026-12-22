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

	wailsdesktop "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	sshout "github.com/phongsathornpt/protonman/internal/adapter/out/ssh"
	terminaladapter "github.com/phongsathornpt/protonman/internal/adapter/out/terminal"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
	"github.com/phongsathornpt/protonman/internal/base/envconfig"
	"github.com/phongsathornpt/protonman/internal/base/runtimepolicy"
)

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

	integrations := app.NewMCPIntegrations(config.NewUserMCPIntegrationsStore(""))
	preferences := app.NewDesktopPreferences(config.NewUserDesktopPreferencesStore(""))
	projectSettings := app.NewProjectSettings(config.NewUserDesktopProjectSettingsStore(""))
	sshConnections := app.NewSSHConnections(config.NewUserSSHConnectionsStore(""), sshout.NewConnector())
	defer sshConnections.Close()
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
	if err := wailsdesktop.Run(context.Background(), integrations, preferences, projectSettings, sshConnections, terminals); err != nil {
		log.Fatal(err)
	}
}
