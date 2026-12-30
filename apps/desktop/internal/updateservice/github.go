package updateservice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/releasecheck"
	"github.com/phongsathornpt/protonman/packages/shared/releasever"
	"github.com/phongsathornpt/protonman/packages/shared/safehttp"
)

const (
	defaultGitHubAPI = "https://api.github.com"
	defaultGitHubWeb = "https://github.com"
)

var (
	errNotModified = errors.New("not modified")
	errRateLimited = errors.New("github rate limited")
)

var defaultAllowedOrigins = []safehttp.Origin{
	mustOrigin("https://api.github.com"),
	mustOrigin("https://github.com"),
	mustOrigin("https://objects.githubusercontent.com"),
	mustOrigin("https://release-assets.githubusercontent.com"),
}

func mustOrigin(raw string) safehttp.Origin {
	origin, err := safehttp.ParseOrigin(raw)
	if err != nil {
		panic(fmt.Sprintf("update origin %q: %v", raw, err))
	}
	return origin
}

type releaseClient struct {
	repository string
	apiBase    string
	webBase    string
	httpClient *http.Client
	policy     safehttp.Policy
	keyring    []releasecheck.TrustedKey
	token      string
}

func newDefaultReleaseClient(keyring []releasecheck.TrustedKey) *releaseClient {
	policy := safehttp.Policy{
		AllowedOrigins: defaultAllowedOrigins,
		AllowedSchemes: []string{"https"},
		ErrorPrefix:    "desktop-update",
	}
	token := ""
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			token = v
			break
		}
	}
	return &releaseClient{
		repository: releaseRepository,
		apiBase:    defaultGitHubAPI,
		webBase:    defaultGitHubWeb,
		policy:     policy,
		keyring:    keyring,
		token:      token,
		httpClient: safehttp.NewClient(safehttp.ClientOptions{
			Policy:       policy,
			Timeout:      runtimepolicy.UpdateHTTPTimeout,
			MaxRedirects: 10,
		}),
	}
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	URL                string `json:"url"`
}

type checkOutcome struct {
	Release  *ReleaseInfo // nil means up to date (or 304 not modified)
	ETag     string
	NotMod   bool
	UpToDate bool
}

func (c *releaseClient) check(ctx context.Context, currentVersion string, channel Channel, target Target, etag string) (checkOutcome, error) {
	assetNameFor := func(tag string) (string, error) {
		return expectedAssetName(target.Kind, tag, target.GOOS, target.GOARCH)
	}
	var rel *ghRelease
	var nextETag string
	var err error
	if channel == ChannelPrerelease {
		rel, err = c.fetchLatestIncludingPrerelease(ctx)
		if err != nil {
			return checkOutcome{}, err
		}
	} else {
		rel, nextETag, err = c.fetchLatestStableAPI(ctx, etag)
		if errors.Is(err, errNotModified) {
			return checkOutcome{ETag: etag, NotMod: true, UpToDate: true}, nil
		}
		if errors.Is(err, errRateLimited) {
			tag, redirErr := c.fetchLatestTagRedirect(ctx)
			if redirErr != nil {
				return checkOutcome{}, redirErr
			}
			rel = &ghRelease{
				TagName: tag,
				HTMLURL: c.webBase + "/" + c.repository + "/releases/tag/" + tag,
			}
		} else if err != nil {
			return checkOutcome{}, err
		}
	}
	if rel == nil || strings.TrimSpace(rel.TagName) == "" {
		return checkOutcome{ETag: nextETag, UpToDate: true}, nil
	}
	tag, err := releasever.ValidateTag(rel.TagName)
	if err != nil {
		return checkOutcome{}, err
	}
	if releasever.IsRelease(currentVersion) && releasever.Compare(releasever.Plain(currentVersion), releasever.Plain(tag)) >= 0 {
		return checkOutcome{ETag: nextETag, UpToDate: true}, nil
	}
	assetName, err := assetNameFor(tag)
	if err != nil {
		return checkOutcome{}, err
	}
	assetURL := c.releaseAssetURL(tag, assetName)
	var assetSize int64
	checksumsURL := c.releaseAssetURL(tag, "checksums.txt")
	sigURL := c.releaseAssetURL(tag, "checksums.txt.sig")
	if len(rel.Assets) > 0 {
		foundAsset := false
		for _, a := range rel.Assets {
			switch a.Name {
			case assetName:
				foundAsset = true
				assetSize = a.Size
				if c.token != "" && strings.TrimSpace(a.URL) != "" {
					assetURL = a.URL
				} else if strings.TrimSpace(a.BrowserDownloadURL) != "" {
					assetURL = a.BrowserDownloadURL
				}
			case "checksums.txt":
				if c.token != "" && strings.TrimSpace(a.URL) != "" {
					checksumsURL = a.URL
				} else if strings.TrimSpace(a.BrowserDownloadURL) != "" {
					checksumsURL = a.BrowserDownloadURL
				}
			case "checksums.txt.sig":
				if c.token != "" && strings.TrimSpace(a.URL) != "" {
					sigURL = a.URL
				} else if strings.TrimSpace(a.BrowserDownloadURL) != "" {
					sigURL = a.BrowserDownloadURL
				}
			}
		}
		if !foundAsset {
			return checkOutcome{}, fmt.Errorf("release %s does not include %s", tag, assetName)
		}
	}

	// Only verify signature during check when target can actually apply updates
	// and a keyring is configured; dev builds can still read the latest tag.
	var digest string
	var keyID string
	if target.CanUpdate {
		if len(c.keyring) == 0 {
			return checkOutcome{}, releasecheck.ErrNoTrustedKeys
		}
		digest, keyID, err = c.fetchAndVerifyManifest(ctx, checksumsURL, sigURL, assetName)
		if err != nil {
			return checkOutcome{}, err
		}
	}

	notes := truncateReleaseNotes(rel.Body, runtimepolicy.UpdateMaxReleaseNoteLen)
	relChannel := ChannelStable
	if rel.Prerelease || releasever.IsPrerelease(tag) {
		relChannel = ChannelPrerelease
	}
	htmlURL := strings.TrimSpace(rel.HTMLURL)
	if htmlURL == "" {
		htmlURL = c.webBase + "/" + c.repository + "/releases/tag/" + tag
	}
	return checkOutcome{
		ETag: nextETag,
		Release: &ReleaseInfo{
			Tag:         tag,
			Version:     releasever.Plain(tag),
			Channel:     relChannel,
			Notes:       notes,
			AssetName:   assetName,
			AssetURL:    assetURL,
			AssetSize:   assetSize,
			SHA256:      digest,
			KeyID:       keyID,
			HTMLURL:     htmlURL,
			PublishedAt: rel.PublishedAt,
		},
	}, nil
}

