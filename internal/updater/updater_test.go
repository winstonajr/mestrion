package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/i18n"
)

func TestFetchLatest(t *testing.T) {
	setUpdaterTestLanguage(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("User-Agent"); got != "mestrion-updater" {
			t.Errorf("User-Agent = %q, want mestrion-updater", got)
		}
		_, _ = w.Write([]byte(`{"tag_name":"v9.8.7","assets":[{"name":"archive","browser_download_url":"https://github.com/archive"}]}`))
	}))
	defer server.Close()

	release, err := fetchLatest(context.Background(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if release.TagName != "v9.8.7" || len(release.Assets) != 1 || release.Assets[0].Name != "archive" {
		t.Fatalf("release = %+v", release)
	}
}

func TestFetchLatestRejectsBadResponses(t *testing.T) {
	setUpdaterTestLanguage(t)
	tests := []struct {
		name       string
		status     int
		body       string
		wantErrSub string
	}{
		{name: "http error", status: http.StatusServiceUnavailable, body: "down", wantErrSub: "HTTP 503"},
		{name: "invalid JSON", status: http.StatusOK, body: "{", wantErrSub: "decode"},
		{name: "missing tag", status: http.StatusOK, body: `{}`, wantErrSub: "empty release tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			_, err := fetchLatest(context.Background(), server.Client(), server.URL)
			if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
				t.Fatalf("fetchLatest() error = %v, want substring %q", err, tt.wantErrSub)
			}
		})
	}
}

func TestAssetNames(t *testing.T) {
	setUpdaterTestLanguage(t)
	tests := []struct {
		name          string
		goos          string
		goarch        string
		wantArchive   string
		wantChecksums string
		wantErr       bool
		tag           string
	}{
		{name: "linux", goos: "linux", goarch: "amd64", wantArchive: "mestrion_1.2.3_linux_amd64.tar.gz", wantChecksums: "mestrion_1.2.3_checksums.txt"},
		{name: "macOS", goos: "darwin", goarch: "arm64", wantArchive: "mestrion_1.2.3_darwin_arm64.tar.gz", wantChecksums: "mestrion_1.2.3_checksums.txt"},
		{name: "Windows", goos: "windows", goarch: "arm64", wantArchive: "mestrion_1.2.3_windows_arm64.zip", wantChecksums: "mestrion_1.2.3_checksums.txt"},
		{name: "unsupported OS", goos: "plan9", goarch: "amd64", wantErr: true},
		{name: "invalid tag", goos: "linux", goarch: "amd64", wantErr: true, tag: "../v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tag := "v1.2.3"
			if tt.tag != "" {
				tag = tt.tag
			}
			archive, checksums, err := assetNames(tag, tt.goos, tt.goarch)
			if (err != nil) != tt.wantErr {
				t.Fatalf("assetNames() error = %v, wantErr %t", err, tt.wantErr)
			}
			if err == nil && (archive != tt.wantArchive || checksums != tt.wantChecksums) {
				t.Fatalf("assetNames() = %q, %q", archive, checksums)
			}
		})
	}
}

func TestVerifyChecksum(t *testing.T) {
	setUpdaterTestLanguage(t)
	archive := []byte("verified archive")
	sum := sha256.Sum256(archive)
	checksums := []byte(hex.EncodeToString(sum[:]) + "  mestrion_1.2.3_linux_amd64.tar.gz\n")
	if err := verifyChecksum("mestrion_1.2.3_linux_amd64.tar.gz", archive, checksums); err != nil {
		t.Fatalf("verifyChecksum() error = %v", err)
	}

	tests := []struct {
		name      string
		checksums []byte
	}{
		{name: "wrong hash", checksums: []byte(strings.Repeat("0", 64) + "  mestrion_1.2.3_linux_amd64.tar.gz\n")},
		{name: "missing asset", checksums: []byte(hex.EncodeToString(sum[:]) + "  other.tar.gz\n")},
		{name: "duplicate asset", checksums: []byte(fmt.Sprintf("%x  mestrion_1.2.3_linux_amd64.tar.gz\n%x  mestrion_1.2.3_linux_amd64.tar.gz\n", sum, sum))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := verifyChecksum("mestrion_1.2.3_linux_amd64.tar.gz", archive, tt.checksums); err == nil {
				t.Fatal("verifyChecksum() error = nil, want failure")
			}
		})
	}
}

