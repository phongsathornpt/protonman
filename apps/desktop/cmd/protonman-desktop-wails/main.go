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

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	sshout "github.com/phongsathornpt/protonman/apps/desktop/internal/ssh"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/subagentmcp"
	terminaladapter "github.com/phongsathornpt/protonman/apps/desktop/internal/terminal"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	wailsdesktop "github.com/phongsathornpt/protonman/apps/desktop/internal/wails"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const desktopWailsUsage = "usage: protonman-desktop [--subagent-mcp] [--version] [--help]"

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
	case "--subagent-mcp":
		if err := subagentmcp.RunStdio(context.Background(), os.Stdin, os.Stdout, os.Getenv); err != nil {
			fmt.Fprintf(os.Stderr, "protonman-desktop --subagent-mcp: %v\n", err)
			os.Exit(1)
		}
		return true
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
	if err := wailsdesktop.Run(context.Background(), integrations, preferences, projectSettings, sshConnections, terminals); err != nil {
		log.Fatal(err)
	}
}
