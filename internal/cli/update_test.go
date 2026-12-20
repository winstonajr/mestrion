package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/updater"
	"github.com/winstonajr/mestrion/internal/version"
)

func TestUpdateHelpDoesNotContactGitHub(t *testing.T) {
	setUpdateTestLanguage(t)
	originalArgs := os.Args
	os.Args = []string{"msn"}
	t.Cleanup(func() { os.Args = originalArgs })
	var out, errOut strings.Builder
	if err := runUpdate(context.Background(), []string{"-h"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "installs the latest GitHub release") {
		t.Fatalf("update help = %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Usage: msn update") {
		t.Fatalf("update help did not use invoked command name: %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "report whether an update is available") ||
		!strings.Contains(errOut.String(), "release channel: stable or beta") {
		t.Fatalf("update help is missing channel or check flags: %q", errOut.String())
	}
}

func TestRunUpdateReportsInstalledVersion(t *testing.T) {
	setUpdateTestLanguage(t)
	var out, errOut strings.Builder
	install := func(context.Context, updateOptions) (string, error) {
		return "v9.8.7", nil
	}
	if err := runUpdateWith(context.Background(), nil, &out, &errOut, install); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "v9.8.7") || !strings.Contains(out.String(), "Restart the app") {
		t.Fatalf("update output = %q", out.String())
	}
}

func TestRunUpdateReportsCurrentVersion(t *testing.T) {
	setUpdateTestLanguage(t)
	var out, errOut strings.Builder
	install := func(context.Context, updateOptions) (string, error) {
		return "", nil
	}
	if err := runUpdateWith(context.Background(), nil, &out, &errOut, install); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "is up to date") {
		t.Fatalf("update output = %q", out.String())
	}
}

func TestRunUpdateReturnsInstallError(t *testing.T) {
	setUpdateTestLanguage(t)
	var out, errOut strings.Builder
	wantErr := errors.New("permission denied")
	install := func(context.Context, updateOptions) (string, error) {
		return "", wantErr
	}
	if err := runUpdateWith(context.Background(), nil, &out, &errOut, install); !errors.Is(err, wantErr) {
		t.Fatalf("runUpdateWith() error = %v, want %v", err, wantErr)
	}
}

func TestRunUpdateCheckFlagReportsAvailableVersion(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	var got updateOptions
	var out, errOut strings.Builder
	run := func(_ context.Context, opts updateOptions) (string, error) {
		got = opts
		return "v1.2.0", nil
	}
	if err := runUpdateWith(context.Background(), []string{"--check"}, &out, &errOut, run); err != nil {
		t.Fatal(err)
	}
	if !got.Check || got.Channel != "stable" {
		t.Fatalf("update options = %+v, want Check=true Channel=stable", got)
	}
	if !strings.Contains(out.String(), "Update available: v1.2.0 (current: v1.0.0).") {
		t.Fatalf("update --check output = %q", out.String())
	}
}

func TestRunUpdateChannelSelection(t *testing.T) {
	setUpdateTestLanguage(t)
	tests := []struct {
		name string
		args []string
		env  string
		want string
	}{
		{name: "default stable", want: "stable"},
		{name: "flag beta", args: []string{"--channel", "beta"}, want: "beta"},
		{name: "flag stable", args: []string{"--channel=stable"}, want: "stable"},
		{name: "environment beta", env: "beta", want: "beta"},
		{name: "flag overrides environment", args: []string{"--channel", "stable"}, env: "beta", want: "stable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MESTRION_UPDATE_CHANNEL", tt.env)
			var got updateOptions
			var out, errOut strings.Builder
			run := func(_ context.Context, opts updateOptions) (string, error) {
				got = opts
				return "v1.2.0", nil
			}
			if err := runUpdateWith(context.Background(), tt.args, &out, &errOut, run); err != nil {
				t.Fatal(err)
			}
			if got.Channel != tt.want {
				t.Fatalf("channel = %q, want %q", got.Channel, tt.want)
			}
		})
	}
}

