package updateservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
	"github.com/phongsathornpt/protonman/packages/shared/releasecheck"
	"github.com/phongsathornpt/protonman/packages/shared/releasever"
)

// Options configures a desktop update Service.
type Options struct {
	CurrentVersion string
	Target         *Target
	TrustedKeys    []releasecheck.TrustedKey
	Client         *releaseClient
	Store          PreferencesStore
	UpdatesDir     string
	LogsDir        string
	DisabledByEnv  bool
	OnChange       func()
	RequestQuit    func()
	SpawnHelper    func(helperParams, string) error
	Now            func() time.Time
}

// Service owns OTA update checking, verified staging, preferences, and helper launch.
type Service struct {
	mu            sync.RWMutex
	opMu          sync.Mutex
	onChange      func()
	requestQuit   func()
	spawnHelperFn func(helperParams, string) error
	store         PreferencesStore
	client        *releaseClient
	target        Target
	current       string
	updatesDir    string
	logsDir       string
	disabledByEnv bool
	signingReady  bool
	now           func() time.Time

	state          State
	available      *ReleaseInfo
	stagedPath     string
	stagingDir     string
	bytesWritten   int64
	bytesTotal     int64
	lastErr        string
	notice         *PostUpdateNotice
	prefs          Preferences
	downloadCancel context.CancelFunc
	loopCancel     context.CancelFunc
	loopDone       chan struct{}
	started        bool
	closed         bool
}

// New constructs a Service using safe production defaults for omitted options.
func New(opts Options) *Service {
	current := strings.TrimSpace(opts.CurrentVersion)
	if current == "" {
		current = buildinfo.Version()
	}
	var target Target
	if opts.Target != nil {
		target = *opts.Target
	} else {
		target = DetectCurrentTarget(current)
	}
	keys := opts.TrustedKeys
	if keys == nil && opts.Client == nil {
		if parsed, err := DefaultTrustedKeys(); err == nil {
			keys = parsed
		}
	}
	client := opts.Client
	if client == nil {
		client = newDefaultReleaseClient(keys)
	} else if len(keys) == 0 {
		keys = client.keyring
	}
	updatesDir := strings.TrimSpace(opts.UpdatesDir)
	logsDir := strings.TrimSpace(opts.LogsDir)
	if updatesDir == "" || logsDir == "" {
		if dirs, err := appdirs.Resolve(""); err == nil {
			if updatesDir == "" {
				updatesDir = filepath.Join(dirs.Downloads, "updates")
			}
			if logsDir == "" {
				logsDir = dirs.Logs
			}
		} else {
			if updatesDir == "" {
				updatesDir = filepath.Join(os.TempDir(), "protonman-updates")
			}
			if logsDir == "" {
				logsDir = os.TempDir()
			}
		}
	}
	prefs := DefaultPreferences()
	if opts.Store != nil {
		loaded := opts.Store.LoadPreferences()
		prefs.AutoCheck = loaded.AutoCheck
		prefs.AutoDownload = loaded.AutoDownload
		prefs.Channel = NormalizeChannel(string(loaded.Channel))
		prefs.SkippedVersion = strings.TrimSpace(loaded.SkippedVersion)
		prefs.LastCheckedAt = loaded.LastCheckedAt
		prefs.LastETag = strings.TrimSpace(loaded.LastETag)
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	spawnFn := opts.SpawnHelper
	if spawnFn == nil {
		spawnFn = spawnHelper
	}
	disabled := opts.DisabledByEnv || envconfig.Bool(envconfig.DisableUpdateCheck)
	s := &Service{
		onChange:      opts.OnChange,
		requestQuit:   opts.RequestQuit,
		spawnHelperFn: spawnFn,
		store:         opts.Store,
		client:        client,
		target:        target,
		current:       current,
		updatesDir:    updatesDir,
		logsDir:       logsDir,
		disabledByEnv: disabled,
		signingReady:  len(keys) > 0,
		now:           nowFn,
		state:         StateIdle,
		prefs:         prefs,
	}
	s.consumePostUpdateMarker()
	s.cleanupStaleStaging()
	return s
}

// SetCallbacks attaches runtime notification and shutdown hooks.
func (s *Service) SetCallbacks(onChange func(), requestQuit func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onChange = onChange
	s.requestQuit = requestQuit
	s.mu.Unlock()
}

// Start launches the background update checker (delayed 15s, then every 6h).
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	loopCtx, cancel := context.WithCancel(ctx)
	s.loopCancel = cancel
	done := make(chan struct{})
	s.loopDone = done
	s.mu.Unlock()

	go s.backgroundLoop(loopCtx, done)
}

