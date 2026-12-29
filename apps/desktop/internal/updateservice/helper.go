package updateservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
)

const (
	envHelperMode       = "PROTONMAN_UPDATE_HELPER"
	envHelperKind       = "PROTONMAN_UPDATE_HELPER_KIND"
	envHelperTarget     = "PROTONMAN_UPDATE_HELPER_TARGET"
	envHelperStaged     = "PROTONMAN_UPDATE_HELPER_STAGED"
	envHelperPID        = "PROTONMAN_UPDATE_HELPER_PID"
	envHelperReady      = "PROTONMAN_UPDATE_HELPER_READY"
	envHelperLog        = "PROTONMAN_UPDATE_HELPER_LOG"
	envHelperVersion    = "PROTONMAN_UPDATE_HELPER_VERSION"
	envHelperPrevious   = "PROTONMAN_UPDATE_HELPER_PREVIOUS"
	envHelperMarkerPath = "PROTONMAN_UPDATE_HELPER_MARKER"
	envHelperStagingDir = "PROTONMAN_UPDATE_HELPER_STAGING_DIR"
	envHelperGOOS       = "PROTONMAN_UPDATE_HELPER_GOOS"
)

var helperEnvKeys = []string{
	envHelperMode,
	envHelperKind,
	envHelperTarget,
	envHelperStaged,
	envHelperPID,
	envHelperReady,
	envHelperLog,
	envHelperVersion,
	envHelperPrevious,
	envHelperMarkerPath,
	envHelperStagingDir,
	envHelperGOOS,
}

type helperParams struct {
	Kind       InstallKind
	TargetPath string // Protonman.app path for macos-app, binDir for dual-binary
	StagedPath string // extracted Protonman.app or extractDir containing protonman-desktop + libexec/protonman
	StagingDir string // outer staging directory to remove after swap
	ParentPID  int
	Version    string
	Previous   string
	MarkerPath string
	LogPath    string
	GOOS       string
}

type helperDeps struct {
	waitParent func(pid int, timeout time.Duration) error
	launch     func(kind InstallKind, targetPath string) error
	probePair  func(ctx context.Context, desktopBin, runtimeBin, wantPlain string) error
	codesign   func(ctx context.Context, bundlePath, originalBundle string) error
	rename     func(src, dst string) error
	now        func() time.Time
}

func defaultHelperDeps() helperDeps {
	return helperDeps{
		waitParent: waitForPIDExit,
		launch:     relaunchTarget,
		probePair:  probeDesktopAndRuntimeVersions,
		codesign:   verifyMacOSCodesign,
		rename:     os.Rename,
		now:        time.Now,
	}
}

// MaybeRunHelper checks whether the process was re-executed as an OTA swap
// helper. If so, it executes the swap, relaunches Protonman, and calls os.Exit.
// Call this at the very start of main() before GUI initialization.
func MaybeRunHelper() {
	if os.Getenv(envHelperMode) != "1" {
		return
	}
	readyPath := os.Getenv(envHelperReady)
	pid, _ := strconv.Atoi(os.Getenv(envHelperPID))
	params := helperParams{
		Kind:       InstallKind(os.Getenv(envHelperKind)),
		TargetPath: os.Getenv(envHelperTarget),
		StagedPath: os.Getenv(envHelperStaged),
		StagingDir: os.Getenv(envHelperStagingDir),
		ParentPID:  pid,
		Version:    os.Getenv(envHelperVersion),
		Previous:   os.Getenv(envHelperPrevious),
		MarkerPath: os.Getenv(envHelperMarkerPath),
		LogPath:    os.Getenv(envHelperLog),
		GOOS:       os.Getenv(envHelperGOOS),
	}
	if params.TargetPath == "" || params.StagedPath == "" || params.Version == "" {
		_ = writeFileAtomicSimple(readyPath, []byte("error: incomplete helper parameters"))
		os.Exit(2)
	}
	if _, err := os.Stat(params.TargetPath); err != nil {
		_ = writeFileAtomicSimple(readyPath, []byte("error: target unavailable: "+err.Error()))
		os.Exit(10)
	}
	if _, err := os.Stat(params.StagedPath); err != nil {
		_ = writeFileAtomicSimple(readyPath, []byte("error: staged payload unavailable: "+err.Error()))
		os.Exit(11)
	}
	if err := writeFileAtomicSimple(readyPath, []byte("ready")); err != nil {
		os.Exit(3)
	}
	os.Exit(runHelperSwap(params, defaultHelperDeps()))
}

