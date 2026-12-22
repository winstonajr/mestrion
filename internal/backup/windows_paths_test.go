package backup

import (
	"archive/tar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/agent"
)

// #116: Windows path rules must be exercised identically on every CI host.
func TestWindowsInvalidComponent(t *testing.T) {
	for _, tc := range []struct {
		component string
		want      bool
	}{
		{"settings.json", false},
		{"CON", true}, {"con.txt", true}, {"NUL.", true}, {"aux ", true},
		{"COM1", true}, {"lpt9.log", true}, {"COM0", false}, {"console", false},
		{"file:name", true}, {"file<1>", true}, {"file?", true}, {"a|b", true},
		{"trailingdot.", true}, {"trailingspace ", true}, {"tab\tname", true},
		{".hidden", false}, {"name.with.dots", false},
	} {
		if got := windowsInvalidComponent(tc.component); got != tc.want {
			t.Errorf("windowsInvalidComponent(%q) = %v, want %v", tc.component, got, tc.want)
		}
	}
}

func TestPreflightWindowsPaths(t *testing.T) {
	entry := func(rel string) archiveEntry { return archiveEntry{rel: rel, typ: tar.TypeReg} }

	// Valid POSIX paths pass untouched.
	if err := preflightWindowsPaths([]archiveEntry{
		entry(".claude/projects/demo/session.jsonl"),
		entry(".claude/Settings.json"),
	}); err != nil {
		t.Fatalf("valid POSIX paths rejected: %v", err)
	}

	// Windows-reserved/invalid components are reported with the archive path.
	for _, rel := range []string{".claude/CON", ".claude/con.txt", ".claude/bad:name", ".claude/dir./file"} {
		err := preflightWindowsPaths([]archiveEntry{entry(rel)})
		if err == nil || !strings.Contains(err.Error(), rel) {
			t.Errorf("preflight(%q) = %v, want error naming the path", rel, err)
		}
	}

	// Full-path case-insensitive collision names both conflicting paths.
	err := preflightWindowsPaths([]archiveEntry{
		entry(".claude/Settings.json"), entry(".claude/settings.JSON"),
	})
	if err == nil || !strings.Contains(err.Error(), ".claude/Settings.json") || !strings.Contains(err.Error(), ".claude/settings.JSON") {
		t.Errorf("case collision error = %v, want both paths named", err)
	}

	// Ancestor collision: a/B and A/b alias on a case-insensitive destination.
	err = preflightWindowsPaths([]archiveEntry{
		entry("a/b.txt"), entry("A/c.txt"),
	})
	if err == nil {
		t.Error("ancestor case collision not detected")
	}
}

// #116: on POSIX hosts archives with POSIX-native (but Windows-invalid) names
// still restore normally outside Windows (the preflight is destination-aware,
// not a blanket rejection).
func TestRestorePosixPathsUnaffectedOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-name archives are rejected by the Windows destination preflight")
	}
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/staging./settings.json"), "posix-native")
	archive := filepath.Join(t.TempDir(), "posix.tar.gz")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "dest")
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest}); err != nil {
		t.Fatalf("POSIX restore rejected on non-Windows host: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/staging./settings.json"))
	if err != nil || string(got) != "posix-native" {
		t.Errorf("restored settings = %q, %v", got, err)
	}
}