func TestRunUpdateRejectsInvalidChannel(t *testing.T) {
	setUpdateTestLanguage(t)
	tests := []struct {
		name string
		args []string
		env  string
	}{
		{name: "flag", args: []string{"--channel", "nightly"}},
		{name: "environment", env: "nightly"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MESTRION_UPDATE_CHANNEL", tt.env)
			called := false
			var out, errOut strings.Builder
			run := func(context.Context, updateOptions) (string, error) {
				called = true
				return "v1.2.0", nil
			}
			err := runUpdateWith(context.Background(), tt.args, &out, &errOut, run)
			if err == nil || !strings.Contains(err.Error(), "unsupported update channel") {
				t.Fatalf("runUpdateWith() error = %v, want unsupported channel", err)
			}
			if called {
				t.Fatal("update callback was called for an invalid channel")
			}
		})
	}
}

func TestUpdateCurrentBinaryCheckDoesNotInstall(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	var channel string
	sourceCalled := false
	installCalled := false
	stubUpdateDependencies(t,
		func(_ context.Context, value string) (updater.Release, error) {
			channel = value
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error {
			installCalled = true
			return nil
		},
		func() (updater.InstallSource, bool) {
			sourceCalled = true
			return updater.InstallSource{}, false
		},
	)
	tag, err := updateCurrentBinary(context.Background(), updateOptions{Check: true, Channel: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v1.2.0" || channel != "stable" {
		t.Fatalf("updateCurrentBinary() = %q, channel %q; want v1.2.0 stable", tag, channel)
	}
	if installCalled || sourceCalled {
		t.Fatalf("check called install=%t source=%t, want both false", installCalled, sourceCalled)
	}
}

func TestUpdateCurrentBinaryInstallsBetaRelease(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	wantRelease := updater.Release{TagName: "v1.1.0-rc.1", Prerelease: true}
	var installed updater.Release
	stubUpdateDependencies(t,
		func(_ context.Context, channel string) (updater.Release, error) {
			if channel != "beta" {
				t.Fatalf("channel = %q, want beta", channel)
			}
			return wantRelease, nil
		},
		func(_ context.Context, release updater.Release) error {
			installed = release
			return nil
		},
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	tag, err := updateCurrentBinary(context.Background(), updateOptions{Channel: "beta"})
	if err != nil {
		t.Fatal(err)
	}
	if tag != wantRelease.TagName || installed.TagName != wantRelease.TagName {
		t.Fatalf("updateCurrentBinary() = %q, installed %+v; want %q", tag, installed, wantRelease.TagName)
	}
}

func TestUpdateCurrentBinaryRejectsPrereleaseOnStableChannel(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			return updater.Release{TagName: "v1.1.0-rc.1", Prerelease: true}, nil
		},
		func(context.Context, updater.Release) error {
			t.Fatal("install was called for a rejected prerelease")
			return nil
		},
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	_, err := updateCurrentBinary(context.Background(), updateOptions{Channel: "stable"})
	if err == nil || !strings.Contains(err.Error(), "invalid release tag") {
		t.Fatalf("updateCurrentBinary() error = %v, want invalid prerelease tag", err)
	}
}

func TestUpdateCurrentBinaryBlocksPackageManagerInstall(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	latestCalled := false
	installCalled := false
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			latestCalled = true
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error {
			installCalled = true
			return nil
		},
		func() (updater.InstallSource, bool) {
			return updater.InstallSource{Kind: "homebrew", Name: "Homebrew", Hint: "brew upgrade mestrion"}, true
		},
	)
	_, err := updateCurrentBinary(context.Background(), updateOptions{Channel: "stable"})
	if err == nil || !strings.Contains(err.Error(), "Homebrew") || !strings.Contains(err.Error(), "brew upgrade mestrion") {
		t.Fatalf("updateCurrentBinary() error = %v, want package-manager guidance", err)
	}
	if latestCalled || installCalled {
		t.Fatalf("blocked update called latest=%t install=%t, want both false", latestCalled, installCalled)
	}
}

func TestUpdateCurrentBinaryCheckReportsForPackageManagerInstall(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	installCalled := false
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error {
			installCalled = true
			return nil
		},
		func() (updater.InstallSource, bool) {
			return updater.InstallSource{Kind: "homebrew", Name: "Homebrew", Hint: "brew upgrade mestrion"}, true
		},
	)
	tag, err := updateCurrentBinary(context.Background(), updateOptions{Check: true, Channel: "stable"})
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("updateCurrentBinary() = %q, %v; want v1.2.0", tag, err)
	}
	if installCalled {
		t.Fatal("check installed an update")
	}
}

