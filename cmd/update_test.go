package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseAssetName(t *testing.T) {
	for _, test := range []struct{ os, arch, want string }{
		{"linux", "amd64", "xsh-linux-amd64"},
		{"darwin", "arm64", "xsh-darwin-arm64"},
		{"windows", "amd64", "xsh-windows-amd64.exe"},
	} {
		got, err := releaseAssetName(test.os, test.arch)
		if err != nil || got != test.want {
			t.Fatalf("releaseAssetName(%q, %q) = %q, %v", test.os, test.arch, got, err)
		}
	}
	if _, err := releaseAssetName("freebsd", "amd64"); err == nil {
		t.Fatal("unsupported platform accepted")
	}
}

func TestCompareReleaseVersions(t *testing.T) {
	for _, test := range []struct {
		current, latest string
		want            int
	}{
		{"0.1.1", "v0.1.2", -1},
		{"v0.1.1", "0.1.1", 0},
		{"0.2.0", "v0.1.9", 1},
		{"dev", "v0.1.1", -1},
	} {
		got, err := compareReleaseVersions(test.current, test.latest)
		if err != nil || got != test.want {
			t.Fatalf("compareReleaseVersions(%q, %q) = %d, %v", test.current, test.latest, got, err)
		}
	}
	if _, err := compareReleaseVersions("0.1.1", "latest"); err == nil {
		t.Fatal("invalid release tag accepted")
	}
}

func TestResolveLatestTagFiltersLegacyTag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"name":"latest"},{"name":"v0.1.9"},{"name":"v0.2.0"},{"name":"not-a-version"}]`)
	}))
	defer server.Close()
	oldGay, oldHub := gitGayTagsURL, gitHubTagsURL
	gitHubTagsURL, gitGayTagsURL = server.URL, "http://127.0.0.1:1/unused"
	t.Cleanup(func() { gitGayTagsURL, gitHubTagsURL = oldGay, oldHub })

	tag, source, err := resolveLatestTag(context.Background(), server.Client())
	if err != nil || tag != "v0.2.0" || source != "github.com" {
		t.Fatalf("resolveLatestTag() = %q, %q, %v; want v0.2.0 from github.com", tag, source, err)
	}
}

func TestResolveLatestTagFallsBackToGitGay(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer hub.Close()
	gay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"name":"latest"},{"name":"v0.3.0"}]`)
	}))
	defer gay.Close()
	oldGay, oldHub := gitGayTagsURL, gitHubTagsURL
	gitHubTagsURL, gitGayTagsURL = hub.URL, gay.URL
	t.Cleanup(func() { gitGayTagsURL, gitHubTagsURL = oldGay, oldHub })

	tag, source, err := resolveLatestTag(context.Background(), gay.Client())
	if err != nil || tag != "v0.3.0" || source != "git.gay" {
		t.Fatalf("resolveLatestTag() = %q, %q, %v; want v0.3.0 from git.gay fallback", tag, source, err)
	}
}

func TestValidateReleaseAssetURL(t *testing.T) {
	for _, test := range []struct {
		name string
		url  string
		want bool
	}{
		{"gitgay", "https://git.gay/starbyte/xsh/releases/download/v0.2.1/xsh-linux-amd64", true},
		{"github", "https://github.com/benoitpetit/xsh/releases/download/v0.2.1/xsh-linux-amd64", true},
		{"untrusted-host", "https://example.org/xsh-linux-amd64", false},
		{"wrong-tag", "https://github.com/benoitpetit/xsh/releases/download/v0.2.0/xsh-linux-amd64", false},
		{"query", "https://github.com/benoitpetit/xsh/releases/download/v0.2.1/xsh-linux-amd64?x=1", false},
		{"fragment", "https://github.com/benoitpetit/xsh/releases/download/v0.2.1/xsh-linux-amd64#x", false},
	} {
		err := validateReleaseAssetURL(test.url, "v0.2.1", "xsh-linux-amd64")
		if test.want && err != nil {
			t.Errorf("%s: unexpected error: %v", test.name, err)
		}
		if !test.want && err == nil {
			t.Errorf("%s: untrusted URL accepted", test.name)
		}
	}
}

