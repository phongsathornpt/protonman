//go:build desktop_wails

package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
	"github.com/phongsathornpt/protonman/packages/shared/workspacepath"
)

const (
	methodFSReadTextFile  = "fs/read_text_file"
	methodFSWriteTextFile = "fs/write_text_file"
	maxClientFileBytes    = 16 << 20
)

type authorizedClientRoot struct {
	path     string
	readOnly bool
}

type clientSessionAuth struct {
	agentID        string
	workspace      string
	roots          []authorizedClientRoot
	protectedPaths []string
}

func (c *controller) authorizeClientSession(source *acpclient.Client, sessionID string) (clientSessionAuth, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return clientSessionAuth{}, errors.New("request requires sessionId")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	agentID := ProtonmanAgentID
	if source != nil {
		currentAgentID := c.agentIDForClientLocked(source)
		if currentAgentID == "" {
			return clientSessionAuth{}, errors.New("ACP client changed before request")
		}
		agentID = currentAgentID
	}
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok {
		return clientSessionAuth{}, errors.New("request references an unknown session")
	}
	if session.AgentID != "" && session.AgentID != agentID {
		return clientSessionAuth{}, errors.New("ACP client does not own the session")
	}
	if strings.TrimSpace(session.Workspace) == "" {
		return clientSessionAuth{}, errors.New("session has no authorized workspace")
	}
	accessByPath := make(map[string]string)
	if session.ProjectID != "" {
		for _, proj := range c.state.Projects {
			if proj.ID != session.ProjectID {
				continue
			}
			for _, folder := range proj.Folders {
				norm, normErr := userstores.NormalizeFolderAccess(folder.Access)
				if normErr != nil {
					continue
				}
				clean := filepath.Clean(strings.TrimSpace(folder.Path))
				if clean != "" && clean != "." {
					accessByPath[clean] = norm
				}
			}
			break
		}
	}
	isReadOnly := func(rootPath string) bool {
		clean := filepath.Clean(strings.TrimSpace(rootPath))
		if accessByPath[clean] == userstores.FolderAccessReadOnly {
			return true
		}
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			if accessByPath[filepath.Clean(resolved)] == userstores.FolderAccessReadOnly {
				return true
			}
		}
		return false
	}
	roots := make([]authorizedClientRoot, 0, 1+len(session.AdditionalDirectories))
	roots = append(roots, authorizedClientRoot{path: session.Workspace, readOnly: isReadOnly(session.Workspace)})
	for _, dir := range session.AdditionalDirectories {
		if strings.TrimSpace(dir) != "" {
			roots = append(roots, authorizedClientRoot{path: dir, readOnly: isReadOnly(dir)})
		}
	}
	var protected []string
	if c.permissionSettingsLoaded && len(c.permissionSettings.ProtectedPaths) > 0 {
		protected = slices.Clone(c.permissionSettings.ProtectedPaths)
	}
	return clientSessionAuth{
		agentID:        agentID,
		workspace:      session.Workspace,
		roots:          roots,
		protectedPaths: protected,
	}, nil
}

func isWithinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func hasClientProtectedSegment(rel string) bool {
	if rel == "" || rel == "." {
		return false
	}
	protonDir := strings.ToLower(appdirs.RootDirName)
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		lower := strings.ToLower(seg)
		if lower == ".git" || lower == ".ssh" || lower == protonDir {
			return true
		}
	}
	return false
}

func matchesProtectedPattern(relSlash, pattern string) bool {
	pat := strings.ToLower(strings.TrimSpace(filepath.ToSlash(pattern)))
	pat = strings.TrimPrefix(pat, "./")
	pat = strings.TrimPrefix(pat, "/")
	if pat == "" {
		return false
	}
	target := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relSlash), "./"))
	base := path.Base(target)
	if strings.HasPrefix(pat, "**/") {
		sub := strings.TrimPrefix(pat, "**/")
		if ok, _ := path.Match(sub, target); ok {
			return true
		}
		if ok, _ := path.Match(sub, base); ok {
			return true
		}
		for _, seg := range strings.Split(target, "/") {
			if ok, _ := path.Match(sub, seg); ok {
				return true
			}
		}
		return false
	}
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return target == prefix || strings.HasPrefix(target, prefix+"/")
	}
	if ok, _ := path.Match(pat, target); ok {
		return true
	}
	if !strings.Contains(pat, "/") {
		if ok, _ := path.Match(pat, base); ok {
			return true
		}
		for _, seg := range strings.Split(target, "/") {
			if ok, _ := path.Match(pat, seg); ok {
				return true
			}
		}
	}
	return false
}

