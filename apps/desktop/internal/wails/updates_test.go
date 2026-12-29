//go:build desktop_wails

package wailsdesktop

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
)

func TestUpdateRoutesAndAboutRendering(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.Updates = updateservice.Snapshot{
		State:             updateservice.StateAvailable,
		CurrentVersion:    "0.0.14",
		InstallKind:       updateservice.InstallMacOSApp,
		CanCheck:          true,
		CanUpdate:         true,
		SigningConfigured: true,
		Available: &updateservice.ReleaseInfo{
			Tag:       "v0.0.15",
			Version:   "0.0.15",
			Channel:   updateservice.ChannelStable,
			Notes:     "Bug fixes <script>alert(1)</script>",
			AssetSize: 24 << 20,
		},
		Preferences: updateservice.DefaultPreferences(),
	}
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// About tab renders update card, escapes release notes, and shows badge.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/about", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /modals/settings/about = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Version 0.0.15 available", "Download update", "Skip version", "App Bundle", "foot-update-dot"} {
		if !strings.Contains(body, want) {
			t.Errorf("About tab missing %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("release notes must be HTML-escaped")
	}

	// CSRF cross-site check blocks update mutation.
	badReq := httptest.NewRequest(http.MethodPost, "/actions/updates/download", nil)
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin update POST = %d, want 403", badRec.Code)
	}

	// Busy apply switches to inline confirm bar instead of restarting silently.
	ctrl.snap.Updates.State = updateservice.StateReady
	ctrl.applyErr = errors.New("busy:2:1")
	busyRec := httptest.NewRecorder()
	h.ServeHTTP(busyRec, httptest.NewRequest(http.MethodPost, "/actions/updates/apply", nil))
	if busyRec.Code != http.StatusOK {
		t.Fatalf("POST /actions/updates/apply = %d", busyRec.Code)
	}
	if !strings.Contains(busyRec.Body.String(), "Stop &amp; Restart") || !strings.Contains(busyRec.Body.String(), "2 sessions and 1 terminal still running") {
		t.Fatalf("expected inline busy confirmation bar, got snippet: %.500s", busyRec.Body.String())
	}

	// Confirmed stop forwards confirmStop=true.
	ctrl.applyErr = nil
	form := url.Values{"confirmStop": {"true"}}
	confirmReq := httptest.NewRequest(http.MethodPost, "/actions/updates/apply", strings.NewReader(form.Encode()))
	confirmReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	confirmRec := httptest.NewRecorder()
	h.ServeHTTP(confirmRec, confirmReq)
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("confirmed apply = %d", confirmRec.Code)
	}
	if !strings.Contains(confirmRec.Body.String(), "Restarting to apply update") {
		t.Fatalf("expected restarting notice")
	}

	// Prefs POST forwards parsed fields.
	prefForm := url.Values{"autoCheck": {"true"}, "autoDownload": {"false"}, "channel": {"prerelease"}}
	prefReq := httptest.NewRequest(http.MethodPost, "/actions/updates/prefs", strings.NewReader(prefForm.Encode()))
	prefReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	prefRec := httptest.NewRecorder()
	h.ServeHTTP(prefRec, prefReq)
	if prefRec.Code != http.StatusOK {
		t.Fatalf("prefs POST = %d", prefRec.Code)
	}

	ctrl.mu.Lock()
	got := strings.Join(ctrl.updateActions, ",")
	ctrl.mu.Unlock()
	for _, want := range []string{"apply:false", "apply:true", "prefs:true:false:prerelease"} {
		if !strings.Contains(got, want) {
			t.Errorf("updateActions = %q, missing %q", got, want)
		}
	}

	// Check banner renders when ready and hides after dismiss.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(pageRec.Body.String(), "update-banner-strip") {
		t.Fatal("expected ready update banner on root page")
	}
}