func TestInstallReleaseVerifiesAndReplacesExecutable(t *testing.T) {
	setUpdaterTestLanguage(t)
	archiveName, checksumsName, archive := releaseFixture(t, runtime.GOOS, runtime.GOARCH, []byte("new executable"))
	release, server := serveReleaseAssets(t, "v2.0.0", archiveName, checksumsName, archive, validChecksums(archiveName, archive))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "mestrion")
	if runtime.GOOS == "windows" {
		target += ".exe"
	}
	if err := os.WriteFile(target, []byte("old executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	var verified string
	stubVerifyExecutable(t, func(_ context.Context, path string) error {
		verified = path
		return nil
	})

	if err := installRelease(context.Background(), server.Client(), release, runtime.GOOS, runtime.GOARCH, target, server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if verified != target {
		t.Fatalf("verified executable = %q, want %q", verified, target)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new executable" {
		t.Fatalf("installed executable = %q, want new executable", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("installed permissions = %o, want 755", info.Mode().Perm())
	}
	assertNoUpdateArtifacts(t, filepath.Dir(target))
}

func TestInstallReleaseRollsBackWhenVerificationFails(t *testing.T) {
	setUpdaterTestLanguage(t)
	archiveName, checksumsName, archive := releaseFixture(t, runtime.GOOS, runtime.GOARCH, []byte("broken executable"))
	release, server := serveReleaseAssets(t, "v2.0.0", archiveName, checksumsName, archive, validChecksums(archiveName, archive))
	defer server.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "mestrion")
	if runtime.GOOS == "windows" {
		target += ".exe"
	}
	if err := os.WriteFile(target, []byte("known good executable"), 0o750); err != nil {
		t.Fatal(err)
	}
	var verified string
	stubVerifyExecutable(t, func(_ context.Context, path string) error {
		verified = path
		return errors.New("version check failed")
	})

	err := installRelease(context.Background(), server.Client(), release, runtime.GOOS, runtime.GOARCH, target, server.Listener.Addr().String())
	if err == nil || !strings.Contains(err.Error(), "previous version was restored") {
		t.Fatalf("installRelease() error = %v, want rollback error", err)
	}
	if verified != target {
		t.Fatalf("verified executable = %q, want %q", verified, target)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "known good executable" {
		t.Fatalf("executable after failed verification = %q, want previous executable", got)
	}
	info, statErr := os.Stat(target)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("restored permissions = %o, want 750", info.Mode().Perm())
	}
	assertNoUpdateArtifacts(t, dir)
}

func TestVerifyExecutableVersion(t *testing.T) {
	setUpdaterTestLanguage(t)
	missing := filepath.Join(t.TempDir(), "missing")
	if err := verifyExecutableVersion(context.Background(), missing); err == nil || !strings.Contains(err.Error(), "run updated executable --version") {
		t.Fatalf("verifyExecutableVersion(missing) error = %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixtures require a Unix shell")
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	if err := os.WriteFile(good, []byte("#!/bin/sh\nprintf 'mestrion v1.2.3\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutableVersion(context.Background(), good); err != nil {
		t.Fatalf("verifyExecutableVersion(good) error = %v", err)
	}
	silent := filepath.Join(dir, "silent")
	if err := os.WriteFile(silent, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutableVersion(context.Background(), silent); err == nil || !strings.Contains(err.Error(), "produced no output") {
		t.Fatalf("verifyExecutableVersion(silent) error = %v", err)
	}
	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutableVersion(context.Background(), broken); err == nil || !strings.Contains(err.Error(), "run updated executable --version") {
		t.Fatalf("verifyExecutableVersion(broken) error = %v", err)
	}
}

func TestNormalizeChannel(t *testing.T) {
	setUpdaterTestLanguage(t)
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "default", value: "", want: "stable"},
		{name: "stable", value: " stable ", want: "stable"},
		{name: "stable uppercase", value: "STABLE", want: "stable"},
		{name: "beta", value: "beta", want: "beta"},
		{name: "beta mixed case", value: " Beta ", want: "beta"},
		{name: "unknown", value: "nightly", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeChannel(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NormalizeChannel(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("NormalizeChannel(%q) = %q, want %q", tt.value, got, tt.want)
			}
			if tt.wantErr && !strings.Contains(err.Error(), "unsupported update channel") {
				t.Fatalf("NormalizeChannel(%q) error = %v, want unsupported-channel message", tt.value, err)
			}
		})
	}
}

func TestDetectInstallSource(t *testing.T) {
	setUpdaterTestLanguage(t)
	tests := []struct {
		name        string
		executable  string
		buildSource string
		wantKind    string
		wantHint    string
		wantBlocked bool
	}{
		{name: "homebrew macOS", executable: "/opt/homebrew/Cellar/mestrion/0.2.0/bin/mestrion", buildSource: "release", wantKind: "homebrew", wantHint: "brew upgrade mestrion", wantBlocked: true},
		{name: "homebrew Linux", executable: "/home/linuxbrew/.linuxbrew/Cellar/mestrion/0.2.0/bin/mestrion", buildSource: "release", wantKind: "homebrew", wantHint: "brew upgrade mestrion", wantBlocked: true},
		{name: "homebrew bin link", executable: "/opt/homebrew/bin/mestrion", buildSource: "release", wantKind: "homebrew", wantHint: "brew upgrade mestrion", wantBlocked: true},
		{name: "linuxbrew bin link", executable: "/home/linuxbrew/.linuxbrew/bin/mestrion", buildSource: "release", wantKind: "homebrew", wantHint: "brew upgrade mestrion", wantBlocked: true},
		{name: "scoop apps", executable: `C:\Users\Ana\scoop\apps\mestrion\current\mestrion.exe`, buildSource: "release", wantKind: "scoop", wantHint: "scoop update mestrion", wantBlocked: true},
		{name: "scoop shims", executable: `C:\Users\Ana\scoop\shims\mestrion.exe`, buildSource: "release", wantKind: "scoop", wantHint: "scoop update mestrion", wantBlocked: true},
		{name: "winget", executable: `C:\Users\Ana\AppData\Local\Microsoft\WinGet\Packages\winstonajr.mestrion\mestrion.exe`, buildSource: "release", wantKind: "winget", wantHint: "winget upgrade mestrion", wantBlocked: true},
		{name: "aur", executable: "/usr/bin/mestrion", buildSource: "release", wantKind: "aur", wantHint: "system package manager", wantBlocked: true},
		{name: "go install Unix", executable: "/home/ana/go/bin/mestrion", buildSource: "release", wantKind: "go-install", wantHint: "go install github.com/winstonajr/mestrion/cmd/mestrion@latest", wantBlocked: true},
		{name: "go install Windows", executable: `C:\Users\Ana\go\bin\mestrion.exe`, buildSource: "release", wantKind: "go-install", wantHint: "go install github.com/winstonajr/mestrion/cmd/mestrion@latest", wantBlocked: true},
		{name: "source build", executable: "/home/ana/.local/bin/mestrion", buildSource: "source", wantKind: "source", wantHint: "make build && make install", wantBlocked: true},
		{name: "release binary", executable: "/home/ana/.local/bin/mestrion", buildSource: "release", wantBlocked: false},
		{name: "unrelated path", executable: "/tmp/mestrion", buildSource: "release", wantBlocked: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source, blocked := DetectInstallSource(tt.executable, tt.buildSource)
			if blocked != tt.wantBlocked {
				t.Fatalf("DetectInstallSource(%q, %q) blocked = %t, want %t", tt.executable, tt.buildSource, blocked, tt.wantBlocked)
			}
			if !blocked {
				return
			}
			if source.Kind != tt.wantKind || !strings.Contains(source.Hint, tt.wantHint) {
				t.Fatalf("DetectInstallSource(%q) = %+v, want kind %q hint containing %q", tt.executable, source, tt.wantKind, tt.wantHint)
			}
			message := source.BlockedError().Error()
			if !strings.Contains(message, source.Name) || !strings.Contains(message, source.Hint) {
				t.Fatalf("BlockedError() = %q, want install source name and hint", message)
			}
		})
	}
}

func TestDetectExecutableSourceResolvesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated privileges on Windows")
	}
	setUpdaterTestLanguage(t)
	root := t.TempDir()
	targetDir := filepath.Join(root, "homebrew", "Cellar", "mestrion", "0.2.0", "bin")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, "mestrion")
	if err := os.WriteFile(target, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "mestrion")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	source, blocked := detectExecutableSource(link, "release")
	if !blocked || source.Kind != "homebrew" {
		t.Fatalf("detectExecutableSource(symlink) = (%+v, %t), want homebrew", source, blocked)
	}
}