func spawnHelper(params helperParams, selfExecutable string) error {
	if strings.TrimSpace(selfExecutable) == "" {
		return errors.New("unable to resolve current executable")
	}
	readyFile, err := os.CreateTemp("", "protonman-update-ready-*")
	if err != nil {
		return fmt.Errorf("create helper handshake file: %w", err)
	}
	readyPath := readyFile.Name()
	_ = readyFile.Close()
	_ = os.Remove(readyPath)
	defer func() { _ = os.Remove(readyPath) }()

	env := stripHelperEnv(os.Environ())
	env = append(env,
		envHelperMode+"=1",
		envHelperKind+"="+string(params.Kind),
		envHelperTarget+"="+params.TargetPath,
		envHelperStaged+"="+params.StagedPath,
		envHelperStagingDir+"="+params.StagingDir,
		envHelperPID+"="+strconv.Itoa(params.ParentPID),
		envHelperReady+"="+readyPath,
		envHelperLog+"="+params.LogPath,
		envHelperVersion+"="+params.Version,
		envHelperPrevious+"="+params.Previous,
		envHelperMarkerPath+"="+params.MarkerPath,
		envHelperGOOS+"="+params.GOOS,
	)

	cmd := exec.Command(selfExecutable)
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detachCommand(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start update helper: %w", err)
	}

	deadline := time.Now().Add(runtimepolicy.UpdateHelperReadyTimeout)
	for time.Now().Before(deadline) {
		data, readErr := os.ReadFile(readyPath)
		if readErr == nil && len(data) > 0 {
			msg := strings.TrimSpace(string(data))
			if msg == "ready" {
				_ = cmd.Process.Release()
				return nil
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return errors.New(msg)
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return errors.New("timed out waiting for update helper readiness")
}

func runHelperSwap(params helperParams, deps helperDeps) int {
	logf := openHelperLogger(params.LogPath)
	defer logf.Close()

	logf.write("helper start: kind=%s target=%s version=%s pid=%d", params.Kind, params.TargetPath, params.Version, params.ParentPID)
	if params.ParentPID > 0 && deps.waitParent != nil {
		if err := deps.waitParent(params.ParentPID, runtimepolicy.UpdateParentExitTimeout); err != nil {
			logf.write("parent did not exit within timeout: %v", err)
			writeMarker(params.MarkerPath, PostUpdateNotice{
				Kind:     "failed",
				Version:  params.Version,
				Previous: params.Previous,
				Message:  "Protonman did not close in time to apply the update.",
			})
			return 17
		}
	}

	clearHelperEnv()

	var err error
	var rolledBack bool
	switch params.Kind {
	case InstallMacOSApp:
		rolledBack, err = swapMacOSApp(params, deps, logf)
	case InstallDualBinary:
		rolledBack, err = swapDualBinary(params, deps, logf)
	default:
		err = fmt.Errorf("unsupported helper install kind %q", params.Kind)
	}
	if err != nil {
		logf.write("swap failed (rolledBack=%t): %v", rolledBack, err)
		kind := "failed"
		if rolledBack {
			kind = "rolled_back"
		}
		writeMarker(params.MarkerPath, PostUpdateNotice{
			Kind:     kind,
			Version:  params.Version,
			Previous: params.Previous,
			Message:  fmt.Sprintf("Update to %s failed (%s). See %s", params.Version, err.Error(), params.LogPath),
		})
		if deps.launch != nil {
			if lerr := deps.launch(params.Kind, params.TargetPath); lerr != nil {
				logf.write("relaunch original failed: %v", lerr)
			}
		}
		return 13
	}

	writeMarker(params.MarkerPath, PostUpdateNotice{
		Kind:     "updated",
		Version:  params.Version,
		Previous: params.Previous,
		Message:  fmt.Sprintf("Updated Protonman Desktop to %s.", params.Version),
	})
	if params.StagingDir != "" {
		_ = os.RemoveAll(params.StagingDir)
	}
	if deps.launch != nil {
		if lerr := deps.launch(params.Kind, params.TargetPath); lerr != nil {
			logf.write("launch updated app failed: %v", lerr)
			return 15
		}
	}
	logf.write("helper finished successfully")
	return 0
}

func swapMacOSApp(params helperParams, deps helperDeps, logf *helperLogger) (bool, error) {
	ctx := context.Background()
	target := params.TargetPath
	staged := params.StagedPath
	if err := validateAppBundleLayout(staged); err != nil {
		return false, err
	}
	if deps.codesign != nil {
		if err := deps.codesign(ctx, staged, target); err != nil {
			return false, err
		}
	}
	backup := target + ".bak"
	_ = os.RemoveAll(backup)
	if err := copyTree(target, backup); err != nil {
		return false, fmt.Errorf("backup app bundle: %w", err)
	}

	parentDir := filepath.Dir(target)
	sibling := filepath.Join(parentDir, fmt.Sprintf(".%s.new.%d", filepath.Base(target), os.Getpid()))
	_ = os.RemoveAll(sibling)
	if err := moveOrCopyTree(staged, sibling, deps.rename); err != nil {
		_ = os.RemoveAll(backup)
		return false, fmt.Errorf("stage app bundle beside target: %w", err)
	}
	if err := os.RemoveAll(target); err != nil {
		_ = os.RemoveAll(sibling)
		_ = os.RemoveAll(backup)
		return false, fmt.Errorf("clear existing app bundle slot: %w", err)
	}
	if err := deps.rename(sibling, target); err != nil {
		_ = os.RemoveAll(sibling)
		_ = moveOrCopyTree(backup, target, os.Rename)
		return true, fmt.Errorf("replace app bundle: %w", err)
	}

	if err := validateAppBundleLayout(target); err != nil {
		_ = os.RemoveAll(target)
		_ = moveOrCopyTree(backup, target, os.Rename)
		return true, err
	}
	if deps.codesign != nil {
		if err := deps.codesign(ctx, target, backup); err != nil {
			_ = os.RemoveAll(target)
			_ = moveOrCopyTree(backup, target, os.Rename)
			return true, err
		}
	}
	if deps.probePair != nil {
		desktopBin := filepath.Join(target, "Contents", "MacOS", desktopBinaryName)
		runtimeBin := filepath.Join(target, "Contents", "MacOS", "libexec", runtimeBinaryName)
		if err := deps.probePair(ctx, desktopBin, runtimeBin, params.Version); err != nil {
			_ = os.RemoveAll(target)
			_ = moveOrCopyTree(backup, target, os.Rename)
			return true, err
		}
	}
	_ = os.RemoveAll(backup)
	logf.write("swapped macOS app bundle %s -> %s", target, params.Version)
	return false, nil
}

func swapDualBinary(params helperParams, deps helperDeps, logf *helperLogger) (bool, error) {
	ctx := context.Background()
	binDir := params.TargetPath
	libexecDir := filepath.Join(binDir, "libexec")
	stagedDesktop := filepath.Join(params.StagedPath, desktopBinaryName)
	stagedRuntime := filepath.Join(params.StagedPath, "libexec", runtimeBinaryName)
	targetDesktop := filepath.Join(binDir, desktopBinaryName)
	targetRuntime := filepath.Join(libexecDir, runtimeBinaryName)

	if deps.probePair != nil {
		if err := deps.probePair(ctx, stagedDesktop, stagedRuntime, params.Version); err != nil {
			return false, fmt.Errorf("pre-swap probe: %w", err)
		}
	}
	if err := os.MkdirAll(libexecDir, 0o755); err != nil {
		return false, err
	}

	// Optional sibling libghostty-vt.so (Linux MyGo Native UI bridge & cutover).
	stagedGhostty := filepath.Join(params.StagedPath, linuxGhosttyLibName)
	targetGhostty := filepath.Join(binDir, linuxGhosttyLibName)
	hasStagedGhostty := false
	if params.GOOS == "linux" {
		if info, err := os.Lstat(stagedGhostty); err == nil && info.Mode().IsRegular() {
			hasStagedGhostty = true
		}
	}
	hasPrevGhostty := false
	if hasStagedGhostty {
		if info, err := os.Lstat(targetGhostty); err == nil && info.Mode().IsRegular() {
			hasPrevGhostty = true
		}
	}

	// Stage copies inside target directories so final renames are same-filesystem atomic.
	newDesktop := filepath.Join(binDir, fmt.Sprintf(".%s.new.%d", desktopBinaryName, os.Getpid()))
	newRuntime := filepath.Join(libexecDir, fmt.Sprintf(".%s.new.%d", runtimeBinaryName, os.Getpid()))
	newGhostty := filepath.Join(binDir, fmt.Sprintf(".%s.new.%d", linuxGhosttyLibName, os.Getpid()))
	bakDesktop := targetDesktop + ".bak"
	bakRuntime := targetRuntime + ".bak"
	bakGhostty := targetGhostty + ".bak"
	defer func() {
		_ = os.Remove(newDesktop)
		_ = os.Remove(newRuntime)
		_ = os.Remove(newGhostty)
	}()

	rollback := func() {
		_ = copyFileSync(bakRuntime, targetRuntime, 0o755)
		_ = copyFileSync(bakDesktop, targetDesktop, 0o755)
		if hasStagedGhostty {
			if hasPrevGhostty {
				_ = copyFileSync(bakGhostty, targetGhostty, 0o644)
			} else {
				_ = os.Remove(targetGhostty)
			}
		}
		_ = os.Remove(bakDesktop)
		_ = os.Remove(bakRuntime)
		_ = os.Remove(bakGhostty)
	}

	if err := copyFileSync(stagedDesktop, newDesktop, 0o755); err != nil {
		return false, fmt.Errorf("stage desktop binary: %w", err)
	}
	if err := copyFileSync(stagedRuntime, newRuntime, 0o755); err != nil {
		return false, fmt.Errorf("stage runtime binary: %w", err)
	}
	if hasStagedGhostty {
		if err := copyFileSync(stagedGhostty, newGhostty, 0o644); err != nil {
			return false, fmt.Errorf("stage %s: %w", linuxGhosttyLibName, err)
		}
	}
	_ = os.Remove(bakDesktop)
	_ = os.Remove(bakRuntime)
	_ = os.Remove(bakGhostty)
	if err := copyFileSync(targetDesktop, bakDesktop, 0o755); err != nil {
		return false, fmt.Errorf("backup desktop binary: %w", err)
	}
	if err := copyFileSync(targetRuntime, bakRuntime, 0o755); err != nil {
		_ = os.Remove(bakDesktop)
		return false, fmt.Errorf("backup runtime binary: %w", err)
	}
	if hasPrevGhostty {
		if err := copyFileSync(targetGhostty, bakGhostty, 0o644); err != nil {
			_ = os.Remove(bakDesktop)
			_ = os.Remove(bakRuntime)
			return false, fmt.Errorf("backup %s: %w", linuxGhosttyLibName, err)
		}
	}

	// Swap runtime and optional libghostty-vt.so first, then desktop; restore all on failure.
	if err := deps.rename(newRuntime, targetRuntime); err != nil {
		_ = os.Remove(bakDesktop)
		_ = os.Remove(bakRuntime)
		_ = os.Remove(bakGhostty)
		return false, fmt.Errorf("replace bundled runtime: %w", err)
	}
	if hasStagedGhostty {
		if err := deps.rename(newGhostty, targetGhostty); err != nil {
			_ = copyFileSync(bakRuntime, targetRuntime, 0o755)
			_ = os.Remove(bakDesktop)
			_ = os.Remove(bakRuntime)
			_ = os.Remove(bakGhostty)
			return true, fmt.Errorf("replace %s: %w", linuxGhosttyLibName, err)
		}
	}
	if err := deps.rename(newDesktop, targetDesktop); err != nil {
		rollback()
		return true, fmt.Errorf("replace desktop binary: %w", err)
	}

	if deps.probePair != nil {
		if err := deps.probePair(ctx, targetDesktop, targetRuntime, params.Version); err != nil {
			rollback()
			return true, fmt.Errorf("post-swap probe: %w", err)
		}
	}

	_ = os.Remove(bakDesktop)
	_ = os.Remove(bakRuntime)
	_ = os.Remove(bakGhostty)
	if params.GOOS == "linux" {
		refreshLinuxDesktopEntry(params.StagedPath, targetDesktop)
	}
	logf.write("swapped dual-binary bundle %s -> %s", binDir, params.Version)
	return false, nil
}

func refreshLinuxDesktopEntry(stagedDir, desktopBinaryPath string) {
	entrySrc := filepath.Join(stagedDir, "dev.protonman.desktop")
	iconSrc := filepath.Join(stagedDir, "dev.protonman.desktop.svg")
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	entryDst := filepath.Join(dataHome, "applications", "dev.protonman.desktop")
	if _, err := os.Stat(entryDst); err != nil {
		return // Only refresh when XDG integration was previously installed.
	}
	raw, err := os.ReadFile(entrySrc)
	if err == nil {
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(desktopBinaryPath)
		var out strings.Builder
		for _, line := range strings.Split(string(raw), "\n") {
			switch {
			case strings.HasPrefix(line, "Exec="):
				out.WriteString(`Exec="` + escaped + `"`)
				out.WriteByte('\n')
			case strings.HasPrefix(line, "TryExec="):
				continue
			case line == "":
				continue
			default:
				out.WriteString(line)
				out.WriteByte('\n')
			}
		}
		_ = fsutil.WriteAtomic(context.Background(), entryDst, []byte(out.String()), fsutil.WriteOptions{DirMode: 0o755, FileMode: 0o644})
	}
	if iconRaw, err := os.ReadFile(iconSrc); err == nil {
		iconDst := filepath.Join(dataHome, "icons", "hicolor", "scalable", "apps", "dev.protonman.desktop.svg")
		_ = fsutil.WriteAtomic(context.Background(), iconDst, iconRaw, fsutil.WriteOptions{DirMode: 0o755, FileMode: 0o644})
	}
}

func waitForPIDExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !isProcessAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("pid %d still running after %s", pid, timeout)
}

func relaunchTarget(kind InstallKind, targetPath string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" && kind == InstallMacOSApp {
		cmd = exec.Command("open", "-n", targetPath)
	} else {
		exe := targetPath
		if kind == InstallDualBinary {
			exe = filepath.Join(targetPath, desktopBinaryName)
		}
		cmd = exec.Command(exe)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detachCommand(cmd)
	return cmd.Start()
}

func moveOrCopyTree(src, dst string, renameFn func(string, string) error) error {
	if renameFn == nil {
		renameFn = os.Rename
	}
	if err := renameFn(src, dst); err == nil {
		return nil
	} else if !isCrossDeviceErr(err) {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		return err
	}
	_ = os.RemoveAll(src)
	return nil
}

func isCrossDeviceErr(err error) bool {
	var linkErr *os.LinkError
	return errors.As(err, &linkErr) && errors.Is(linkErr.Err, syscall.EXDEV)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.Type()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case d.IsDir():
			return os.MkdirAll(target, dirMode(info.Mode()))
		default:
			return copyFileSync(path, target, fileMode(info.Mode()))
		}
	})
}