func (c *releaseClient) fetchAndVerifyManifest(ctx context.Context, checksumsURL, sigURL, assetName string) (string, string, error) {
	checksumsBytes, err := c.fetchBoundedBytes(ctx, checksumsURL, runtimepolicy.UpdateMaxMetadataBytes, "application/octet-stream")
	if err != nil {
		return "", "", fmt.Errorf("fetch checksums.txt: %w", err)
	}
	sigBytes, err := c.fetchBoundedBytes(ctx, sigURL, runtimepolicy.UpdateMaxMetadataBytes, "application/octet-stream")
	if err != nil {
		return "", "", fmt.Errorf("fetch checksums.txt.sig: %w", err)
	}
	keyID, err := releasecheck.VerifySignature(checksumsBytes, sigBytes, c.keyring)
	if err != nil {
		return "", "", err
	}
	entries, err := releasecheck.ParseChecksums(checksumsBytes)
	if err != nil {
		return "", "", err
	}
	digest, ok := entries[assetName]
	if !ok {
		return "", "", fmt.Errorf("checksum entry missing for %s", assetName)
	}
	return digest, keyID, nil
}

func (c *releaseClient) fetchLatestStableAPI(ctx context.Context, etag string) (*ghRelease, string, error) {
	endpoint := c.apiBase + "/repos/" + c.repository + "/releases/latest"
	if err := c.policy.AllowURL(endpoint); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", buildinfo.WebUserAgent())
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if etag = strings.TrimSpace(etag); etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, errNotModified
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, "", errRateLimited
	case http.StatusOK:
	default:
		return nil, "", fmt.Errorf("check latest release: HTTP %d", resp.StatusCode)
	}
	body, err := readBounded(resp.Body, runtimepolicy.UpdateMaxMetadataBytes)
	if err != nil {
		return nil, "", fmt.Errorf("read latest release: %w", err)
	}
	var rel ghRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, "", fmt.Errorf("decode latest release: %w", err)
	}
	return &rel, strings.TrimSpace(resp.Header.Get("ETag")), nil
}