func TestLatestChannelSelectsReleaseStream(t *testing.T) {
	setUpdaterTestLanguage(t)
	var paths []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0","assets":[]}`))
		case "/releases":
			_, _ = w.Write([]byte(`[{"tag_name":"v2.1.0-rc.1","prerelease":true},{"tag_name":"v2.0.0"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	stable, err := latestChannel(context.Background(), server.Client(), "stable", server.URL+"/latest", server.URL+"/releases")
	if err != nil || stable.TagName != "v2.0.0" {
		t.Fatalf("stable release = %+v, error = %v", stable, err)
	}
	beta, err := latestChannel(context.Background(), server.Client(), "beta", server.URL+"/latest", server.URL+"/releases")
	if err != nil || beta.TagName != "v2.1.0-rc.1" || !beta.Prerelease {
		t.Fatalf("beta release = %+v, error = %v", beta, err)
	}
	if _, err := latestChannel(context.Background(), server.Client(), "nightly", server.URL+"/latest", server.URL+"/releases"); err == nil {
		t.Fatal("latestChannel(nightly) error = nil, want invalid channel")
	}
	if len(paths) != 2 || paths[0] != "/latest" || paths[1] != "/releases" {
		t.Fatalf("requested paths = %v, want [/latest /releases]", paths)
	}
}

func TestFetchReleaseListSkipsDraftsAndEmptyTags(t *testing.T) {
	setUpdaterTestLanguage(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"","draft":false},{"tag_name":"v1.0.0-draft","draft":true},{"tag_name":"v1.0.0-rc.1","prerelease":true}]`))
	}))
	defer server.Close()

	release, err := fetchReleaseList(context.Background(), server.Client(), server.URL)
	if err != nil || release.TagName != "v1.0.0-rc.1" {
		t.Fatalf("fetchReleaseList() = %+v, %v", release, err)
	}

	empty := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer empty.Close()
	if _, err := fetchReleaseList(context.Background(), empty.Client(), empty.URL); err == nil || !strings.Contains(err.Error(), "no published releases") {
		t.Fatalf("fetchReleaseList(empty) error = %v, want no-published-releases", err)
	}
}