func TestUpdateCurrentBinaryRefusesPrereleaseSelfUpdate(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0-rc.1")
	latestCalled := false
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			latestCalled = true
			return updater.Release{TagName: "v1.0.0"}, nil
		},
		func(context.Context, updater.Release) error {
			t.Fatal("install was called for a prerelease build")
			return nil
		},
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	_, err := updateCurrentBinary(context.Background(), updateOptions{Channel: "stable"})
	if err == nil || !strings.Contains(err.Error(), "cannot update itself") {
		t.Fatalf("updateCurrentBinary() error = %v, want non-stable build refusal", err)
	}
	if latestCalled {
		t.Fatal("latest release was queried for a non-stable build")
	}
}

func TestUpdateCurrentBinaryPropagatesInstallError(t *testing.T) {
	setUpdateTestLanguage(t)
	setUpdateVersion(t, "v1.0.0")
	wantErr := errors.New("disk full")
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error { return wantErr },
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	if _, err := updateCurrentBinary(context.Background(), updateOptions{Channel: "stable"}); !errors.Is(err, wantErr) {
		t.Fatalf("updateCurrentBinary() error = %v, want %v", err, wantErr)
	}
}

func TestIsNewerReleaseForChannel(t *testing.T) {
	tests := []struct {
		name    string
		latest  string
		current string
		channel string
		want    bool
	}{
		{name: "stable newer patch", latest: "v1.2.4", current: "v1.2.3", channel: "stable", want: true},
		{name: "stable ignores same-version prerelease", latest: "v1.2.3-rc.1", current: "v1.2.3", channel: "stable", want: false},
		{name: "semver higher core prerelease", latest: "v1.2.4-rc.1", current: "v1.2.3", channel: "stable", want: true},
		{name: "beta same core prerelease is not upgrade from stable", latest: "v1.2.3-rc.1", current: "v1.2.3", channel: "beta", want: false},
		{name: "beta stable supersedes prerelease", latest: "v1.2.3", current: "v1.2.3-rc.1", channel: "beta", want: true},
		{name: "beta newer prerelease", latest: "v1.2.3-rc.2", current: "v1.2.3-rc.1", channel: "beta", want: true},
		{name: "beta older prerelease", latest: "v1.2.3-rc.1", current: "v1.2.3-rc.2", channel: "beta", want: false},
		{name: "beta newer core prerelease", latest: "v1.3.0-rc.1", current: "v1.2.4", channel: "beta", want: true},
		{name: "beta invalid latest", latest: "not-a-version", current: "v1.2.3", channel: "beta", want: false},
		{name: "beta development build", latest: "v1.2.3", current: "dev", channel: "beta", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isNewerReleaseForChannel(tt.latest, tt.current, tt.channel); got != tt.want {
				t.Fatalf("isNewerReleaseForChannel(%q, %q, %q) = %t, want %t", tt.latest, tt.current, tt.channel, got, tt.want)
			}
		})
	}
}

