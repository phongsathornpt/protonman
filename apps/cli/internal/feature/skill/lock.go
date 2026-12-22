package skill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const (
	// LockFileName is the standard project lock file name for agent skills.
	LockFileName = "skills-lock.json"
	// CurrentLockVersion is the supported schema version for skills-lock.json.
	CurrentLockVersion = 1

	// LockStatusVerified indicates a skill matches its locked content hash.
	LockStatusVerified = "verified"
	// LockStatusDrifted indicates a skill on disk differs from its locked hash.
	LockStatusDrifted = "drifted"
	// LockStatusMissing indicates a skill recorded in the lock file is absent from disk.
	LockStatusMissing = "missing"
	// LockStatusUnlocked indicates a skill on disk is not tracked in the lock file.
	LockStatusUnlocked = "unlocked"
)

var (
	// ErrInvalidLockVersion indicates an unsupported skills-lock.json schema version.
	ErrInvalidLockVersion = errors.New("unsupported skill lock file version")
)

// LockEntry describes a single pinned skill in the project lock file.
type LockEntry struct {
	Source       string `json:"source"`
	SourceType   string `json:"sourceType"`
	ComputedHash string `json:"computedHash"`
	Ref          string `json:"ref,omitempty"`
	SkillPath    string `json:"skillPath,omitempty"`
}

// UnmarshalJSON implements custom JSON unmarshaling to support both camelCase
// (standard) and snake_case (legacy) field names in skills-lock.json.
func (e *LockEntry) UnmarshalJSON(data []byte) error {
	type rawEntry LockEntry
	var entry struct {
		rawEntry
		LegacySourceType   string `json:"source_type"`
		LegacyComputedHash string `json:"computed_hash"`
		LegacySkillPath    string `json:"skill_path"`
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		return err
	}
	*e = LockEntry(entry.rawEntry)
	if e.SourceType == "" && entry.LegacySourceType != "" {
		e.SourceType = entry.LegacySourceType
	}
	if e.ComputedHash == "" && entry.LegacyComputedHash != "" {
		e.ComputedHash = entry.LegacyComputedHash
	}
	if e.SkillPath == "" && entry.LegacySkillPath != "" {
		e.SkillPath = entry.LegacySkillPath
	}
	return nil
}

// LockFile represents the project-level skills-lock.json structure.
type LockFile struct {
	Version int                  `json:"version"`
	Skills  map[string]LockEntry `json:"skills"`
}

// NewLockFile creates an empty LockFile with CurrentLockVersion.
func NewLockFile() LockFile {
	return LockFile{
		Version: CurrentLockVersion,
		Skills:  make(map[string]LockEntry),
	}
}

// ResolveProjectLockPath locates any existing skills-lock.json for the workspace
// or returns the default root project path where a new lockfile should be written.
func ResolveProjectLockPath(workDir string, projectScope *appdirs.ProjectScope) (string, bool) {
	candidates := make([]string, 0, 3)
	if projectScope != nil && projectScope.Available && projectScope.Root != "" {
		candidates = append(candidates, filepath.Join(projectScope.Root, LockFileName))
	}
	if strings.TrimSpace(workDir) != "" {
		candidates = append(candidates, filepath.Join(workDir, LockFileName))
	}
	if strings.TrimSpace(workDir) != "" {
		candidates = append(candidates, filepath.Join(workDir, ".agents", LockFileName))
	}

	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path, true
		}
	}

	defaultPath := filepath.Join(workDir, LockFileName)
	if projectScope != nil && projectScope.Available && projectScope.Root != "" {
		if info, err := os.Stat(projectScope.Root); err == nil && info.IsDir() {
			defaultPath = filepath.Join(projectScope.Root, LockFileName)
		}
	}
	return defaultPath, false
}

const (
	// maxLockFileBytes bounds skills-lock.json reads.
	maxLockFileBytes = 10 << 20
	// maxSkillHashFileBytes bounds any single file streamed into a skill hash.
	maxSkillHashFileBytes = 64 << 20
)

