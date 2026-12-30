package updateservice

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/releasever"
)

const (
	desktopBinaryName = "protonman-desktop"
	runtimeBinaryName = "protonman"
	macOSAppName      = "Protonman.app"
	releaseRepository = "phongsathornpt/protonman"
	releasesPageURL   = "https://github.com/" + releaseRepository + "/releases"
	installCmdHint    = "curl -fsSL https://github.com/" + releaseRepository + "/releases/latest/download/install.sh | sh -s -- --desktop"
)

type targetProbe struct {
	evalSymlinks func(string) (string, error)
	stat         func(string) (os.FileInfo, error)
	isWritable   func(string) bool
}

func defaultTargetProbe() targetProbe {
	return targetProbe{
		evalSymlinks: filepath.EvalSymlinks,
		stat:         os.Stat,
		isWritable:   dirWritable,
	}
}

func dirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".protonman-write-check-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

func isSupportedPlatform(goos, goarch string) bool {
	switch goos + "/" + goarch {
	case "darwin/arm64", "linux/amd64":
		return true
	default:
		return false
	}
}

// DetectCurrentTarget inspects the running executable and build version.
func DetectCurrentTarget(version string) Target {
	exe, _ := os.Executable()
	return detectTarget(exe, version, os.Getenv("PROTONMAN_BINARY"), runtime.GOOS, runtime.GOARCH, defaultTargetProbe())
}

func detectTarget(executable, version, binaryOverride, goos, goarch string, probe targetProbe) Target {
	t := Target{
		Executable:             strings.TrimSpace(executable),
		GOOS:                   goos,
		GOARCH:                 goarch,
		CanCheck:               true,
		ExternalBinaryOverride: strings.TrimSpace(binaryOverride) != "",
	}
	if !isSupportedPlatform(goos, goarch) {
		t.Kind = InstallUnsupported
		t.CanCheck = false
		t.Reason = fmt.Sprintf("In-app updates are not yet supported on %s/%s.", goos, goarch)
		t.InstallHint = releasesPageURL
		return t
	}
	if !releasever.IsRelease(version) {
		t.Kind = InstallDevBuild
		t.Reason = "Development builds are not updated automatically."
		t.InstallHint = releasesPageURL
		return t
	}
	if t.Executable == "" {
		t.Kind = InstallNonWritable
		t.Reason = "Unable to locate the running Protonman executable."
		t.InstallHint = installCmdHint
		return t
	}
	resolved := t.Executable
	if probe.evalSymlinks != nil {
		if r, err := probe.evalSymlinks(resolved); err == nil && r != "" {
			resolved = r
		}
	}
	t.Executable = resolved

	if goos == "darwin" {
		if strings.Contains(resolved, "/AppTranslocation/") {
			t.Kind = InstallTransloc
			t.Reason = "Protonman.app is running from a temporary macOS translocation folder."
			t.InstallHint = "Move Protonman.app into /Applications and reopen it to enable in-app updates."
			return t
		}
		if strings.HasPrefix(resolved, "/Volumes/") {
			t.Kind = InstallReadOnlyDMG
			t.Reason = "Protonman.app is running from a mounted disk image."
			t.InstallHint = "Drag Protonman.app into /Applications and reopen it to enable in-app updates."
			return t
		}
		if appDir, ok := macOSAppBundleForExecutable(resolved); ok {
			t.AppBundlePath = appDir
			t.BinDir = filepath.Dir(appDir)
			bundledCLI := filepath.Join(appDir, "Contents", "MacOS", "libexec", runtimeBinaryName)
			if probe.stat != nil {
				if info, err := probe.stat(bundledCLI); err != nil || info.IsDir() {
					t.Kind = InstallNonWritable
					t.Reason = "Bundled libexec/protonman runtime is missing inside Protonman.app."
					t.InstallHint = releasesPageURL
					return t
				}
			}
			if probe.isWritable != nil && !probe.isWritable(t.BinDir) {
				t.Kind = InstallNonWritable
				t.Reason = fmt.Sprintf("%s is not writable by the current user.", t.BinDir)
				t.InstallHint = "Download the latest DMG from GitHub Releases or move Protonman.app to a writable Applications folder."
				return t
			}
			t.Kind = InstallMacOSApp
			t.CanUpdate = true
			return t
		}
	}

	// Dual-binary layout: <binDir>/protonman-desktop + <binDir>/libexec/protonman.
	binDir := filepath.Dir(resolved)
	t.BinDir = binDir
	libexecDir := filepath.Join(binDir, "libexec")
	bundledCLI := filepath.Join(libexecDir, runtimeBinaryName)
	if probe.stat != nil {
		if info, err := probe.stat(bundledCLI); err != nil || info.IsDir() {
			t.Kind = InstallNonWritable
			t.Reason = "Bundled libexec/protonman runtime was not found beside protonman-desktop."
			t.InstallHint = installCmdHint
			return t
		}
	}
	if probe.isWritable != nil && (!probe.isWritable(binDir) || !probe.isWritable(libexecDir)) {
		t.Kind = InstallNonWritable
		t.Reason = fmt.Sprintf("%s is not writable by the current user.", binDir)
		t.InstallHint = installCmdHint
		return t
	}
	t.Kind = InstallDualBinary
	t.CanUpdate = true
	return t
}

func macOSAppBundleForExecutable(exe string) (string, bool) {
	clean := filepath.Clean(exe)
	dir := filepath.Dir(clean)
	if filepath.Base(dir) != "MacOS" {
		return "", false
	}
	contents := filepath.Dir(dir)
	if filepath.Base(contents) != "Contents" {
		return "", false
	}
	appDir := filepath.Dir(contents)
	if !strings.HasSuffix(appDir, ".app") {
		return "", false
	}
	return appDir, true
}

func expectedAssetName(kind InstallKind, tag, goos, goarch string) (string, error) {
	plain := releasever.Plain(tag)
	if !isSupportedPlatform(goos, goarch) {
		return "", fmt.Errorf("unsupported platform %s/%s", goos, goarch)
	}
	switch kind {
	case InstallMacOSApp:
		return fmt.Sprintf("protonman-desktop_%s_%s_%s.app.tar.gz", plain, goos, goarch), nil
	default:
		return fmt.Sprintf("protonman-desktop_%s_%s_%s.tar.gz", plain, goos, goarch), nil
	}
}