func TestInstallReleaseRejectsBadChecksumBeforeReplacement(t *testing.T) {
	setUpdaterTestLanguage(t)
	archiveName, checksumsName, archive := releaseFixture(t, runtime.GOOS, runtime.GOARCH, []byte("untrusted executable"))
	release, server := serveReleaseAssets(t, "v2.0.0", archiveName, checksumsName, archive, []byte(strings.Repeat("0", 64)+"  "+archiveName+"\n"))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "mestrion")
	if err := os.WriteFile(target, []byte("known good executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := installRelease(context.Background(), server.Client(), release, runtime.GOOS, runtime.GOARCH, target, server.Listener.Addr().String())
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("installRelease() error = %v, want checksum failure", err)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "known good executable" {
		t.Fatalf("executable changed after failed verification: %q", got)
	}
}

func TestAssetURLRejectsUntrustedURLs(t *testing.T) {
	setUpdaterTestLanguage(t)
	tests := []struct {
		name string
		url  string
	}{
		{name: "wrong host", url: "https://example.com/winstonajr/mestrion/releases/download/v1.2.3/asset"},
		{name: "insecure scheme", url: "http://github.com/winstonajr/mestrion/releases/download/v1.2.3/asset"},
		{name: "wrong path", url: "https://github.com/elsewhere/mestrion/releases/download/v1.2.3/asset"},
		{name: "query string", url: "https://github.com/winstonajr/mestrion/releases/download/v1.2.3/asset?redirect=elsewhere"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			release := Release{
				TagName: "v1.2.3",
				Assets:  []Asset{{Name: "asset", BrowserDownloadURL: tt.url}},
			}
			if _, err := assetURL(release, "asset", "github.com"); err == nil {
				t.Fatal("assetURL() error = nil, want rejection")
			}
		})
	}
}