func TestParseChecksumManifest(t *testing.T) {
	manifest := strings.Join([]string{
		strings.Repeat("a", 64) + "  xsh-linux-amd64",
		strings.Repeat("b", 64) + "  xsh-windows-amd64.exe",
	}, "\n")
	got, err := parseChecksumManifest(manifest)
	if err != nil || len(got) != 2 || got["xsh-linux-amd64"] != strings.Repeat("a", 64) {
		t.Fatalf("parseChecksumManifest() = %#v, %v", got, err)
	}
	if _, err := parseChecksumManifest("nothex  xsh-linux-amd64"); err == nil {
		t.Fatal("malformed digest accepted")
	}
}

func TestSelectReleaseAsset(t *testing.T) {
	release := releaseInfo{TagName: "v0.1.2"}
	release.Assets = []releaseAssetAPI{{
		Name:               "xsh-linux-amd64",
		BrowserDownloadURL: "https://github.com/benoitpetit/xsh/releases/download/v0.1.2/xsh-linux-amd64",
		Size:               42,
	}}
	checksums := map[string]string{"xsh-linux-amd64": strings.Repeat("a", 64)}
	if asset, err := selectReleaseAsset(release, checksums, "linux", "amd64"); err != nil || asset.Size != 42 {
		t.Fatalf("selectReleaseAsset() = %#v, %v", asset, err)
	}
	delete(checksums, "xsh-linux-amd64")
	if _, err := selectReleaseAsset(release, checksums, "linux", "amd64"); err == nil {
		t.Fatal("missing checksum accepted")
	}
	checksums["xsh-linux-amd64"] = strings.Repeat("a", 64)
	release.Assets[0].BrowserDownloadURL = "https://example.org/xsh-linux-amd64"
	if _, err := selectReleaseAsset(release, checksums, "linux", "amd64"); err == nil {
		t.Fatal("untrusted asset URL accepted")
	}
}

func TestFetchReleaseByTag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/tags/v0.1.2" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v0.1.2","assets":[{"name":"checksums.txt","browser_download_url":"https://github.com/benoitpetit/xsh/releases/download/v0.1.2/checksums.txt","size":10}]}`)
	}))
	defer server.Close()
	release, err := fetchReleaseByTag(context.Background(), server.Client(), server.URL, "v0.1.2")
	if err != nil || release.TagName != "v0.1.2" || len(release.Assets) != 1 || release.Assets[0].Name != "checksums.txt" {
		t.Fatalf("fetchReleaseByTag() = %#v, %v", release, err)
	}
}

func TestInstallReleaseAssetVerifiesBeforeReplacement(t *testing.T) {
	content := []byte("new executable")
	sum := sha256.Sum256(content)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(content)
	}))
	defer server.Close()
	dir := t.TempDir()
	executable := filepath.Join(dir, "xsh")
	if err := os.WriteFile(executable, []byte("old executable"), 0755); err != nil {
		t.Fatal(err)
	}
	asset := releaseAsset{URL: server.URL, Size: int64(len(content)), Digest: hex.EncodeToString(sum[:])}
	asset.Digest = strings.Repeat("0", 64)
	if err := installReleaseAsset(context.Background(), server.Client(), asset, executable, "linux"); err == nil {
		t.Fatal("tampered download accepted")
	}
	got, err := os.ReadFile(executable)
	if err != nil || string(got) != "old executable" {
		t.Fatalf("executable after failed update = %q, %v", got, err)
	}
	asset.Digest = hex.EncodeToString(sum[:])
	if err := installReleaseAsset(context.Background(), server.Client(), asset, executable, "linux"); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(executable)
	if err != nil || string(got) != string(content) {
		t.Fatalf("updated executable = %q, %v", got, err)
	}
}
