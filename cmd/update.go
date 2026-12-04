package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const gitGayAPIBase = "https://git.gay/api/v1/repos/starbyte/xsh"
const gitHubAPIBase = "https://api.github.com/repos/benoitpetit/xsh"
const maxReleaseMetadata = 2 << 20
const maxBinarySize = 200 << 20

var gitGayTagsURL = gitGayAPIBase + "/tags?per_page=100"
var gitHubTagsURL = gitHubAPIBase + "/tags?per_page=100"

var releaseVersionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

type tagInfo struct {
	Name string `json:"name"`
}

type releaseAssetAPI struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
	Size               int64  `json:"size"`
}

type releaseInfo struct {
	TagName    string            `json:"tag_name"`
	Draft      bool              `json:"draft"`
	Prerelease bool              `json:"prerelease"`
	Assets     []releaseAssetAPI `json:"assets"`
}

type releaseAsset struct {
	Name   string
	URL    string
	Digest string
	Size   int64
}

func releaseAssetName(goos, goarch string) (string, error) {
	if goos != "linux" && goos != "darwin" && goos != "windows" {
		return "", fmt.Errorf("no xsh release for %s/%s", goos, goarch)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return "", fmt.Errorf("no xsh release for %s/%s", goos, goarch)
	}
	name := "xsh-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name, nil
}

func compareReleaseVersions(current, latest string) (int, error) {
	currentParts := releaseVersionPattern.FindStringSubmatch(current)
	latestParts := releaseVersionPattern.FindStringSubmatch(latest)
	if len(latestParts) == 0 {
		return 0, fmt.Errorf("invalid release version %q", latest)
	}
	if len(currentParts) == 0 { // Local and development builds can still update.
		return -1, nil
	}
	for i := 1; i <= 3; i++ {
		a, errA := strconv.ParseUint(currentParts[i], 10, 64)
		b, errB := strconv.ParseUint(latestParts[i], 10, 64)
		if errA != nil || errB != nil {
			return 0, errors.New("release version component is too large")
		}
		if a < b {
			return -1, nil
		}
		if a > b {
			return 1, nil
		}
	}
	return 0, nil
}

func fetchJSON(ctx context.Context, client *http.Client, address string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "xsh-updater/"+Version)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", address, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: HTTP %d", address, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxReleaseMetadata)).Decode(target); err != nil {
		return fmt.Errorf("decode %s: %w", address, err)
	}
	return nil
}

func fetchTags(ctx context.Context, client *http.Client, address string) ([]tagInfo, error) {
	var tags []tagInfo
	if err := fetchJSON(ctx, client, address, &tags); err != nil {
		return nil, err
	}
	return tags, nil
}

// resolveLatestTag returns the highest stable semver tag and the host that
// answered: GitHub first, git.gay as fallback.
func resolveLatestTag(ctx context.Context, client *http.Client) (string, string, error) {
	endpoints := []struct {
		url, source string
	}{
		{gitHubTagsURL, "github.com"},
		{gitGayTagsURL, "git.gay"},
	}
	for _, endpoint := range endpoints {
		tags, err := fetchTags(ctx, client, endpoint.url)
		if err != nil {
			continue
		}
		best := ""
		for _, tag := range tags {
			if _, err := compareReleaseVersions("0.0.0", tag.Name); err != nil {
				continue // Ignore "latest" and other non-semver tags.
			}
			if best == "" {
				best = tag.Name
				continue
			}
			if comparison, err := compareReleaseVersions(best, tag.Name); err == nil && comparison < 0 {
				best = tag.Name
			}
		}
		if best != "" {
			return best, endpoint.source, nil
		}
	}
	return "", "", errors.New("no stable release found on git.gay or GitHub")
}

func fetchReleaseByTag(ctx context.Context, client *http.Client, baseURL, tag string) (releaseInfo, error) {
	var release releaseInfo
	address := baseURL + "/releases/tags/" + url.PathEscape(tag)
	if err := fetchJSON(ctx, client, address, &release); err != nil {
		return releaseInfo{}, err
	}
	return release, nil
}