func TestAutomaticUpdateCheckInstallsStableRelease(t *testing.T) {
	setUpdateTestLanguage(t)
	t.Setenv("MESTRION_NO_UPDATE", "")
	t.Setenv("MESTRION_UPDATE_CHANNEL", "")
	setUpdateVersion(t, "v1.0.0")
	var channel string
	installed := false
	stubUpdateDependencies(t,
		func(_ context.Context, value string) (updater.Release, error) {
			channel = value
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error {
			installed = true
			return nil
		},
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	check := automaticUpdateCheck()
	if check == nil {
		t.Fatal("automaticUpdateCheck() = nil, want callback")
	}
	tag, err := check(context.Background())
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("check() = %q, %v; want v1.2.0", tag, err)
	}
	if channel != "stable" || !installed {
		t.Fatalf("automatic check channel=%q installed=%t, want stable and installed", channel, installed)
	}
}

func TestAutomaticUpdateCheckUsesConfiguredChannel(t *testing.T) {
	setUpdateTestLanguage(t)
	t.Setenv("MESTRION_NO_UPDATE", "")
	t.Setenv("MESTRION_UPDATE_CHANNEL", "beta")
	setUpdateVersion(t, "v1.0.0")
	var channel string
	stubUpdateDependencies(t,
		func(_ context.Context, value string) (updater.Release, error) {
			channel = value
			return updater.Release{TagName: "v1.2.0-rc.1", Prerelease: true}, nil
		},
		func(context.Context, updater.Release) error { return nil },
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	check := automaticUpdateCheck()
	if check == nil {
		t.Fatal("automaticUpdateCheck() = nil, want callback")
	}
	tag, err := check(context.Background())
	if err != nil || tag != "v1.2.0-rc.1" {
		t.Fatalf("check() = %q, %v; want v1.2.0-rc.1", tag, err)
	}
	if channel != "beta" {
		t.Fatalf("automatic check channel = %q, want beta", channel)
	}
}

func TestAutomaticUpdateCheckRejectsInvalidChannel(t *testing.T) {
	setUpdateTestLanguage(t)
	t.Setenv("MESTRION_NO_UPDATE", "")
	t.Setenv("MESTRION_UPDATE_CHANNEL", "nightly")
	setUpdateVersion(t, "v1.0.0")
	latestCalled := false
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			latestCalled = true
			return updater.Release{}, nil
		},
		func(context.Context, updater.Release) error {
			t.Fatal("install was called for an invalid channel")
			return nil
		},
		func() (updater.InstallSource, bool) { return updater.InstallSource{}, false },
	)
	check := automaticUpdateCheck()
	if check == nil {
		t.Fatal("automaticUpdateCheck() = nil, want callback")
	}
	if _, err := check(context.Background()); err == nil || !strings.Contains(err.Error(), "unsupported update channel") {
		t.Fatalf("check() error = %v, want unsupported channel", err)
	}
	if latestCalled {
		t.Fatal("latest release was queried for an invalid channel")
	}
}

func TestAutomaticUpdateCheckSkipsBlockedInstallSource(t *testing.T) {
	setUpdateTestLanguage(t)
	t.Setenv("MESTRION_NO_UPDATE", "")
	t.Setenv("MESTRION_UPDATE_CHANNEL", "")
	setUpdateVersion(t, "v1.0.0")
	latestCalled := false
	stubUpdateDependencies(t,
		func(context.Context, string) (updater.Release, error) {
			latestCalled = true
			return updater.Release{TagName: "v1.2.0"}, nil
		},
		func(context.Context, updater.Release) error {
			t.Fatal("install was called for a package-manager binary")
			return nil
		},
		func() (updater.InstallSource, bool) {
			return updater.InstallSource{Kind: "homebrew", Name: "Homebrew", Hint: "brew upgrade mestrion"}, true
		},
	)
	check := automaticUpdateCheck()
	if check == nil {
		t.Fatal("automaticUpdateCheck() = nil, want callback")
	}
	tag, err := check(context.Background())
	if err != nil || tag != "" {
		t.Fatalf("check() = %q, %v; want no update and no error", tag, err)
	}
	if latestCalled {
		t.Fatal("latest release was queried for a package-manager binary")
	}
}