func TestUpdateRedirectPolicy(t *testing.T) {
	tests := []struct {
		name    string
		address string
		wantErr bool
	}{
		{name: "github", address: "https://github.com/releases/download"},
		{name: "githubusercontent asset host", address: "https://release-assets.githubusercontent.com/download"},
		{name: "insecure scheme", address: "http://github.com/download", wantErr: true},
		{name: "lookalike host", address: "https://github.com.evil.example/download", wantErr: true},
		{name: "lookalike githubusercontent host", address: "https://githubusercontent.com.evil.example/download", wantErr: true},
		{name: "userinfo", address: "https://user@github.com/download", wantErr: true},
		{name: "nonstandard port", address: "https://github.com:444/download", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, tt.address, nil)
			if err != nil {
				t.Fatal(err)
			}
			err = newHTTPClient().CheckRedirect(request, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("redirect policy error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestExtractTarGzRejectsUnexpectedPath(t *testing.T) {
	setUpdaterTestLanguage(t)
	archive := makeTarGz(t, "../mestrion", []byte("unexpected"))
	if _, err := extractTarGz(archive, "mestrion/mestrion"); err == nil {
		t.Fatal("extractTarGz() error = nil, want missing executable")
	}
}

func TestExtractTarGzRejectsEmptyExecutable(t *testing.T) {
	setUpdaterTestLanguage(t)
	archive := makeTarGz(t, "mestrion/mestrion", nil)
	if _, err := extractTarGz(archive, "mestrion/mestrion"); err == nil || !strings.Contains(err.Error(), "empty executable") {
		t.Fatalf("extractTarGz() error = %v, want empty-executable error", err)
	}
}

func TestExtractZipRejectsDuplicateExecutable(t *testing.T) {
	setUpdaterTestLanguage(t)
	archive := makeZipEntries(t,
		[]string{"mestrion/mestrion.exe", "mestrion/mestrion.exe"},
		[][]byte{[]byte("first"), []byte("second")},
	)
	if _, err := extractZip(archive, "mestrion/mestrion.exe"); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("extractZip() error = %v, want duplicate-entry error", err)
	}
}

func releaseFixture(t *testing.T, goos, goarch string, binary []byte) (string, string, []byte) {
	t.Helper()
	archiveName, checksumsName, err := assetNames("v2.0.0", goos, goarch)
	if err != nil {
		t.Fatal(err)
	}
	var archive []byte
	if goos == "windows" {
		archive = makeZip(t, "mestrion/mestrion.exe", binary)
	} else {
		archive = makeTarGz(t, "mestrion/mestrion", binary)
	}
	return archiveName, checksumsName, archive
}

func serveReleaseAssets(t *testing.T, tag, archiveName, checksumsName string, archive, checksums []byte) (Release, *httptest.Server) {
	t.Helper()
	assets := map[string][]byte{
		"/winstonajr/mestrion/releases/download/" + tag + "/" + archiveName:   archive,
		"/winstonajr/mestrion/releases/download/" + tag + "/" + checksumsName: checksums,
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	host := server.Listener.Addr().String()
	return Release{TagName: tag, Assets: []Asset{
		{Name: archiveName, BrowserDownloadURL: "https://" + host + "/winstonajr/mestrion/releases/download/" + tag + "/" + archiveName},
		{Name: checksumsName, BrowserDownloadURL: "https://" + host + "/winstonajr/mestrion/releases/download/" + tag + "/" + checksumsName},
	}}, server
}

func validChecksums(name string, data []byte) []byte {
	sum := sha256.Sum256(data)
	return []byte(fmt.Sprintf("%x  %s\n", sum, name))
}

func makeTarGz(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	writer := tar.NewWriter(compressed)
	if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func makeZip(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	return makeZipEntries(t, []string{name}, [][]byte{data})
}

func makeZipEntries(t *testing.T, names []string, contents [][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for i, name := range names {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(contents[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func stubVerifyExecutable(t *testing.T, fn func(context.Context, string) error) {
	t.Helper()
	previous := verifyExecutable
	verifyExecutable = fn
	t.Cleanup(func() { verifyExecutable = previous })
}

func assertNoUpdateArtifacts(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".update-") {
			t.Errorf("leftover update artifact %q", entry.Name())
		}
	}
}

func setUpdaterTestLanguage(t *testing.T) {
	t.Helper()
	if err := i18n.SetOverride("en"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.SetOverride(""); err != nil {
			t.Error(err)
		}
	})
}