func readBoundedRegularFile(filePath string, maxBytes int64) ([]byte, error) {
	return safeio.ReadFileBounded(filePath, maxBytes, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
}

// parseLockForMigration reads and normalizes a v0/v1 lock file without modifying it on disk.
func parseLockForMigration(filePath string) (LockFile, bool, error) {
	data, err := readBoundedRegularFile(filePath, maxLockFileBytes)
	if err != nil {
		return NewLockFile(), false, fmt.Errorf("read skill lock file %q for migration: %w", filePath, err)
	}

	var raw struct {
		Version int                  `json:"version"`
		Skills  map[string]LockEntry `json:"skills"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return NewLockFile(), false, fmt.Errorf("parse skill lock file %q for migration: %w", filePath, err)
	}

	if raw.Version < 0 {
		return NewLockFile(), false, fmt.Errorf("%w: got %d, want >= 0", ErrInvalidLockVersion, raw.Version)
	}
	if raw.Version > CurrentLockVersion {
		return NewLockFile(), false, fmt.Errorf("%w: got %d, want <= %d", ErrInvalidLockVersion, raw.Version, CurrentLockVersion)
	}

	migrated := raw.Version < CurrentLockVersion
	lock := LockFile{
		Version: CurrentLockVersion,
		Skills:  make(map[string]LockEntry, len(raw.Skills)),
	}
	for k, v := range raw.Skills {
		cleanKey := strings.ToLower(strings.TrimSpace(k))
		v.ComputedHash = strings.ToLower(strings.TrimSpace(v.ComputedHash))
		lock.Skills[cleanKey] = v
	}
	return lock, migrated, nil
}

// MigrateLockFile reads a lock file from disk, upgrades older or unversioned schemas
// to CurrentLockVersion, and rewrites the file atomically if migrated.
func MigrateLockFile(filePath string) (LockFile, bool, error) {
	lock, migrated, err := parseLockForMigration(filePath)
	if err != nil {
		return lock, false, err
	}
	if migrated {
		if err := WriteLockFile(filePath, lock); err != nil {
			return lock, true, fmt.Errorf("write migrated skill lock file %q: %w", filePath, err)
		}
	}
	return lock, migrated, nil
}

// MigrateProjectLockLocation migrates an existing workspace root or .agents lockfile
// into .protonman/skills-lock.json when the .protonman directory exists and has no lockfile yet.
func MigrateProjectLockLocation(workDir string, projectScope *appdirs.ProjectScope) (string, bool, error) {
	if projectScope == nil || !projectScope.Available || projectScope.Root == "" {
		return "", false, nil
	}
	info, err := os.Stat(projectScope.Root)
	if err != nil || !info.IsDir() {
		return "", false, nil
	}

	targetPath := filepath.Join(projectScope.Root, LockFileName)
	if _, err := os.Stat(targetPath); err == nil {
		return targetPath, false, nil
	}

	candidates := []string{
		filepath.Join(workDir, LockFileName),
		filepath.Join(workDir, ".agents", LockFileName),
	}
	for _, sourcePath := range candidates {
		sInfo, sErr := os.Stat(sourcePath)
		if sErr == nil && !sInfo.IsDir() {
			lock, _, mErr := parseLockForMigration(sourcePath)
			if mErr != nil {
				if errors.Is(mErr, ErrInvalidLockVersion) {
					return "", false, fmt.Errorf("migrate skill lock %q: %w", sourcePath, mErr)
				}
				var rErr error
				lock, rErr = ReadLockFile(sourcePath)
				if rErr != nil {
					continue
				}
			}
			if err := WriteLockFile(targetPath, lock); err != nil {
				return "", false, fmt.Errorf("write migrated lock to %q: %w", targetPath, err)
			}
			backupPath := sourcePath + ".bak"
			if _, statErr := os.Lstat(backupPath); statErr == nil {
				backupPath = fmt.Sprintf("%s.bak.%d", sourcePath, 1)
				for idx := 2; ; idx++ {
					if _, nextErr := os.Lstat(backupPath); errors.Is(nextErr, os.ErrNotExist) {
						break
					}
					backupPath = fmt.Sprintf("%s.bak.%d", sourcePath, idx)
				}
			}
			if err := os.Rename(sourcePath, backupPath); err != nil {
				return "", false, fmt.Errorf("back up migrated lock %q: %w", sourcePath, err)
			}
			return targetPath, true, nil
		}
	}

	return targetPath, false, nil
}

// ReadLockFile reads and parses a skills-lock.json file.
func ReadLockFile(filePath string) (LockFile, error) {
	data, err := readBoundedRegularFile(filePath, maxLockFileBytes)
	if err != nil {
		return NewLockFile(), fmt.Errorf("read skill lock file %q: %w", filePath, err)
	}

	var lock LockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return NewLockFile(), fmt.Errorf("parse skill lock file %q: %w", filePath, err)
	}

	if lock.Version < CurrentLockVersion || lock.Version > CurrentLockVersion {
		return NewLockFile(), fmt.Errorf("%w: got %d, want %d", ErrInvalidLockVersion, lock.Version, CurrentLockVersion)
	}

	if lock.Skills == nil {
		lock.Skills = make(map[string]LockEntry)
	}

	// Normalize keys to lowercase trimmed
	normalized := make(map[string]LockEntry, len(lock.Skills))
	for k, v := range lock.Skills {
		cleanKey := strings.ToLower(strings.TrimSpace(k))
		v.ComputedHash = strings.ToLower(strings.TrimSpace(v.ComputedHash))
		normalized[cleanKey] = v
	}
	lock.Skills = normalized

	return lock, nil
}

// WriteLockFile writes a skills-lock.json file deterministically (sorted keys, 2-space indentation, trailing newline).
func WriteLockFile(filePath string, lock LockFile) error {
	if lock.Version == 0 {
		lock.Version = CurrentLockVersion
	}
	if lock.Skills == nil {
		lock.Skills = make(map[string]LockEntry)
	}

	// json.Marshal on map[string]T in Go sorts keys lexicographically, guaranteeing determinism.
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return fmt.Errorf("serialize skill lock file: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create skill lock directory %q: %w", dir, err)
	}
	if err := fsutil.WriteAtomic(context.Background(), filePath, data, fsutil.WriteOptions{
		FileMode:    0o644,
		TempPattern: "skills-lock-*.tmp",
	}); err != nil {
		return fmt.Errorf("write skill lock file %q: %w", filePath, err)
	}

	return nil
}

type fileHashEntry struct {
	relPath string
	absPath string
}

// ComputeSkillFolderHash computes a deterministic SHA-256 hash over the contents of a skill directory.
// It skips .git and node_modules directories, rejects symlinks and non-regular files, sorts file paths
// lexicographically using forward slashes, and streams normalized relative path + content bytes into
// the v1 digest (length-prefixed framing is deferred to a lockfile v2 schema bump to preserve v1 hashes).
func ComputeSkillFolderHash(skillDir string) (string, error) {
	info, err := os.Stat(skillDir)
	if err != nil {
		return "", fmt.Errorf("stat skill directory %q: %w", skillDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill path %q is not a directory", skillDir)
	}

	var files []fileHashEntry
	err = filepath.WalkDir(skillDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink %q in skill directory", path)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("refusing non-regular file %q in skill directory", path)
		}
		rel, err := filepath.Rel(skillDir, path)
		if err != nil {
			return fmt.Errorf("relative path for %q: %w", path, err)
		}
		files = append(files, fileHashEntry{
			relPath: filepath.ToSlash(rel),
			absPath: path,
		})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("scan skill folder %q: %w", skillDir, err)
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].relPath < files[j].relPath
	})

	h := sha256.New()
	for _, entry := range files {
		if err := hashRegularFile(h, entry.relPath, entry.absPath); err != nil {
			return "", err
		}
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashRegularFile(dst io.Writer, relPath, absPath string) error {
	linfo, err := os.Lstat(absPath)
	if err != nil {
		return fmt.Errorf("stat file %q for hashing: %w", absPath, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink %q in skill directory", absPath)
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("refusing non-regular file %q in skill directory", absPath)
	}
	f, err := os.Open(absPath)
	if err != nil {
		return fmt.Errorf("read file %q for hashing: %w", absPath, err)
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat opened file %q for hashing: %w", absPath, err)
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return fmt.Errorf("file %q changed during hashing", absPath)
	}
	if finfo.Size() > maxSkillHashFileBytes {
		return fmt.Errorf("file %q exceeds %d bytes", absPath, maxSkillHashFileBytes)
	}
	if _, err := io.WriteString(dst, relPath); err != nil {
		return fmt.Errorf("hash relative path %q: %w", relPath, err)
	}
	written, err := io.Copy(dst, io.LimitReader(f, maxSkillHashFileBytes+1))
	if err != nil {
		return fmt.Errorf("hash file %q: %w", absPath, err)
	}
	if written > maxSkillHashFileBytes {
		return fmt.Errorf("file %q exceeds %d bytes", absPath, maxSkillHashFileBytes)
	}
	return nil
}

// SkillCheckResult reports the lock status and hash comparison of a skill.
type SkillCheckResult struct {
	Name         string `json:"name"`
	Status       string `json:"status"` // verified, drifted, missing, unlocked
	ExpectedHash string `json:"expected_hash,omitempty"`
	ComputedHash string `json:"computed_hash,omitempty"`
	Source       string `json:"source,omitempty"`
	SourceType   string `json:"source_type,omitempty"`
	Location     string `json:"location,omitempty"`
	Message      string `json:"message,omitempty"`
}

// ProjectLockReport aggregates the status of all project skills against the lock file.
type ProjectLockReport struct {
	LockPath string             `json:"lock_path"`
	HasLock  bool               `json:"has_lock"`
	Version  int                `json:"version"`
	Results  []SkillCheckResult `json:"results"`
}

// IsClean reports whether all locked skills match and there are no drifted or missing skills.
func (r ProjectLockReport) IsClean() bool {
	if !r.HasLock {
		return true
	}
	for _, res := range r.Results {
		if res.Status == LockStatusDrifted || res.Status == LockStatusMissing {
			return false
		}
	}
	return true
}

// Summary returns count breakdown: verified, drifted, missing, unlocked.
func (r ProjectLockReport) Summary() (verified, drifted, missing, unlocked int) {
	for _, res := range r.Results {
		switch res.Status {
		case LockStatusVerified:
			verified++
		case LockStatusDrifted:
			drifted++
		case LockStatusMissing:
			missing++
		case LockStatusUnlocked:
			unlocked++
		}
	}
	return
}

// VerifyProjectSkills checks project-scoped skills against a LockFile.
func VerifyProjectSkills(lock LockFile, projectSkills []Skill) ProjectLockReport {
	report := ProjectLockReport{
		HasLock: len(lock.Skills) > 0,
		Version: lock.Version,
		Results: make([]SkillCheckResult, 0),
	}

	matchedLocked := make(map[string]bool)

	for _, s := range projectSkills {
		cleanName := strings.ToLower(strings.TrimSpace(s.Name))
		entry, isLocked := lock.Skills[cleanName]
		computed := s.ComputedHash
		if s.BaseDir != "" {
			freshHash, err := ComputeSkillFolderHash(s.BaseDir)
			if err != nil {
				report.Results = append(report.Results, SkillCheckResult{
					Name:     cleanName,
					Status:   LockStatusDrifted,
					Location: s.Location,
					Message:  fmt.Sprintf("failed to hash skill: %v", err),
				})
				continue
			}
			computed = freshHash
		}

		if !isLocked {
			report.Results = append(report.Results, SkillCheckResult{
				Name:         cleanName,
				Status:       LockStatusUnlocked,
				ComputedHash: computed,
				Location:     s.Location,
				Message:      "skill is not recorded in project lock file",
			})
			continue
		}

		matchedLocked[cleanName] = true
		if computed == entry.ComputedHash {
			report.Results = append(report.Results, SkillCheckResult{
				Name:         cleanName,
				Status:       LockStatusVerified,
				ExpectedHash: entry.ComputedHash,
				ComputedHash: computed,
				Source:       entry.Source,
				SourceType:   entry.SourceType,
				Location:     s.Location,
			})
		} else {
			report.Results = append(report.Results, SkillCheckResult{
				Name:         cleanName,
				Status:       LockStatusDrifted,
				ExpectedHash: entry.ComputedHash,
				ComputedHash: computed,
				Source:       entry.Source,
				SourceType:   entry.SourceType,
				Location:     s.Location,
				Message:      fmt.Sprintf("content drift: expected %s, got %s", entry.ComputedHash, computed),
			})
		}
	}

	// Identify missing skills: in lock but not in project skills
	for name, entry := range lock.Skills {
		if !matchedLocked[name] {
			report.Results = append(report.Results, SkillCheckResult{
				Name:         name,
				Status:       LockStatusMissing,
				ExpectedHash: entry.ComputedHash,
				Source:       entry.Source,
				SourceType:   entry.SourceType,
				Message:      "skill in lockfile but not found on disk",
			})
		}
	}

	sort.Slice(report.Results, func(i, j int) bool {
		return report.Results[i].Name < report.Results[j].Name
	})

	return report
}

// GenerateProjectLock creates a LockFile for the given project skills, preserving
// any existing metadata (source, sourceType, ref, skillPath) for skills already in existingLock.
func GenerateProjectLock(projectSkills []Skill, existingLock *LockFile) (LockFile, error) {
	lock := NewLockFile()

	for _, s := range projectSkills {
		cleanName := strings.ToLower(strings.TrimSpace(s.Name))
		if cleanName == "" {
			continue
		}

		hash := s.ComputedHash
		if hash == "" && s.BaseDir != "" {
			var err error
			hash, err = ComputeSkillFolderHash(s.BaseDir)
			if err != nil {
				return lock, fmt.Errorf("compute hash for skill %q: %w", s.Name, err)
			}
		}

		entry := LockEntry{
			Source:       "./" + filepath.Base(s.BaseDir),
			SourceType:   "local",
			ComputedHash: hash,
		}

		if existingLock != nil {
			if old, ok := existingLock.Skills[cleanName]; ok {
				if old.Source != "" {
					entry.Source = old.Source
				}
				if old.SourceType != "" {
					entry.SourceType = old.SourceType
				}
				entry.Ref = old.Ref
				entry.SkillPath = old.SkillPath
			}
		}

		lock.Skills[cleanName] = entry
	}

	return lock, nil
}