func TestIsNewerRelease(t *testing.T) {
	tests := []struct {
		name    string
		latest  string
		current string
		want    bool
	}{
		{"new patch", "v1.2.4", "v1.2.3", true},
		{"new major", "v2.0.0", "v1.9.9", true},
		{"same version", "v1.2.3", "1.2.3", false},
		{"older release", "v1.2.2", "v1.2.3", false},
		{"stable after prerelease", "v1.2.3", "v1.2.3-rc.1", true},
		{"newer prerelease", "v1.2.3-rc.2", "v1.2.3-rc.1", true},
		{"numeric prerelease ordering", "v1.2.3-rc.10", "v1.2.3-rc.2", true},
		{"large numeric prerelease ordering", "v1.2.3-rc.18446744073709551616", "v1.2.3-rc.9", true},
		{"older prerelease", "v1.2.3-alpha", "v1.2.3-beta", false},
		{"development build", "v1.2.3", "dev", true},
		{"invalid latest tag", "not-a-version", "v1.2.3", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNewerRelease(tc.latest, tc.current); got != tc.want {
				t.Fatalf("isNewerRelease(%q, %q) = %t, want %t", tc.latest, tc.current, got, tc.want)
			}
		})
	}
}

func TestAutomaticUpdateCheckCanBeDisabled(t *testing.T) {
	for _, value := range []string{"1", "true", "yes", "on"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("MESTRION_NO_UPDATE", value)
			if check := automaticUpdateCheck(); check != nil {
				t.Fatal("automatic update check should be disabled")
			}
		})
	}
	t.Setenv("MESTRION_NO_UPDATE", "0")
	if check := automaticUpdateCheck(); check == nil {
		t.Fatal("automatic update check should be enabled")
	}
}

func TestAutomaticUpdateCheckSkipsNonReleaseBuilds(t *testing.T) {
	setUpdateTestLanguage(t)
	originalVersion := version.Version
	version.Version = "v0.5.0-1-gabcdef0"
	t.Cleanup(func() { version.Version = originalVersion })

	check := automaticUpdateCheck()
	if check == nil {
		t.Fatal("automaticUpdateCheck() = nil, want callback")
	}
	latest, err := check(context.Background())
	if err != nil || latest != "" {
		t.Fatalf("check() = %q, %v; want empty version and no error", latest, err)
	}
}

func TestIsStableReleaseVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{name: "stable tag", version: "v1.2.3", want: true},
		{name: "development build", version: "v1.2.3-1-gabcdef0"},
		{name: "prerelease", version: "v1.2.3-rc.1"},
		{name: "invalid", version: "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isStableReleaseVersion(tt.version); got != tt.want {
				t.Fatalf("isStableReleaseVersion(%q) = %t, want %t", tt.version, got, tt.want)
			}
		})
	}
}

func setUpdateTestLanguage(t *testing.T) {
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

func setUpdateVersion(t *testing.T, value string) {
	t.Helper()
	original := version.Version
	version.Version = value
	t.Cleanup(func() { version.Version = original })
}

func stubUpdateDependencies(
	t *testing.T,
	latest func(context.Context, string) (updater.Release, error),
	install func(context.Context, updater.Release) error,
	source func() (updater.InstallSource, bool),
) {
	t.Helper()
	previousLatest := latestReleaseForUpdate
	previousInstall := installReleaseForUpdate
	previousSource := currentInstallSource
	latestReleaseForUpdate = latest
	installReleaseForUpdate = install
	currentInstallSource = source
	t.Cleanup(func() {
		latestReleaseForUpdate = previousLatest
		installReleaseForUpdate = previousInstall
		currentInstallSource = previousSource
	})
}