func parseChecksumManifest(contents string) (map[string]string, error) {
	checksums := make(map[string]string)
	for _, line := range strings.Split(contents, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != 64 {
			return nil, fmt.Errorf("invalid checksum line %q", line)
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return nil, fmt.Errorf("invalid SHA-256 digest for %s: %w", fields[1], err)
		}
		checksums[fields[1]] = strings.ToLower(fields[0])
	}
	if len(checksums) == 0 {
		return nil, errors.New("empty checksum manifest")
	}
	return checksums, nil
}

func validateReleaseAssetURL(rawURL, tag, name string) error {
	address, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	allowed := map[string]string{
		"git.gay":    "/starbyte/xsh/releases/download/" + tag + "/" + name,
		"github.com": "/benoitpetit/xsh/releases/download/" + tag + "/" + name,
	}
	path, ok := allowed[address.Host]
	if !ok || address.Scheme != "https" || address.RawQuery != "" || address.Fragment != "" || address.Path != path {
		return fmt.Errorf("invalid release URL for %s", name)
	}
	return nil
}

func selectReleaseAsset(release releaseInfo, checksums map[string]string, goos, goarch string) (releaseAsset, error) {
	if release.Draft || release.Prerelease {
		return releaseAsset{}, errors.New("latest release is not stable")
	}
	if _, err := compareReleaseVersions("0.0.0", release.TagName); err != nil {
		return releaseAsset{}, err
	}
	name, err := releaseAssetName(goos, goarch)
	if err != nil {
		return releaseAsset{}, err
	}
	for _, candidate := range release.Assets {
		if candidate.Name != name {
			continue
		}
		if err := validateReleaseAssetURL(candidate.BrowserDownloadURL, release.TagName, name); err != nil {
			return releaseAsset{}, err
		}
		digest, ok := checksums[name]
		if !ok {
			address, _ := url.Parse(candidate.BrowserDownloadURL)
			if address.Host != "github.com" || !strings.HasPrefix(candidate.Digest, "sha256:") {
				return releaseAsset{}, fmt.Errorf("missing SHA-256 digest for %s", name)
			}
			digest = strings.TrimPrefix(candidate.Digest, "sha256:")
		}
		if len(digest) != 64 {
			return releaseAsset{}, fmt.Errorf("invalid SHA-256 digest for %s", name)
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return releaseAsset{}, fmt.Errorf("invalid SHA-256 digest for %s: %w", name, err)
		}
		if candidate.Size <= 0 || candidate.Size > maxBinarySize {
			return releaseAsset{}, fmt.Errorf("invalid release size for %s", name)
		}
		return releaseAsset{Name: name, URL: candidate.BrowserDownloadURL, Digest: digest, Size: candidate.Size}, nil
	}
	return releaseAsset{}, fmt.Errorf("release %s has no binary for %s/%s", release.TagName, goos, goarch)
}

func fetchChecksums(ctx context.Context, client *http.Client, release releaseInfo) (map[string]string, error) {
	for _, candidate := range release.Assets {
		if candidate.Name != "checksums.txt" {
			continue
		}
		if err := validateReleaseAssetURL(candidate.BrowserDownloadURL, release.TagName, "checksums.txt"); err != nil {
			return nil, err
		}
		if candidate.Size <= 0 || candidate.Size > maxReleaseMetadata {
			return nil, errors.New("invalid checksum manifest size")
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate.BrowserDownloadURL, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("User-Agent", "xsh-updater/"+Version)
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch checksums: HTTP %d", response.StatusCode)
		}
		contents, err := io.ReadAll(io.LimitReader(response.Body, candidate.Size+1))
		if err != nil {
			return nil, err
		}
		if int64(len(contents)) != candidate.Size {
			return nil, errors.New("checksum manifest size mismatch")
		}
		return parseChecksumManifest(string(contents))
	}
	return nil, errors.New("release has no checksums.txt manifest")
}

func releaseHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return errors.New("unsafe release redirect")
			}
			return nil
		},
	}
}

