package updateservice

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

type extractOptions struct {
	MaxEntries int
	MaxBytes   int64
}

// extractTarGz safely unpacks a gzipped tar archive into destDir using two
// passes (regular files + dirs first, relative symlinks validated and created
// second) while rejecting path traversal, absolute links, escaping symlinks,
// AppleDouble metadata, and size/entry bombs.
func extractTarGz(archivePath, destDir string, opts extractOptions) error {
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = runtimepolicy.UpdateMaxAppEntries
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = runtimepolicy.UpdateMaxExtractedBytes
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(io.LimitReader(f, runtimepolicy.UpdateMaxDownloadBytes+1))
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return fmt.Errorf("create extract dir: %w", err)
	}
	rootClean := filepath.Clean(destDir)
	tr := tar.NewReader(gz)

	type pendingLink struct{ linkname, target string }
	var symlinks []pendingLink
	var entries int
	var totalWritten int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar archive: %w", err)
		}
		entries++
		if entries > opts.MaxEntries {
			return fmt.Errorf("archive exceeds %d entries", opts.MaxEntries)
		}
		cleanName := filepath.Clean(strings.ReplaceAll(hdr.Name, `\`, "/"))
		if cleanName == "." || cleanName == "" {
			continue
		}
		if strings.HasPrefix(filepath.Base(cleanName), "._") {
			return fmt.Errorf("archive contains disallowed AppleDouble metadata: %s", hdr.Name)
		}
		dest, err := safeJoin(rootClean, hdr.Name)
		if err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, dirMode(mode)); err != nil {
				return fmt.Errorf("mkdir %s: %w", hdr.Name, err)
			}
		case tar.TypeSymlink:
			if err := validateSymlinkTarget(hdr.Linkname, dest, rootClean); err != nil {
				return err
			}
			symlinks = append(symlinks, pendingLink{linkname: hdr.Linkname, target: dest})
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > opts.MaxBytes {
				return fmt.Errorf("invalid archive entry size for %q", hdr.Name)
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return fmt.Errorf("mkdir parent %s: %w", hdr.Name, err)
			}
			out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode(mode))
			if err != nil {
				return fmt.Errorf("create %s: %w", hdr.Name, err)
			}
			remaining := opts.MaxBytes - totalWritten + 1
			written, copyErr := io.Copy(out, io.LimitReader(tr, remaining))
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("extract %s: %w", hdr.Name, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close %s: %w", hdr.Name, closeErr)
			}
			totalWritten += written
			if totalWritten > opts.MaxBytes {
				return fmt.Errorf("archive uncompressed size exceeds %d bytes", opts.MaxBytes)
			}
			if written != hdr.Size {
				return fmt.Errorf("archive entry size mismatch for %q: wrote %d, want %d", hdr.Name, written, hdr.Size)
			}
		default:
			return fmt.Errorf("archive contains unsupported entry type %d for %q", hdr.Typeflag, hdr.Name)
		}
	}

	for _, sl := range symlinks {
		if err := validateSymlinkTarget(sl.linkname, sl.target, rootClean); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(sl.target), 0o755); err != nil {
			return err
		}
		_ = os.Remove(sl.target)
		if err := os.Symlink(sl.linkname, sl.target); err != nil {
			return fmt.Errorf("create symlink %s: %w", sl.target, err)
		}
	}
	return nil
}

func safeJoin(root, name string) (string, error) {
	clean := filepath.Clean(strings.ReplaceAll(name, `\`, "/"))
	if clean == "" || clean == "." {
		return root, nil
	}
	if !filepath.IsLocal(clean) {
		return "", fmt.Errorf("archive entry escapes root: %s", name)
	}
	target := filepath.Join(root, clean)
	prefix := root
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix += string(os.PathSeparator)
	}
	if !strings.HasPrefix(target, prefix) {
		return "", fmt.Errorf("archive entry escapes root: %s", name)
	}
	return target, nil
}

func validateSymlinkTarget(link, target, root string) error {
	if filepath.IsAbs(link) {
		return fmt.Errorf("archive symlink has absolute target: %s", link)
	}
	resolved := filepath.Join(filepath.Dir(target), link)
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("archive symlink escapes root: %s -> %s", target, link)
	}
	return nil
}

func fileMode(m os.FileMode) os.FileMode {
	if perm := m.Perm(); perm != 0 {
		return perm
	}
	return 0o644
}

func dirMode(m os.FileMode) os.FileMode {
	if perm := m.Perm(); perm != 0 {
		return perm
	}
	return 0o755
}

func extractAndValidatePayload(ctx context.Context, archivePath, extractDir string, target Target, expectedPlain string) (string, error) {
	switch target.Kind {
	case InstallMacOSApp:
		if err := extractTarGz(archivePath, extractDir, extractOptions{
			MaxEntries: runtimepolicy.UpdateMaxAppEntries,
			MaxBytes:   runtimepolicy.UpdateMaxExtractedBytes,
		}); err != nil {
			return "", err
		}
		entries, err := os.ReadDir(extractDir)
		if err != nil {
			return "", err
		}
		if len(entries) != 1 || entries[0].Name() != macOSAppName || !entries[0].IsDir() {
			return "", fmt.Errorf("macOS update archive must contain a single %s directory", macOSAppName)
		}
		appDir := filepath.Join(extractDir, macOSAppName)
		if err := validateAppBundleLayout(appDir); err != nil {
			return "", err
		}
		if err := verifyMacOSCodesign(ctx, appDir, target.AppBundlePath); err != nil {
			return "", err
		}
		desktopBin := filepath.Join(appDir, "Contents", "MacOS", desktopBinaryName)
		runtimeBin := filepath.Join(appDir, "Contents", "MacOS", "libexec", runtimeBinaryName)
		if err := probeDesktopAndRuntimeVersions(ctx, desktopBin, runtimeBin, expectedPlain); err != nil {
			return "", err
		}
		return appDir, nil

	case InstallDualBinary:
		if err := extractTarGz(archivePath, extractDir, extractOptions{
			MaxEntries: runtimepolicy.UpdateMaxDualEntries,
			MaxBytes:   runtimepolicy.UpdateMaxExtractedBytes,
		}); err != nil {
			return "", err
		}
		if err := validateDualBinaryLayout(extractDir, target.GOOS); err != nil {
			return "", err
		}
		desktopBin := filepath.Join(extractDir, desktopBinaryName)
		runtimeBin := filepath.Join(extractDir, "libexec", runtimeBinaryName)
		if err := os.Chmod(desktopBin, 0o755); err != nil {
			return "", err
		}
		if err := os.Chmod(runtimeBin, 0o755); err != nil {
			return "", err
		}
		if err := probeDesktopAndRuntimeVersions(ctx, desktopBin, runtimeBin, expectedPlain); err != nil {
			return "", err
		}
		return extractDir, nil

	default:
		return "", fmt.Errorf("unsupported install kind for extraction: %s", target.Kind)
	}
}

const linuxGhosttyLibName = "libghostty-vt.so"

func validateDualBinaryLayout(root, goos string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	hasDesktop := false
	hasLibexec := false
	hasEntry := false
	hasIcon := false
	for _, entry := range entries {
		switch entry.Name() {
		case desktopBinaryName:
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return errors.New("protonman-desktop entry must be a regular file")
			}
			hasDesktop = true
		case "libexec":
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return errors.New("libexec entry must be a directory")
			}
			hasLibexec = true
		case linuxGhosttyLibName:
			if goos != "linux" {
				return fmt.Errorf("unexpected desktop archive entry: %s", entry.Name())
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return errors.New("libghostty-vt.so entry must be a regular file")
			}
		case "dev.protonman.desktop":
			hasEntry = true
		case "dev.protonman.desktop.svg":
			hasIcon = true
		default:
			return fmt.Errorf("unexpected desktop archive entry: %s", entry.Name())
		}
	}
	if !hasDesktop || !hasLibexec {
		return errors.New("desktop archive is missing protonman-desktop or libexec/protonman")
	}
	libexecEntries, err := os.ReadDir(filepath.Join(root, "libexec"))
	if err != nil {
		return err
	}
	if len(libexecEntries) != 1 || libexecEntries[0].Name() != runtimeBinaryName || libexecEntries[0].IsDir() || libexecEntries[0].Type()&os.ModeSymlink != 0 {
		return errors.New("desktop archive libexec directory must contain only the protonman binary")
	}
	if goos == "linux" && (!hasEntry || !hasIcon) {
		return errors.New("Linux desktop archive is missing dev.protonman.desktop or dev.protonman.desktop.svg")
	}
	return nil
}

func validateAppBundleLayout(bundle string) error {
	plistPath := filepath.Join(bundle, "Contents", "Info.plist")
	plistInfo, err := os.Lstat(plistPath)
	if err != nil || !plistInfo.Mode().IsRegular() || plistInfo.Size() == 0 {
		return errors.New("Protonman.app missing valid Contents/Info.plist")
	}
	execName, ok := readXMLPlistString(plistPath, "CFBundleExecutable")
	if !ok || execName != desktopBinaryName {
		return fmt.Errorf("Protonman.app CFBundleExecutable = %q, want %q", execName, desktopBinaryName)
	}
	for _, rel := range []string{
		filepath.Join("Contents", "MacOS", desktopBinaryName),
		filepath.Join("Contents", "MacOS", "libexec", runtimeBinaryName),
	} {
		full := filepath.Join(bundle, rel)
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0o111 == 0 {
			return fmt.Errorf("Protonman.app missing executable %s", rel)
		}
	}
	return nil
}

func readXMLPlistString(path, key string) (string, bool) {
	data, err := safeio.ReadFileBounded(path, 1<<20, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if err != nil {
		return "", false
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	sawPlist, sawDict, matched := false, false, false
	var value string
	for {
		tok, err := dec.Token()
		if err != nil {
			return value, errors.Is(err, io.EOF) && depth == 0 && sawDict
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if t.Name.Local != "plist" || sawPlist {
					return "", false
				}
				sawPlist = true
			}
			if depth == 1 {
				if t.Name.Local != "dict" || sawDict {
					return "", false
				}
				sawDict = true
			}
			if depth != 2 {
				depth++
				continue
			}
			var text string
			if err := dec.DecodeElement(&text, &t); err != nil {
				return "", false
			}
			switch {
			case t.Name.Local == "key":
				matched = strings.TrimSpace(text) == key
			case matched:
				if t.Name.Local != "string" {
					return "", false
				}
				value = strings.TrimSpace(text)
				matched = false
			}
		case xml.EndElement:
			depth--
		}
	}
}

func verifyMacOSCodesign(ctx context.Context, bundlePath, originalBundle string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	tool, err := exec.LookPath("codesign")
	if err != nil {
		return nil
	}
	verdict := runCodesignVerify(ctx, tool, bundlePath)
	if verdict == nil {
		return nil
	}
	if originalBundle != "" {
		if origVerdict := runCodesignVerify(ctx, tool, originalBundle); origVerdict != nil {
			return nil
		}
	}
	return fmt.Errorf("macOS code signature verification failed: %w", verdict)
}

func runCodesignVerify(ctx context.Context, tool, bundlePath string) error {
	verifyCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := exec.CommandContext(verifyCtx, tool, "--verify", "--deep", "--strict", bundlePath).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		msg = msg[:idx]
	}
	if msg == "" {
		return err
	}
	return errors.New(msg)
}

func probeDesktopAndRuntimeVersions(ctx context.Context, desktopBin, runtimeBin, wantPlain string) error {
	if err := probeBinaryVersion(ctx, desktopBin, fmt.Sprintf("%s Desktop %s", buildinfo.Name, wantPlain)); err != nil {
		return fmt.Errorf("desktop binary probe: %w", err)
	}
	if err := probeBinaryVersion(ctx, runtimeBin, fmt.Sprintf("%s %s", buildinfo.Name, wantPlain)); err != nil {
		return fmt.Errorf("bundled runtime probe: %w", err)
	}
	return nil
}

func probeBinaryVersion(ctx context.Context, binaryPath, want string) error {
	probeCtx, cancel := context.WithTimeout(ctx, runtimepolicy.UpdateProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binaryPath, "--version")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("execute %s --version: %w", filepath.Base(binaryPath), err)
	}
	if got := strings.TrimSpace(stdout.String()); got != want {
		return fmt.Errorf("version mismatch: got %q, want %q", got, want)
	}
	return nil
}