func copyFileSync(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(mode); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func stripHelperEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		skip := false
		for _, blocked := range helperEnvKeys {
			if key == blocked {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, entry)
		}
	}
	return out
}

func clearHelperEnv() {
	for _, key := range helperEnvKeys {
		_ = os.Unsetenv(key)
	}
}

func writeMarker(path string, notice PostUpdateNotice) {
	if strings.TrimSpace(path) == "" {
		return
	}
	data, err := json.Marshal(notice)
	if err != nil {
		return
	}
	_ = fsutil.WriteAtomic(context.Background(), path, data, fsutil.WriteOptions{DirMode: 0o700, FileMode: 0o600})
}

func writeFileAtomicSimple(path string, data []byte) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	return fsutil.WriteAtomic(context.Background(), path, data, fsutil.WriteOptions{DirMode: 0o700, FileMode: 0o600})
}

type helperLogger struct{ file *os.File }

func openHelperLogger(path string) *helperLogger {
	if strings.TrimSpace(path) == "" {
		return &helperLogger{}
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return &helperLogger{}
	}
	return &helperLogger{file: f}
}

func (l *helperLogger) write(format string, args ...any) {
	if l == nil || l.file == nil {
		return
	}
	_, _ = fmt.Fprintf(l.file, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

func (l *helperLogger) Close() {
	if l != nil && l.file != nil {
		_ = l.file.Close()
	}
}