func isClientProtectedRel(rel string, extraPatterns []string) bool {
	if hasClientProtectedSegment(rel) {
		return true
	}
	if rel == "" || rel == "." || len(extraPatterns) == 0 {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	for _, pat := range extraPatterns {
		if matchesProtectedPattern(relSlash, pat) {
			return true
		}
	}
	return false
}

func matchAuthorizedRoot(roots []authorizedClientRoot, rawPath string, protectedPatterns []string) (canonRoot, rel string, readOnly bool, err error) {
	if strings.ContainsRune(rawPath, '\x00') {
		return "", "", false, errors.New("path contains NUL byte")
	}
	if !filepath.IsAbs(rawPath) {
		return "", "", false, errors.New("path must be absolute")
	}
	clean := filepath.Clean(rawPath)
	for _, root := range roots {
		absRoot, absErr := filepath.Abs(root.path)
		if absErr != nil {
			continue
		}
		resolvedRoot, evalErr := filepath.EvalSymlinks(absRoot)
		if evalErr != nil {
			continue
		}
		var candidateRel string
		switch {
		case isWithinDir(absRoot, clean):
			candidateRel, err = filepath.Rel(absRoot, clean)
		case isWithinDir(resolvedRoot, clean):
			candidateRel, err = filepath.Rel(resolvedRoot, clean)
		default:
			continue
		}
		if err != nil || candidateRel == ".." || strings.HasPrefix(candidateRel, ".."+string(filepath.Separator)) {
			continue
		}
		if isClientProtectedRel(candidateRel, protectedPatterns) {
			return "", "", false, fmt.Errorf("%w: %q", workspacepath.ErrProtectedPath, rawPath)
		}
		return resolvedRoot, candidateRel, root.readOnly, nil
	}
	return "", "", false, fmt.Errorf("%w: %q", workspacepath.ErrOutsideWorkspace, rawPath)
}

func openAuthorizedReadFile(roots []authorizedClientRoot, rawPath string, protectedPatterns []string) (*os.File, os.FileInfo, error) {
	canonRoot, rel, _, err := matchAuthorizedRoot(roots, rawPath, protectedPatterns)
	if err != nil {
		return nil, nil, err
	}
	if rel == "." || rel == "" {
		return nil, nil, fmt.Errorf("path %q is a directory", rawPath)
	}
	if _, err := workspacepath.ResolveExistingRead(canonRoot, filepath.Join(canonRoot, rel)); err != nil {
		return nil, nil, err
	}
	rootFS, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rootFS.Close() }()

	parts := strings.Split(rel, string(filepath.Separator))
	cur := ""
	var existingInfo os.FileInfo
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		isLast := i == len(parts)-1
		info, lerr := rootFS.Lstat(cur)
		if lerr != nil {
			return nil, nil, lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("refusing symlink %q", rawPath)
		}
		if isLast {
			if !info.Mode().IsRegular() {
				return nil, nil, fmt.Errorf("path %q is not a regular file", rawPath)
			}
			existingInfo = info
		} else if !info.IsDir() {
			return nil, nil, fmt.Errorf("parent path %q is not a directory", cur)
		}
	}

	file, err := rootFS.OpenFile(rel, os.O_RDONLY|openFlagsNoFollowNonBlock, 0)
	if err != nil {
		return nil, nil, err
	}
	finfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if !finfo.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("path %q is not a regular file", rawPath)
	}
	if existingInfo != nil && !os.SameFile(existingInfo, finfo) {
		_ = file.Close()
		return nil, nil, fmt.Errorf("file %q changed during open", rawPath)
	}
	return file, finfo, nil
}

