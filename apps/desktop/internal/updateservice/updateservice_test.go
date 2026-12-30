package updateservice

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/shared/releasecheck"
	"github.com/phongsathornpt/protonman/packages/shared/safehttp"
)

type memPrefStore struct {
	prefs Preferences
}

func (m *memPrefStore) LoadPreferences() Preferences { return m.prefs }
func (m *memPrefStore) SavePreferences(p Preferences) error {
	m.prefs = p
	return nil
}

func newTestKeyring(t *testing.T) ([]releasecheck.TrustedKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return []releasecheck.TrustedKey{{ID: "test-key", PublicKey: pub}}, priv
}

type tarEntry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

func buildTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if tf == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseTrustedKeysBase64AndJSON(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal([]map[string]string{
		{"id": "2026-main", "key": base64.StdEncoding.EncodeToString(pub)},
	})
	keys, err := parseTrustedKeys(string(raw))
	if err != nil || len(keys) != 1 || keys[0].ID != "2026-main" {
		t.Fatalf("raw JSON parse failed: (%v, %v)", keys, err)
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	keys, err = parseTrustedKeys(b64)
	if err != nil || len(keys) != 1 || keys[0].ID != "2026-main" {
		t.Fatalf("base64 JSON parse failed: (%v, %v)", keys, err)
	}
}

func TestDetectTargetClassifications(t *testing.T) {
	fileExists := func(string) (os.FileInfo, error) { return os.Stat(os.Args[0]) }
	writable := func(string) bool { return true }
	readOnly := func(string) bool { return false }
	noSymlink := func(p string) (string, error) { return p, nil }

	cases := []struct {
		name     string
		exe      string
		version  string
		override string
		goos     string
		goarch   string
		probe    targetProbe
		wantKind InstallKind
		wantUpd  bool
		wantChk  bool
	}{
		{
			name:     "unsupported windows",
			exe:      `C:\Protonman\protonman-desktop.exe`,
			version:  "0.0.14",
			goos:     "windows",
			goarch:   "amd64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallUnsupported,
		},
		{
			name:     "dev build",
			exe:      "/Applications/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "dev",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallDevBuild,
			wantChk:  true,
		},
		{
			name:     "dirty git describe build",
			exe:      "/Applications/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "0.0.14-3-gabcdef1-dirty",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallDevBuild,
			wantChk:  true,
		},
		{
			name:     "macos translocated",
			exe:      "/private/var/folders/xx/T/AppTranslocation/123/d/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "0.0.14",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallTransloc,
			wantChk:  true,
		},
		{
			name:     "macos dmg mount",
			exe:      "/Volumes/Protonman/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "0.0.14",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallReadOnlyDMG,
			wantChk:  true,
		},
		{
			name:     "macos app writable",
			exe:      "/Applications/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "0.0.14",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallMacOSApp,
			wantChk:  true,
			wantUpd:  true,
		},
		{
			name:     "macos app non-writable",
			exe:      "/Applications/Protonman.app/Contents/MacOS/protonman-desktop",
			version:  "0.0.14",
			goos:     "darwin",
			goarch:   "arm64",
			probe:    targetProbe{noSymlink, fileExists, readOnly},
			wantKind: InstallNonWritable,
			wantChk:  true,
		},
		{
			name:     "linux dual-binary writable with override",
			exe:      "/home/u/.local/bin/protonman-desktop",
			version:  "0.0.14",
			override: "/custom/protonman",
			goos:     "linux",
			goarch:   "amd64",
			probe:    targetProbe{noSymlink, fileExists, writable},
			wantKind: InstallDualBinary,
			wantChk:  true,
			wantUpd:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectTarget(tc.exe, tc.version, tc.override, tc.goos, tc.goarch, tc.probe)
			if got.Kind != tc.wantKind || got.CanUpdate != tc.wantUpd || got.CanCheck != tc.wantChk {
				t.Fatalf("got (kind=%s upd=%t chk=%t), want (kind=%s upd=%t chk=%t)",
					got.Kind, got.CanUpdate, got.CanCheck, tc.wantKind, tc.wantUpd, tc.wantChk)
			}
			if (tc.override != "") != got.ExternalBinaryOverride {
				t.Fatalf("ExternalBinaryOverride = %t, want %t", got.ExternalBinaryOverride, tc.override != "")
			}
		})
	}
}