// Close cancels background checks and in-flight downloads.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	loopCancel := s.loopCancel
	dlCancel := s.downloadCancel
	done := s.loopDone
	s.mu.Unlock()
	if dlCancel != nil {
		dlCancel()
	}
	if loopCancel != nil {
		loopCancel()
	}
	if done != nil {
		<-done
	}
}

func (s *Service) backgroundLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	if s.disabledByEnv || !s.target.CanCheck || s.target.Kind == InstallDevBuild {
		return
	}
	delay := time.NewTimer(runtimepolicy.UpdateStartupDelay)
	select {
	case <-ctx.Done():
		delay.Stop()
		return
	case <-delay.C:
	}
	s.maybeAutoCheck(ctx)

	ticker := time.NewTicker(runtimepolicy.UpdateCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.maybeAutoCheck(ctx)
		}
	}
}

func (s *Service) maybeAutoCheck(ctx context.Context) {
	s.mu.RLock()
	autoCheck := s.prefs.AutoCheck
	autoDownload := s.prefs.AutoDownload
	state := s.state
	canUpdate := s.target.CanUpdate
	signingReady := s.signingReady
	s.mu.RUnlock()
	if !autoCheck {
		return
	}
	if state == StateChecking || state == StateDownloading || state == StateVerifying || state == StateReady || state == StateApplying {
		return
	}
	if err := s.Check(ctx, false); err != nil {
		return
	}
	if autoDownload && canUpdate && signingReady {
		s.mu.RLock()
		readyToDownload := s.state == StateAvailable && s.available != nil
		s.mu.RUnlock()
		if readyToDownload {
			_ = s.Download(ctx)
		}
	}
}

// Snapshot returns an immutable copy of the current update state.
func (s *Service) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{State: StateIdle}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var avail *ReleaseInfo
	if s.available != nil {
		cp := *s.available
		avail = &cp
	}
	var notice *PostUpdateNotice
	if s.notice != nil {
		cp := *s.notice
		notice = &cp
	}
	pct := 0
	if s.bytesTotal > 0 {
		pct = int((s.bytesWritten * 100) / s.bytesTotal)
		if pct > 100 {
			pct = 100
		}
	}
	return Snapshot{
		State:                  s.state,
		CurrentVersion:         s.current,
		InstallKind:            s.target.Kind,
		CanCheck:               s.target.CanCheck,
		CanUpdate:              s.target.CanUpdate && s.signingReady,
		SigningConfigured:      s.signingReady,
		ExternalBinaryOverride: s.target.ExternalBinaryOverride,
		UnsupportedReason:      s.target.Reason,
		InstallHint:            s.target.InstallHint,
		Available:              avail,
		BytesWritten:           s.bytesWritten,
		BytesTotal:             s.bytesTotal,
		ProgressPercent:        pct,
		Error:                  s.lastErr,
		LastCheckedAt:          s.prefs.LastCheckedAt,
		Notice:                 notice,
		Preferences:            s.prefs,
		DisabledByEnv:          s.disabledByEnv,
		StagedPath:             s.stagedPath,
	}
}

