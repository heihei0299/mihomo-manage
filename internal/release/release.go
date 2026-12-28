// Package release implements the GitHub-compatible release source: URLs,
// downloads, checksums, version listing, and checksum verification.
package release

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var defaultTemplate = "https://github.com/MetaCubeX/mihomo/releases/download/{version}/mihomo-{os}-{arch}-{version}.gz"

func newClient() *http.Client {
	transport := &http.Transport{Proxy: nil}
	if p := os.Getenv("MIHOMO_DOWNLOAD_PROXY"); p != "" {
		if parsed, err := url.Parse(p); err == nil {
			transport.Proxy = http.ProxyURL(parsed)
		}
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Minute}
}

// Version is one selectable release tag.
type Version struct {
	Tag string
}

// URL returns the asset download URL for goos, goarch, and version.
func URL(goos, goarch, version string) string {
	tmpl := os.Getenv("MIHOMO_RELEASE_URL")
	if tmpl == "" {
		if goos == "windows" {
			arch := goarch
			if arch == "amd64" {
				arch = "amd64-v1"
			}
			return fmt.Sprintf("https://github.com/MetaCubeX/mihomo/releases/download/%s/mihomo-windows-%s-%s.zip", version, arch, version)
		}
		tmpl = defaultTemplate
	}
	return strings.NewReplacer("{os}", goos, "{arch}", goarch, "{version}", version).Replace(tmpl)
}

// ChecksumURL returns the configured mirror checksum URL, or "" when no
// checksum template is configured.
func ChecksumURL(version, assetName string) string {
	tmpl := os.Getenv("MIHOMO_RELEASE_CHECKSUM_URL")
	if tmpl == "" {
		return ""
	}
	return strings.NewReplacer("{version}", version, "{asset}", assetName).Replace(tmpl)
}

// Source is the release retrieval seam consumed above this package.
type Source interface {
	Download(ctx context.Context, url, dest string) error
	ExpectedChecksum(ctx context.Context, owner, repo, version, assetName string) (string, error)
	ListVersions(ctx context.Context, owner, repo string, limit int) ([]Version, error)
	LatestVersion(ctx context.Context, owner, repo string) (string, error)
}

// Remote is the production release adapter. prepare runs after the destination
// file is created and before content is written, so the caller can apply
// ownership and platform permissions.
type Remote struct {
	prepare func(path string) error
	client  *http.Client
}

// NewSource returns a release adapter using prepare for each downloaded file.
func NewSource(prepare func(path string) error) *Remote {
	return &Remote{prepare: prepare, client: newClient()}
}

func (s *Remote) httpClient() *http.Client {
	if s.client != nil {
		return s.client
	}
	return newClient()
}

// getJSON performs a GitHub API GET and decodes the JSON response into dst.
func (s *Remote) getJSON(ctx context.Context, rawURL string, dst any, label string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("fetching %s: %w", label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("decoding %s: %w", label, err)
	}
	return nil
}

func (s *Remote) Download(ctx context.Context, rawURL, dest string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: status %d", rawURL, resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("creating directory for %s: %w", dest, err)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("creating %s: %w", dest, err)
	}
	defer out.Close()
	if s.prepare != nil {
		if err := s.prepare(dest); err != nil {
			return err
		}
	}
	if err := out.Chmod(0600); err != nil {
		return fmt.Errorf("protecting %s: %w", dest, err)
	}
	if err := out.Truncate(0); err != nil {
		return fmt.Errorf("preparing %s: %w", dest, err)
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		os.Remove(dest)
		return fmt.Errorf("writing %s: %w", dest, err)
	}
	return nil
}

func (s *Remote) ExpectedChecksum(ctx context.Context, owner, repo, version, assetName string) (string, error) {
	if os.Getenv("MIHOMO_RELEASE_URL") != "" {
		checksumURL := ChecksumURL(version, assetName)
		if checksumURL == "" {
			return "", fmt.Errorf("MIHOMO_RELEASE_CHECKSUM_URL is required with MIHOMO_RELEASE_URL")
		}
		data, err := s.fetchChecksumURL(ctx, checksumURL)
		if err != nil {
			return "", err
		}
		return NormalizeChecksum(string(data), assetName)
	}

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", owner, repo, version)
	var release struct {
		Assets []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := s.getJSON(ctx, apiURL, &release, "release checksum"); err != nil {
		return "", err
	}
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			return NormalizeChecksum(asset.Digest, assetName)
		}
	}
	return "", fmt.Errorf("release asset %s has no checksum", assetName)
}

func (s *Remote) fetchChecksumURL(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating checksum request: %w", err)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading checksum: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading checksum: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading checksum: %w", err)
	}
	return data, nil
}

func (s *Remote) ListVersions(ctx context.Context, owner, repo string, limit int) ([]Version, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases?per_page=%d", owner, repo, limit)
	var releases []struct {
		TagName string `json:"tag_name"`
	}
	if err := s.getJSON(ctx, url, &releases, "releases"); err != nil {
		return nil, err
	}
	tags := make([]string, 0, len(releases))
	for _, r := range releases {
		tags = append(tags, r.TagName)
	}
	return versionTags(tags, limit), nil
}

// versionTags keeps release tags that can be used as upgrade targets. GitHub's
// releases endpoint also exposes rolling tags such as "Prerelease-Alpha", which
// are not version numbers and must not be offered by the versions command.
func versionTags(tags []string, limit int) []Version {
	versions := make([]Version, 0, len(tags))
	for _, tag := range tags {
		if !isVersionTag(tag) {
			continue
		}
		versions = append(versions, Version{Tag: tag})
		if limit > 0 && len(versions) >= limit {
			break
		}
	}
	return versions
}

func isVersionTag(tag string) bool {
	return len(tag) >= 2 && tag[0] == 'v' && tag[1] >= '0' && tag[1] <= '9'
}

func (s *Remote) LatestVersion(ctx context.Context, owner, repo string) (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo)
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := s.getJSON(ctx, url, &release, "latest release"); err != nil {
		return "", err
	}
	return release.TagName, nil
}

// NormalizeChecksum extracts a valid lowercase SHA-256 checksum for assetName.
func NormalizeChecksum(raw, assetName string) (string, error) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) > 1 {
			name := strings.TrimPrefix(fields[1], "*")
			if name != assetName {
				continue
			}
		}
		candidate := strings.TrimPrefix(fields[0], "sha256:")
		if len(candidate) != 64 {
			continue
		}
		decoded, err := hex.DecodeString(candidate)
		if err != nil || len(decoded) != 32 {
			continue
		}
		return strings.ToLower(candidate), nil
	}
	return "", fmt.Errorf("checksum for %s not found or invalid", assetName)
}