func TestExtractTarGzSecurityGuards(t *testing.T) {
	badCases := []struct {
		name    string
		entries []tarEntry
		wantErr string
	}{
		{
			name:    "zip slip parent traversal",
			entries: []tarEntry{{name: "../evil", body: "x"}},
			wantErr: "escapes root",
		},
		{
			name:    "backslash traversal",
			entries: []tarEntry{{name: `foo\..\..\evil`, body: "x"}},
			wantErr: "escapes root",
		},
		{
			name:    "absolute symlink",
			entries: []tarEntry{{name: "Protonman.app/link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}},
			wantErr: "absolute target",
		},
		{
			name:    "escaping relative symlink",
			entries: []tarEntry{{name: "Protonman.app/link", typeflag: tar.TypeSymlink, linkname: "../../outside"}},
			wantErr: "escapes root",
		},
		{
			name:    "appledouble metadata",
			entries: []tarEntry{{name: "Protonman.app/._Info.plist", body: "junk"}},
			wantErr: "AppleDouble",
		},
		{
			name:    "unsupported fifo entry",
			entries: []tarEntry{{name: "pipe", typeflag: tar.TypeFifo}},
			wantErr: "unsupported entry type",
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "bad.tar.gz")
			if err := os.WriteFile(archive, buildTarGz(t, tc.entries), 0o600); err != nil {
				t.Fatal(err)
			}
			err := extractTarGz(archive, filepath.Join(dir, "out"), extractOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateDualBinaryLayout(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "libexec"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "protonman-desktop"), []byte("gui"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "libexec", "protonman"), []byte("cli"), 0o755)

	if err := validateDualBinaryLayout(dir, "darwin"); err != nil {
		t.Fatalf("darwin layout unexpected error: %v", err)
	}
	if err := validateDualBinaryLayout(dir, "linux"); err == nil {
		t.Fatal("linux layout should require .desktop and .svg")
	}
	_ = os.WriteFile(filepath.Join(dir, "dev.protonman.desktop"), []byte("[Desktop Entry]\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "dev.protonman.desktop.svg"), []byte("<svg/>"), 0o644)
	if err := validateDualBinaryLayout(dir, "linux"); err != nil {
		t.Fatalf("complete linux layout unexpected error: %v", err)
	}
	// Optional sibling libghostty-vt.so is allowed on Linux only (not darwin, not inside libexec/).
	ghosttyPath := filepath.Join(dir, linuxGhosttyLibName)
	_ = os.WriteFile(ghosttyPath, []byte("so-bytes"), 0o644)
	if err := validateDualBinaryLayout(dir, "linux"); err != nil {
		t.Fatalf("linux layout with sibling libghostty-vt.so rejected: %v", err)
	}
	if err := validateDualBinaryLayout(dir, "darwin"); err == nil {
		t.Fatal("darwin dual-binary layout must reject libghostty-vt.so")
	}
	_ = os.Remove(ghosttyPath)
	_ = os.Symlink("/etc/passwd", ghosttyPath)
	if err := validateDualBinaryLayout(dir, "linux"); err == nil {
		t.Fatal("symlink libghostty-vt.so must be rejected")
	}
	_ = os.Remove(ghosttyPath)
	_ = os.WriteFile(filepath.Join(dir, "libexec", linuxGhosttyLibName), []byte("bad"), 0o644)
	if err := validateDualBinaryLayout(dir, "linux"); err == nil {
		t.Fatal("libghostty-vt.so inside libexec/ must be rejected")
	}
}

func TestSwapDualBinaryGhosttyInstallAndRollback(t *testing.T) {
	targetDir := t.TempDir()
	stagedDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(targetDir, "libexec"), 0o755)
	_ = os.MkdirAll(filepath.Join(stagedDir, "libexec"), 0o755)
	_ = os.WriteFile(filepath.Join(targetDir, desktopBinaryName), []byte("old-gui"), 0o755)
	_ = os.WriteFile(filepath.Join(targetDir, "libexec", runtimeBinaryName), []byte("old-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(stagedDir, desktopBinaryName), []byte("new-gui"), 0o755)
	_ = os.WriteFile(filepath.Join(stagedDir, "libexec", runtimeBinaryName), []byte("new-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(stagedDir, linuxGhosttyLibName), []byte("new-so"), 0o644)

	params := helperParams{
		Kind:       InstallDualBinary,
		TargetPath: targetDir,
		StagedPath: stagedDir,
		Version:    "1.0.0",
		GOOS:       "linux",
	}
	// Rollback when post-swap probe fails must remove newly introduced libghostty-vt.so and restore old binaries.
	calls := 0
	failSecondProbe := helperDeps{
		rename: os.Rename,
		probePair: func(_ context.Context, _, _, _ string) error {
			calls++
			if calls == 2 {
				return errors.New("probe boom")
			}
			return nil
		},
	}
	rolledBack, err := swapDualBinary(params, failSecondProbe, &helperLogger{})
	if err == nil || !rolledBack {
		t.Fatalf("expected rollback on post-swap probe failure, got rolledBack=%v err=%v", rolledBack, err)
	}
	if _, statErr := os.Stat(filepath.Join(targetDir, linuxGhosttyLibName)); !os.IsNotExist(statErr) {
		t.Fatalf("expected newly staged libghostty-vt.so to be removed on rollback, statErr=%v", statErr)
	}
	if got, _ := os.ReadFile(filepath.Join(targetDir, desktopBinaryName)); string(got) != "old-gui" {
		t.Fatalf("desktop binary = %q, want old-gui", got)
	}

	// Successful Wails -> MyGo swap installs sibling libghostty-vt.so.
	okDeps := helperDeps{
		rename:    os.Rename,
		probePair: func(_ context.Context, _, _, _ string) error { return nil },
	}
	rolledBack, err = swapDualBinary(params, okDeps, &helperLogger{})
	if err != nil || rolledBack {
		t.Fatalf("unexpected swap error: rolledBack=%v err=%v", rolledBack, err)
	}
	if got, _ := os.ReadFile(filepath.Join(targetDir, linuxGhosttyLibName)); string(got) != "new-so" {
		t.Fatalf("libghostty-vt.so = %q, want new-so", got)
	}
}

func TestValidateAppBundleLayout(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Protonman.app")
	_ = os.MkdirAll(filepath.Join(app, "Contents", "MacOS", "libexec"), 0o755)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>protonman-desktop</string>
</dict></plist>`
	_ = os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644)
	_ = os.WriteFile(filepath.Join(app, "Contents", "MacOS", "protonman-desktop"), []byte("gui"), 0o755)
	_ = os.WriteFile(filepath.Join(app, "Contents", "MacOS", "libexec", "protonman"), []byte("cli"), 0o755)
	if err := validateAppBundleLayout(app); err != nil {
		t.Fatalf("valid app bundle rejected: %v", err)
	}
	_ = os.Remove(filepath.Join(app, "Contents", "MacOS", "libexec", "protonman"))
	if err := validateAppBundleLayout(app); err == nil {
		t.Fatal("app bundle missing libexec/protonman must fail")
	}
}

func TestReleaseClientCheckFailClosedAndETag(t *testing.T) {
	keyring, priv := newTestKeyring(t)
	archiveBytes := buildTarGz(t, []tarEntry{
		{name: "protonman-desktop", body: "gui", mode: 0o755},
		{name: "libexec/protonman", body: "cli", mode: 0o755},
		{name: "dev.protonman.desktop", body: "[Desktop Entry]\n", mode: 0o644},
		{name: "dev.protonman.desktop.svg", body: "<svg/>", mode: 0o644},
	})
	sum := sha256.Sum256(archiveBytes)
	assetName := "protonman-desktop_0.0.15_linux_amd64.tar.gz"
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)
	sig := releasecheck.FormatSignature("test-key", ed25519.Sign(priv, []byte(checksums)))
	serveSig := true
	rateLimit := false

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/phongsathornpt/protonman/releases/latest":
			if rateLimit {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if r.Header.Get("If-None-Match") == `"etag-1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"etag-1"`)
			_ = json.NewEncoder(w).Encode(ghRelease{
				TagName: "v0.0.15",
				Body:    "Release notes",
				HTMLURL: srv.URL + "/phongsathornpt/protonman/releases/tag/v0.0.15",
				Assets: []ghAsset{
					{Name: assetName, Size: int64(len(archiveBytes)), BrowserDownloadURL: srv.URL + "/phongsathornpt/protonman/releases/download/v0.0.15/" + assetName},
					{Name: "checksums.txt", Size: int64(len(checksums)), BrowserDownloadURL: srv.URL + "/phongsathornpt/protonman/releases/download/v0.0.15/checksums.txt"},
					{Name: "checksums.txt.sig", Size: int64(len(sig)), BrowserDownloadURL: srv.URL + "/phongsathornpt/protonman/releases/download/v0.0.15/checksums.txt.sig"},
				},
			})
		case "/phongsathornpt/protonman/releases/latest":
			w.Header().Set("Location", srv.URL+"/phongsathornpt/protonman/releases/tag/v0.0.15")
			w.WriteHeader(http.StatusFound)
		case "/phongsathornpt/protonman/releases/download/v0.0.15/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case "/phongsathornpt/protonman/releases/download/v0.0.15/checksums.txt.sig":
			if !serveSig {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(sig))
		case "/phongsathornpt/protonman/releases/download/v0.0.15/" + assetName:
			_, _ = w.Write(archiveBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origin, _ := safehttp.ParseOrigin(srv.URL)
	target := Target{Kind: InstallDualBinary, GOOS: "linux", GOARCH: "amd64", CanCheck: true, CanUpdate: true}
	mkClient := func(keys []releasecheck.TrustedKey) *releaseClient {
		return &releaseClient{
			repository: releaseRepository,
			apiBase:    srv.URL,
			webBase:    srv.URL,
			httpClient: srv.Client(),
			policy:     safehttp.Policy{AllowedOrigins: []safehttp.Origin{origin}, AllowedSchemes: []string{"http"}, AllowLocalhost: true},
			keyring:    keys,
		}
	}

	// Empty keyring fails closed.
	if _, err := mkClient(nil).check(t.Context(), "0.0.14", ChannelStable, target, ""); !errors.Is(err, releasecheck.ErrNoTrustedKeys) {
		t.Fatalf("empty keyring check err = %v, want ErrNoTrustedKeys", err)
	}
	// Missing signature fails closed.
	serveSig = false
	if _, err := mkClient(keyring).check(t.Context(), "0.0.14", ChannelStable, target, ""); err == nil || !strings.Contains(err.Error(), "checksums.txt.sig") {
		t.Fatalf("missing sig err = %v", err)
	}
	serveSig = true

	// Happy check + ETag 304.
	c := mkClient(keyring)
	out, err := c.check(t.Context(), "0.0.14", ChannelStable, target, "")
	if err != nil || out.Release == nil || out.Release.Version != "0.0.15" || out.ETag != `"etag-1"` {
		t.Fatalf("check failed: (%+v, %v)", out, err)
	}
	out304, err := c.check(t.Context(), "0.0.14", ChannelStable, target, out.ETag)
	if err != nil || !out304.NotMod {
		t.Fatalf("expected 304 not modified, got (%+v, %v)", out304, err)
	}

	// Rate-limit fallback to redirect resolution still verifies signature.
	rateLimit = true
	outRedir, err := c.check(t.Context(), "0.0.14", ChannelStable, target, "")
	if err != nil || outRedir.Release == nil || outRedir.Release.Version != "0.0.15" {
		t.Fatalf("rate-limit fallback failed: (%+v, %v)", outRedir, err)
	}

	// Downgrade / equal version reports up to date.
	rateLimit = false
	outSame, err := c.check(t.Context(), "0.0.15", ChannelStable, target, "")
	if err != nil || !outSame.UpToDate || outSame.Release != nil {
		t.Fatalf("same version should be up-to-date: (%+v, %v)", outSame, err)
	}

	// Download enforces SHA-256 verification.
	dest := filepath.Join(t.TempDir(), assetName)
	if err := c.downloadAsset(t.Context(), out.Release.AssetURL, dest, 1<<20, strings.Repeat("0", 64), int64(len(archiveBytes)), nil); err == nil {
		t.Fatal("expected SHA-256 mismatch failure")
	}
	if err := c.downloadAsset(t.Context(), out.Release.AssetURL, dest, 1<<20, out.Release.SHA256, int64(len(archiveBytes)), nil); err != nil {
		t.Fatalf("valid download failed: %v", err)
	}
}

func TestDualBinarySwapAndRollback(t *testing.T) {
	setup := func(t *testing.T) (targetDir, stagedDir, marker string) {
		t.Helper()
		root := t.TempDir()
		targetDir = filepath.Join(root, "bin")
		stagedDir = filepath.Join(root, "staged")
		marker = filepath.Join(root, "last-applied.json")
		_ = os.MkdirAll(filepath.Join(targetDir, "libexec"), 0o755)
		_ = os.MkdirAll(filepath.Join(stagedDir, "libexec"), 0o755)
		_ = os.WriteFile(filepath.Join(targetDir, "protonman-desktop"), []byte("old-gui"), 0o755)
		_ = os.WriteFile(filepath.Join(targetDir, "libexec", "protonman"), []byte("old-cli"), 0o755)
		_ = os.WriteFile(filepath.Join(stagedDir, "protonman-desktop"), []byte("new-gui"), 0o755)
		_ = os.WriteFile(filepath.Join(stagedDir, "libexec", "protonman"), []byte("new-cli"), 0o755)
		return targetDir, stagedDir, marker
	}

	t.Run("success", func(t *testing.T) {
		targetDir, stagedDir, marker := setup(t)
		var launched bool
		code := runHelperSwap(helperParams{
			Kind:       InstallDualBinary,
			TargetPath: targetDir,
			StagedPath: stagedDir,
			Version:    "0.0.15",
			Previous:   "0.0.14",
			MarkerPath: marker,
			GOOS:       "linux",
		}, helperDeps{
			launch:    func(InstallKind, string) error { launched = true; return nil },
			probePair: func(context.Context, string, string, string) error { return nil },
			rename:    os.Rename,
		})
		if code != 0 || !launched {
			t.Fatalf("code=%d launched=%t", code, launched)
		}
		gotGUI, _ := os.ReadFile(filepath.Join(targetDir, "protonman-desktop"))
		gotCLI, _ := os.ReadFile(filepath.Join(targetDir, "libexec", "protonman"))
		if string(gotGUI) != "new-gui" || string(gotCLI) != "new-cli" {
			t.Fatalf("unexpected binaries after swap: gui=%q cli=%q", gotGUI, gotCLI)
		}
		raw, _ := os.ReadFile(marker)
		if !strings.Contains(string(raw), `"updated"`) {
			t.Fatalf("unexpected marker: %s", raw)
		}
	})

	t.Run("rollback on second rename failure", func(t *testing.T) {
		targetDir, stagedDir, marker := setup(t)
		calls := 0
		code := runHelperSwap(helperParams{
			Kind:       InstallDualBinary,
			TargetPath: targetDir,
			StagedPath: stagedDir,
			Version:    "0.0.15",
			Previous:   "0.0.14",
			MarkerPath: marker,
			GOOS:       "linux",
		}, helperDeps{
			launch:    func(InstallKind, string) error { return nil },
			probePair: func(context.Context, string, string, string) error { return nil },
			rename: func(src, dst string) error {
				calls++
				if calls == 2 {
					return errors.New("simulated rename error")
				}
				return os.Rename(src, dst)
			},
		})
		if code != 13 {
			t.Fatalf("code = %d, want 13", code)
		}
		gotGUI, _ := os.ReadFile(filepath.Join(targetDir, "protonman-desktop"))
		gotCLI, _ := os.ReadFile(filepath.Join(targetDir, "libexec", "protonman"))
		if string(gotGUI) != "old-gui" || string(gotCLI) != "old-cli" {
			t.Fatalf("rollback failed: gui=%q cli=%q", gotGUI, gotCLI)
		}
		raw, _ := os.ReadFile(marker)
		if !strings.Contains(string(raw), `"rolled_back"`) {
			t.Fatalf("expected rolled_back marker, got %s", raw)
		}
	})

	t.Run("rollback on post-swap probe failure", func(t *testing.T) {
		targetDir, stagedDir, marker := setup(t)
		probes := 0
		code := runHelperSwap(helperParams{
			Kind:       InstallDualBinary,
			TargetPath: targetDir,
			StagedPath: stagedDir,
			Version:    "0.0.15",
			Previous:   "0.0.14",
			MarkerPath: marker,
		}, helperDeps{
			launch: func(InstallKind, string) error { return nil },
			probePair: func(context.Context, string, string, string) error {
				probes++
				if probes == 2 {
					return errors.New("bad version")
				}
				return nil
			},
			rename: os.Rename,
		})
		if code != 13 {
			t.Fatalf("code = %d, want 13", code)
		}
		gotCLI, _ := os.ReadFile(filepath.Join(targetDir, "libexec", "protonman"))
		if string(gotCLI) != "old-cli" {
			t.Fatalf("expected old-cli restored, got %q", gotCLI)
		}
	})

	t.Run("parent timeout aborts untouched", func(t *testing.T) {
		targetDir, stagedDir, marker := setup(t)
		code := runHelperSwap(helperParams{
			Kind:       InstallDualBinary,
			TargetPath: targetDir,
			StagedPath: stagedDir,
			ParentPID:  99999,
			Version:    "0.0.15",
			Previous:   "0.0.14",
			MarkerPath: marker,
		}, helperDeps{
			waitParent: func(int, time.Duration) error { return errors.New("still alive") },
			rename:     os.Rename,
		})
		if code != 17 {
			t.Fatalf("code = %d, want 17", code)
		}
		gotGUI, _ := os.ReadFile(filepath.Join(targetDir, "protonman-desktop"))
		if string(gotGUI) != "old-gui" {
			t.Fatalf("target should remain untouched, got %q", gotGUI)
		}
	})
}

func TestServicePostUpdateNoticeAndSkip(t *testing.T) {
	updatesDir := t.TempDir()
	marker := filepath.Join(updatesDir, "last-applied.json")
	_ = os.WriteFile(marker, []byte(`{"kind":"updated","version":"0.0.15","previous":"0.0.14","message":"Updated"}`), 0o600)

	store := &memPrefStore{prefs: DefaultPreferences()}
	svc := New(Options{
		CurrentVersion: "0.0.15",
		Target:         &Target{Kind: InstallDualBinary, GOOS: "linux", GOARCH: "amd64", CanCheck: true, CanUpdate: true},
		UpdatesDir:     updatesDir,
		LogsDir:        t.TempDir(),
		Store:          store,
		DisabledByEnv:  true,
	})
	snap := svc.Snapshot()
	if snap.Notice == nil || snap.Notice.Kind != "updated" {
		t.Fatalf("expected updated notice, got %+v", snap.Notice)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("marker should be consumed on startup")
	}
	svc.DismissNotice()
	if svc.Snapshot().Notice != nil {
		t.Fatal("notice should clear after dismiss")
	}

	// Mismatched version marker downgrades to failed.
	_ = os.WriteFile(marker, []byte(`{"kind":"updated","version":"0.0.16","previous":"0.0.14"}`), 0o600)
	svc2 := New(Options{
		CurrentVersion: "0.0.15",
		Target:         &Target{Kind: InstallDualBinary, GOOS: "linux", GOARCH: "amd64", CanCheck: true, CanUpdate: true},
		UpdatesDir:     updatesDir,
		LogsDir:        t.TempDir(),
		Store:          store,
		DisabledByEnv:  true,
	})
	if svc2.Snapshot().Notice == nil || svc2.Snapshot().Notice.Kind != "failed" {
		t.Fatalf("mismatched marker should report failed, got %+v", svc2.Snapshot().Notice)
	}

	// Apply failure returns to StateReady.
	svc.mu.Lock()
	svc.state = StateReady
	svc.available = &ReleaseInfo{Version: "0.0.16"}
	svc.stagedPath = updatesDir
	svc.spawnHelperFn = func(helperParams, string) error { return errors.New("spawn denied") }
	svc.mu.Unlock()
	if err := svc.Apply(); err == nil {
		t.Fatal("expected Apply error")
	}
	if svc.Snapshot().State != StateReady {
		t.Fatalf("state after failed apply = %s, want ready", svc.Snapshot().State)
	}

	// SkipVersion persists and clears available state.
	if err := svc.SkipVersion("v0.0.16"); err != nil {
		t.Fatal(err)
	}
	if store.prefs.SkippedVersion != "0.0.16" || svc.Snapshot().State != StateUpToDate {
		t.Fatalf("skip failed: prefs=%+v state=%s", store.prefs, svc.Snapshot().State)
	}
}