// Check queries GitHub Releases for a newer version.
func (s *Service) Check(ctx context.Context, manual bool) error {
	if s == nil {
		return nil
	}
	if !s.opMu.TryLock() {
		return nil
	}
	defer s.opMu.Unlock()

	s.mu.Lock()
	if !s.target.CanCheck {
		s.mu.Unlock()
		return errors.New(s.target.Reason)
	}
	if s.state == StateApplying {
		s.mu.Unlock()
		return errors.New("update restart already in progress")
	}
	channel := s.prefs.Channel
	etag := s.prefs.LastETag
	if manual {
		etag = ""
	}
	prevAvail := s.available
	prevState := s.state
	s.state = StateChecking
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()

	checkCtx, cancel := context.WithTimeout(ctx, runtimepolicy.UpdateHTTPTimeout)
	defer cancel()
	outcome, err := s.client.check(checkCtx, s.current, channel, s.target, etag)
	checkedAt := s.now()

	s.mu.Lock()
	s.prefs.LastCheckedAt = checkedAt
	if outcome.ETag != "" {
		s.prefs.LastETag = outcome.ETag
	}
	if err != nil {
		s.state = StateError
		s.lastErr = err.Error()
		s.mu.Unlock()
		s.savePrefs()
		s.notify()
		return err
	}
	if outcome.NotMod && prevState == StateAvailable && prevAvail != nil {
		s.state = StateAvailable
		s.available = prevAvail
		s.mu.Unlock()
		s.savePrefs()
		s.notify()
		return nil
	}
	if outcome.UpToDate || outcome.Release == nil {
		s.available = nil
		s.stagedPath = ""
		s.stagingDir = ""
		s.state = StateUpToDate
		s.lastErr = ""
		s.mu.Unlock()
		s.savePrefs()
		s.notify()
		return nil
	}
	rel := outcome.Release
	if !manual && s.prefs.SkippedVersion != "" && releasever.Plain(s.prefs.SkippedVersion) == releasever.Plain(rel.Version) {
		s.available = nil
		s.state = StateUpToDate
		s.lastErr = ""
		s.mu.Unlock()
		s.savePrefs()
		s.notify()
		return nil
	}
	// If the user already staged this exact version, keep StateReady.
	if s.available != nil && s.available.Version == rel.Version && s.stagedPath != "" {
		s.state = StateReady
	} else {
		s.available = rel
		s.stagedPath = ""
		s.stagingDir = ""
		s.bytesWritten = 0
		s.bytesTotal = rel.AssetSize
		s.state = StateAvailable
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.savePrefs()
	s.notify()
	return nil
}

// Download fetches, verifies (SHA-256 + Ed25519 already checked at manifest time),
// extracts, and probes the available release.
func (s *Service) Download(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if !s.opMu.TryLock() {
		return errors.New("another update operation is already running")
	}
	defer s.opMu.Unlock()

	s.mu.Lock()
	if !s.target.CanUpdate {
		msg := s.target.Reason
		s.mu.Unlock()
		return errors.New(msg)
	}
	if !s.signingReady {
		s.mu.Unlock()
		return releasecheck.ErrNoTrustedKeys
	}
	if s.available == nil {
		s.mu.Unlock()
		return errors.New("no update available to download")
	}
	rel := *s.available
	if s.state == StateApplying {
		s.mu.Unlock()
		return errors.New("update restart already in progress")
	}
	oldStaging := s.stagingDir
	s.stagingDir = ""
	s.stagedPath = ""
	dlCtx, cancel := context.WithCancel(ctx)
	s.downloadCancel = cancel
	s.state = StateDownloading
	s.bytesWritten = 0
	s.bytesTotal = rel.AssetSize
	s.lastErr = ""
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.downloadCancel = nil
		s.mu.Unlock()
	}()
	if oldStaging != "" {
		_ = os.RemoveAll(oldStaging)
	}
	s.notify()

	lockPath := filepath.Join(s.updatesDir, ".lock")
	if err := os.MkdirAll(s.updatesDir, 0o700); err != nil {
		s.fail(err)
		return err
	}
	var stagedPayload string
	var stagingDir string
	err := fsutil.WithFileLock(dlCtx, lockPath, func() error {
		staging, err := os.MkdirTemp(s.updatesDir, "stage-"+rel.Version+"-*")
		if err != nil {
			return fmt.Errorf("create staging directory: %w", err)
		}
		stagingDir = staging
		archivePath := filepath.Join(staging, rel.AssetName)
		dlErr := s.client.downloadAsset(
			dlCtx,
			rel.AssetURL,
			archivePath,
			runtimepolicy.UpdateMaxDownloadBytes,
			rel.SHA256,
			rel.AssetSize,
			func(written, total int64) {
				s.mu.Lock()
				s.bytesWritten = written
				if total > 0 {
					s.bytesTotal = total
				}
				s.mu.Unlock()
				s.notify()
			},
		)
		if dlErr != nil {
			_ = os.RemoveAll(staging)
			stagingDir = ""
			return dlErr
		}

		s.mu.Lock()
		s.state = StateVerifying
		s.mu.Unlock()
		s.notify()

		extractDir := filepath.Join(staging, "extracted")
		payload, exErr := extractAndValidatePayload(dlCtx, archivePath, extractDir, s.target, rel.Version)
		if exErr != nil {
			_ = os.RemoveAll(staging)
			stagingDir = ""
			return exErr
		}
		_ = os.Remove(archivePath)
		stagedPayload = payload
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.mu.Lock()
			s.state = StateAvailable
			s.bytesWritten = 0
			s.mu.Unlock()
			s.notify()
			return err
		}
		s.fail(err)
		return err
	}

	s.mu.Lock()
	s.stagedPath = stagedPayload
	s.stagingDir = stagingDir
	s.state = StateReady
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// CancelDownload aborts an in-flight download.
func (s *Service) CancelDownload() {
	if s == nil {
		return
	}
	s.mu.RLock()
	cancel := s.downloadCancel
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

// SkipVersion persists the given version as skipped and resets StateAvailable.
func (s *Service) SkipVersion(version string) error {
	if s == nil {
		return nil
	}
	plain := releasever.Plain(version)
	s.mu.Lock()
	s.prefs.SkippedVersion = plain
	if s.available != nil && releasever.Plain(s.available.Version) == plain {
		s.available = nil
		if s.stagingDir != "" {
			_ = os.RemoveAll(s.stagingDir)
			s.stagingDir = ""
			s.stagedPath = ""
		}
		s.state = StateUpToDate
	}
	s.mu.Unlock()
	s.savePrefs()
	s.notify()
	return nil
}

// UpdatePreferences updates persisted auto-check/auto-download/channel settings.
func (s *Service) UpdatePreferences(autoCheck, autoDownload bool, channel Channel) error {
	if s == nil {
		return nil
	}
	nextChannel := NormalizeChannel(string(channel))
	s.mu.Lock()
	channelChanged := s.prefs.Channel != nextChannel
	s.prefs.AutoCheck = autoCheck
	s.prefs.AutoDownload = autoDownload
	s.prefs.Channel = nextChannel
	if channelChanged {
		s.prefs.LastETag = ""
	}
	s.mu.Unlock()
	err := s.savePrefs()
	s.notify()
	return err
}

// DismissNotice clears the post-update banner notice.
func (s *Service) DismissNotice() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.notice = nil
	s.mu.Unlock()
	s.notify()
}

// Apply spawns the swap helper, confirms readiness, and triggers app shutdown.
func (s *Service) Apply() error {
	if s == nil {
		return errors.New("update service unavailable")
	}
	s.mu.Lock()
	if s.state == StateApplying {
		s.mu.Unlock()
		return errors.New("update restart already in progress")
	}
	if s.state != StateReady || s.stagedPath == "" || s.available == nil {
		s.mu.Unlock()
		return errors.New("no verified update is ready to apply")
	}
	targetPath := s.target.BinDir
	if s.target.Kind == InstallMacOSApp {
		targetPath = s.target.AppBundlePath
	}
	params := helperParams{
		Kind:       s.target.Kind,
		TargetPath: targetPath,
		StagedPath: s.stagedPath,
		StagingDir: s.stagingDir,
		ParentPID:  os.Getpid(),
		Version:    s.available.Version,
		Previous:   s.current,
		MarkerPath: filepath.Join(s.updatesDir, "last-applied.json"),
		LogPath:    filepath.Join(s.logsDir, fmt.Sprintf("update-%d.log", os.Getpid())),
		GOOS:       s.target.GOOS,
	}
	spawnFn := s.spawnHelperFn
	quitFn := s.requestQuit
	exe := s.target.Executable
	if s.target.Kind == InstallMacOSApp && exe == "" {
		exe = filepath.Join(targetPath, "Contents", "MacOS", desktopBinaryName)
	}
	s.state = StateApplying
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()

	if err := spawnFn(params, exe); err != nil {
		s.mu.Lock()
		s.state = StateReady
		s.lastErr = err.Error()
		s.mu.Unlock()
		s.notify()
		return err
	}
	if quitFn != nil {
		quitFn()
	}
	return nil
}

func (s *Service) fail(err error) {
	s.mu.Lock()
	s.state = StateError
	s.lastErr = err.Error()
	s.mu.Unlock()
	s.notify()
}

func (s *Service) savePrefs() error {
	if s.store == nil {
		return nil
	}
	s.mu.RLock()
	cp := s.prefs
	s.mu.RUnlock()
	return s.store.SavePreferences(cp)
}

func (s *Service) notify() {
	s.mu.RLock()
	cb := s.onChange
	s.mu.RUnlock()
	if cb != nil {
		cb()
	}
}

func (s *Service) consumePostUpdateMarker() {
	markerPath := filepath.Join(s.updatesDir, "last-applied.json")
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return
	}
	_ = os.Remove(markerPath)
	var notice PostUpdateNotice
	if err := json.Unmarshal(data, &notice); err != nil || notice.Kind == "" {
		return
	}
	if notice.Kind == "updated" && releasever.IsRelease(s.current) && releasever.Plain(s.current) != releasever.Plain(notice.Version) {
		notice.Kind = "failed"
		notice.Message = fmt.Sprintf("Update did not complete (running %s instead of %s).", s.current, notice.Version)
	}
	s.notice = &notice
}

func (s *Service) cleanupStaleStaging() {
	entries, err := os.ReadDir(s.updatesDir)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-runtimepolicy.UpdateStaleStagingAge)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "stage-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(s.updatesDir, entry.Name()))
	}
}