func writeAuthorizedFileAtomic(roots []authorizedClientRoot, rawPath, content string, protectedPatterns []string) error {
	canonRoot, rel, readOnly, err := matchAuthorizedRoot(roots, rawPath, protectedPatterns)
	if err != nil {
		return err
	}
	if readOnly {
		return fmt.Errorf("%w: folder is read-only for %q", workspacepath.ErrProtectedPath, rawPath)
	}
	if rel == "." || rel == "" {
		return fmt.Errorf("path %q is a directory", rawPath)
	}
	rootFS, err := os.OpenRoot(canonRoot)
	if err != nil {
		return err
	}
	defer func() { _ = rootFS.Close() }()

	parts := strings.Split(rel, string(filepath.Separator))
	cur := ""
	perm := os.FileMode(0o644)
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		isLast := i == len(parts)-1
		info, lerr := rootFS.Lstat(cur)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) && isLast {
				break
			}
			return lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink %q", rawPath)
		}
		if isLast {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("path %q is not a regular file", rawPath)
			}
			perm = info.Mode().Perm()
		} else if !info.IsDir() {
			return fmt.Errorf("parent path %q is not a directory", cur)
		}
	}

	var randBuf [8]byte
	if _, err := rand.Read(randBuf[:]); err != nil {
		return err
	}
	dirRel := filepath.Dir(rel)
	tmpName := ".protonman-tmp-" + hex.EncodeToString(randBuf[:])
	tmpRel := tmpName
	if dirRel != "." && dirRel != "" {
		tmpRel = filepath.Join(dirRel, tmpName)
	}
	tmpFile, err := rootFS.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|openFlagsNoFollowNonBlock, perm)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = tmpFile.Close()
		_ = rootFS.Remove(tmpRel)
	}
	if _, err := io.WriteString(tmpFile, content); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = rootFS.Remove(tmpRel)
		return err
	}
	if err := rootFS.Rename(tmpRel, rel); err != nil {
		_ = rootFS.Remove(tmpRel)
		return err
	}
	return nil
}

func resolveAuthorizedDir(roots []authorizedClientRoot, rawPath string, protectedPatterns []string) (string, bool, error) {
	canonRoot, rel, readOnly, err := matchAuthorizedRoot(roots, rawPath, protectedPatterns)
	if err != nil {
		return "", false, err
	}
	rootFS, err := os.OpenRoot(canonRoot)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = rootFS.Close() }()

	if rel != "." && rel != "" {
		parts := strings.Split(rel, string(filepath.Separator))
		cur := ""
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			if cur == "" {
				cur = part
			} else {
				cur = filepath.Join(cur, part)
			}
			info, lerr := rootFS.Lstat(cur)
			if lerr != nil {
				return "", false, lerr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return "", false, fmt.Errorf("refusing symlink directory %q", rawPath)
			}
			if !info.IsDir() {
				return "", false, fmt.Errorf("path %q is not a directory", rawPath)
			}
		}
		return filepath.Join(canonRoot, rel), readOnly, nil
	}
	return canonRoot, readOnly, nil
}

type fsReadTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line"`
	Limit     *int   `json:"limit"`
}

func (c *controller) handleReadTextFileRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params fsReadTextFileParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode fs/read_text_file: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.Path) == "" {
		return nil, errors.New("fs/read_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return nil, errors.New("fs/read_text_file path must be absolute")
	}
	auth, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("fs/read_text_file: %w", err)
	}
	file, info, err := openAuthorizedReadFile(auth.roots, params.Path, auth.protectedPaths)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info.Size() > maxClientFileBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxClientFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxClientFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxClientFileBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxClientFileBytes)
	}
	content := string(data)
	if params.Line != nil || params.Limit != nil {
		lines := strings.Split(content, "\n")
		start := 0
		if params.Line != nil && *params.Line > 1 {
			start = *params.Line - 1
		}
		if start > len(lines) {
			start = len(lines)
		}
		end := len(lines)
		if params.Limit != nil {
			if *params.Limit == 0 {
				end = start
			} else if *params.Limit > 0 && start+*params.Limit < end {
				end = start + *params.Limit
			}
		}
		content = strings.Join(lines[start:end], "\n")
	}
	return map[string]any{"content": content}, nil
}

type fsWriteTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

func (c *controller) handleWriteTextFileRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params fsWriteTextFileParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode fs/write_text_file: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.Path) == "" {
		return nil, errors.New("fs/write_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return nil, errors.New("fs/write_text_file path must be absolute")
	}
	if len(params.Content) > maxClientFileBytes {
		return nil, fmt.Errorf("content exceeds %d bytes", maxClientFileBytes)
	}
	auth, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("fs/write_text_file: %w", err)
	}
	if err := writeAuthorizedFileAtomic(auth.roots, params.Path, params.Content, auth.protectedPaths); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}