func downloadReleaseAsset(ctx context.Context, client *http.Client, asset releaseAsset, target string) (err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "xsh-updater/"+Version)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download release: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download release: HTTP %d", response.StatusCode)
	}
	if response.ContentLength > asset.Size {
		return errors.New("release download exceeds advertised size")
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, asset.Size+1))
	if err != nil {
		return err
	}
	if n != asset.Size {
		return fmt.Errorf("release download size mismatch: got %d, want %d", n, asset.Size)
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), asset.Digest) {
		return errors.New("release SHA-256 digest mismatch")
	}
	if err := file.Chmod(0755); err != nil {
		return err
	}
	return file.Sync()
}

func installReleaseAsset(ctx context.Context, client *http.Client, asset releaseAsset, executable, goos string) error {
	// Staging beside the executable keeps the final rename on the same filesystem.
	staged, err := os.CreateTemp(filepath.Dir(executable), ".xsh-update-*")
	if err != nil {
		return fmt.Errorf("stage update beside %s: %w", executable, err)
	}
	stagedPath := staged.Name()
	staged.Close()
	defer os.Remove(stagedPath)
	if err := downloadReleaseAsset(ctx, client, asset, stagedPath); err != nil {
		return err
	}
	if goos != "windows" {
		return os.Rename(stagedPath, executable)
	}
	// Windows keeps the running executable open. Move it aside, then place the
	// verified binary at its path; restore it if the second rename fails.
	backup := executable + ".old"
	if _, err := os.Stat(backup); err == nil {
		if err := os.Remove(backup); err != nil {
			return fmt.Errorf("remove stale backup %s: %w", backup, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(executable, backup); err != nil {
		return fmt.Errorf("move running executable: %w", err)
	}
	if err := os.Rename(stagedPath, executable); err != nil {
		if restoreErr := os.Rename(backup, executable); restoreErr != nil {
			return fmt.Errorf("install update: %w (restore failed: %v; original at %s)", err, restoreErr, backup)
		}
		return fmt.Errorf("install update: %w", err)
	}
	_ = os.Remove(backup) // May remain locked until this process exits.
	return nil
}

var updateCheckOnly bool

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update xsh to the latest compatible release",
	Long:  "Download the latest stable xsh release for this operating system and architecture, verify its SHA-256 digest, and replace the current executable.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, err := releaseAssetName(runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return err
		}
		client := releaseHTTPClient()
		tag, source, err := resolveLatestTag(cmd.Context(), client)
		if err != nil {
			return err
		}
		source = "github.com"
		release, err := fetchReleaseByTag(cmd.Context(), client, gitHubAPIBase, tag)
		if err != nil {
			source = "git.gay"
			release, err = fetchReleaseByTag(cmd.Context(), client, gitGayAPIBase, tag)
			if err != nil {
				return err
			}
		}
		checksums, err := fetchChecksums(cmd.Context(), client, release)
		if err != nil {
			return err
		}
		asset, err := selectReleaseAsset(release, checksums, runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return err
		}
		comparison, err := compareReleaseVersions(Version, release.TagName)
		if err != nil {
			return err
		}
		status := "available"
		if comparison >= 0 {
			status = "up-to-date"
		}
		if status == "available" && !updateCheckOnly {
			executable, err := os.Executable()
			if err != nil {
				return err
			}
			executable, err = filepath.EvalSymlinks(executable)
			if err != nil {
				return err
			}
			if err := installReleaseAsset(cmd.Context(), client, asset, executable, runtime.GOOS); err != nil {
				return fmt.Errorf("update %s: %w", name, err)
			}
			status = "updated"
		}
		return output(map[string]string{"status": status, "current_version": Version, "latest_version": release.TagName, "asset": name, "source": source}, func() {
			_, _ = fmt.Fprintf(runtimeOutput(), "xsh %s: %s → %s (%s, via %s)\n", status, Version, release.TagName, name, source)
		})
	},
}

func init() {
	rootCmd.AddCommand(updateCmd)
	updateCmd.Flags().BoolVar(&updateCheckOnly, "check", false, "Check the latest compatible release without installing it")
}