func (c *releaseClient) fetchLatestIncludingPrerelease(ctx context.Context) (*ghRelease, error) {
	endpoint := c.apiBase + "/repos/" + c.repository + "/releases?per_page=10"
	if err := c.policy.AllowURL(endpoint); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", buildinfo.WebUserAgent())
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list releases: HTTP %d", resp.StatusCode)
	}
	body, err := readBounded(resp.Body, runtimepolicy.UpdateMaxMetadataBytes)
	if err != nil {
		return nil, fmt.Errorf("read releases: %w", err)
	}
	var list []ghRelease
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("decode releases: %w", err)
	}
	var best *ghRelease
	for i := range list {
		item := &list[i]
		if item.Draft {
			continue
		}
		if _, err := releasever.ValidateTag(item.TagName); err != nil {
			continue
		}
		if best == nil || releasever.Compare(releasever.Plain(item.TagName), releasever.Plain(best.TagName)) > 0 {
			best = item
		}
	}
	return best, nil
}

func (c *releaseClient) fetchLatestTagRedirect(ctx context.Context) (string, error) {
	endpoint := c.webBase + "/" + c.repository + "/releases/latest"
	if err := c.policy.AllowURL(endpoint); err != nil {
		return "", err
	}
	noRedirect := *c.httpClient
	noRedirect.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", buildinfo.WebUserAgent())
	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", fmt.Errorf("resolve latest release redirect: %w", err)
	}
	defer resp.Body.Close()
	location := strings.TrimSpace(resp.Header.Get("Location"))
	prefix := c.webBase + "/" + c.repository + "/releases/tag/"
	if !strings.HasPrefix(location, prefix) {
		return "", fmt.Errorf("unexpected latest release redirect: %q", location)
	}
	tag := strings.TrimSpace(strings.TrimPrefix(location, prefix))
	return releasever.ValidateTag(tag)
}

func (c *releaseClient) releaseAssetURL(tag, asset string) string {
	return c.webBase + "/" + c.repository + "/releases/download/" + tag + "/" + asset
}

func (c *releaseClient) fetchBoundedBytes(ctx context.Context, urlStr string, maxBytes int64, accept string) ([]byte, error) {
	if err := c.policy.AllowURL(urlStr); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", buildinfo.WebUserAgent())
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return readBounded(resp.Body, maxBytes)
}

func (c *releaseClient) downloadAsset(
	ctx context.Context,
	urlStr string,
	dest string,
	maxBytes int64,
	expectedSHA256 string,
	expectedSize int64,
	onProgress func(written, total int64),
) error {
	if err := c.policy.AllowURL(urlStr); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", buildinfo.WebUserAgent())
	req.Header.Set("Accept", "application/octet-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download archive: HTTP %d", resp.StatusCode)
	}
	total := expectedSize
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp archive: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	hasher := sha256.New()
	buf := make([]byte, 64*1024)
	var written int64
	lastReport := time.Time{}
	lastPct := -1
	for {
		if err := ctx.Err(); err != nil {
			_ = tmp.Close()
			return err
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxBytes {
				_ = tmp.Close()
				return fmt.Errorf("download exceeds %d bytes", maxBytes)
			}
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				_ = tmp.Close()
				return fmt.Errorf("write archive: %w", werr)
			}
			_, _ = hasher.Write(buf[:n])
			if onProgress != nil {
				now := time.Now()
				pct := -1
				if total > 0 {
					pct = int((written * 100) / total)
				}
				if lastReport.IsZero() || now.Sub(lastReport) >= runtimepolicy.UpdateProgressThrottle || (pct >= 0 && pct != lastPct) || rerr == io.EOF {
					lastReport = now
					lastPct = pct
					onProgress(written, total)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = tmp.Close()
			return fmt.Errorf("read archive: %w", rerr)
		}
	}
	if expectedSize > 0 && written != expectedSize {
		_ = tmp.Close()
		return fmt.Errorf("archive size mismatch: got %d, want %d", written, expectedSize)
	}
	if !releasecheck.VerifyDigestConstantTime(hasher.Sum(nil), expectedSHA256) {
		_ = tmp.Close()
		return errors.New("downloaded archive SHA-256 mismatch")
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, dest)
}

func readBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("response exceeds %d bytes", maxBytes)
	}
	return data, nil
}

func truncateReleaseNotes(raw string, maxBytes int) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= maxBytes {
		return trimmed
	}
	cut := trimmed[:maxBytes]
	// Avoid splitting a multi-byte UTF-8 rune.
	for len(cut) > 0 && (cut[len(cut)-1]&0xC0) == 0x80 {
		cut = cut[:len(cut)-1]
	}
	return strings.TrimSpace(cut) + "\n…"
}
