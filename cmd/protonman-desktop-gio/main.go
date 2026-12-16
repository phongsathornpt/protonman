//go:build desktop || desktop_gio

package main

import (
	"context"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"runtime/debug"
	"strings"

	desktopgio "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/app"
)

// maybeStartPProf serves a loopback heap profile endpoint when
// PROTONMAN_PPROF is set to a loopback address (e.g. 127.0.0.1:6060).
// Memory investigations need in-process profiles; the guard refuses
// non-loopback binds so the endpoint can never be exposed remotely.
func maybeStartPProf() {
	addr := strings.TrimSpace(os.Getenv("PROTONMAN_PPROF"))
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

func main() {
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
	go func() {
		if err := desktopgio.Run(context.Background(), integrations, preferences); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	desktopgio.Main()
}
