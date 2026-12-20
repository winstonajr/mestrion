package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"filippo.io/age"
	"golang.org/x/term"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestWriteOutputLinePropagatesWriterError(t *testing.T) {
	want := errors.New("output failed")
	if err := writeOutputLine(failingWriter{err: want}, "output"); !errors.Is(err, want) {
		t.Fatalf("writeOutputLine() error = %v, want %v", err, want)
	}
}

func TestLanguageArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
		lang string
	}{
		{"before subcommand", []string{"--lang", "pt-BR", "backup", "--dry-run"}, []string{"backup", "--dry-run"}, "pt-BR"},
		{"equals form", []string{"restore", "--lang=en", "file.tar.gz"}, []string{"restore", "file.tar.gz"}, "en"},
		{"without language", []string{"--version"}, []string{"--version"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, lang, err := languageArgs(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) || lang != tt.lang {
				t.Fatalf("languageArgs() = (%v, %q), want (%v, %q)", got, lang, tt.want, tt.lang)
			}
		})
	}
}

func TestLanguageArgsRequiresValue(t *testing.T) {
	if _, _, err := languageArgs([]string{"backup", "--lang"}); err == nil {
		t.Fatal("languageArgs() accepted --lang without a value")
	}
}

func TestNormalizeCommandArgs(t *testing.T) {
	tests := []struct {
		args []string
		want []string
	}{
		{[]string{"cx", "-c"}, []string{"--agent", "codex", "-c"}},
		{[]string{"gm", "--model", "gemini"}, []string{"--agent", "gemini", "--model", "gemini"}},
		{[]string{"bk", "--force"}, []string{"backup", "--force"}},
		{[]string{"rs", "backup.tar.gz"}, []string{"restore", "backup.tar.gz"}},
		{[]string{"backup", "-h"}, []string{"backup", "-h"}},
	}
	for _, tt := range tests {
		if got := normalizeCommandArgs(append([]string(nil), tt.args...)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("normalizeCommandArgs(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestShortFlagsAndAgentShortcutParse(t *testing.T) {
	var out bytes.Buffer
	if err := Run(context.Background(), []string{"cx", "-a", "codex", "-m", "sample", "-p", "backend", "--version"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(out.String())) < 2 {
		t.Fatalf("version output = %q", out.String())
	}
}

func TestCommandNameUsesInvokedBinary(t *testing.T) {
	original := os.Args
	os.Args = []string{"/usr/local/bin/msn"}
	defer func() { os.Args = original }()
	if got := commandName(); got != "msn" {
		t.Fatalf("commandName() = %q, want msn", got)
	}
}

func TestBackupAndRestoreWithAgeRecipient(t *testing.T) {
	home, destination := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"model":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	identity, err := age.GenerateX25519Identity() //nolint:staticcheck // Exercise backward compatibility with legacy recipients.
	if err != nil {
		t.Fatal(err)
	}
	identityFile := filepath.Join(t.TempDir(), "identity.txt")
	if err := os.WriteFile(identityFile, []byte(identity.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.age")
	var output bytes.Buffer
	if err := Run(context.Background(), []string{
		"backup", "--agents=claude", "--recipient", identity.Recipient().String(), "-o", archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted backup command: %v", err)
	}
	output.Reset()
	if err := Run(context.Background(), []string{
		"restore", "--identity", identityFile, "--dest", destination, archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted restore command: %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(destination, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"demo"}` {
		t.Fatalf("restored content = %q, %v", restored, err)
	}
	if output.Len() == 0 {
		t.Fatalf("restore output = %q", output.String())
	}
}

func TestBackupAndRestoreWithPostQuantumAgeRecipient(t *testing.T) {
	home, destination := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"model":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identityFile := filepath.Join(t.TempDir(), "identity.txt")
	if err := os.WriteFile(identityFile, []byte(identity.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.age")
	var output bytes.Buffer
	if err := Run(context.Background(), []string{
		"backup", "--agents=claude", "--recipient", identity.Recipient().String(), "-o", archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted backup command: %v", err)
	}
	output.Reset()
	if err := Run(context.Background(), []string{
		"restore", "--identity", identityFile, "--dest", destination, archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted restore command: %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(destination, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"demo"}` {
		t.Fatalf("restored content = %q, %v", restored, err)
	}
}

func TestEncryptFlagExplainsTerminalRequirement(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		t.Skip("interactive terminal cannot be safely prompted in a unit test")
	}
	t.Setenv("HOME", t.TempDir())
	err := Run(context.Background(), []string{"backup", "--encrypt", "-o", filepath.Join(t.TempDir(), "backup.age")}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "terminal") {
		t.Fatalf("non-interactive --encrypt error = %v", err)
	}
}

func TestBackupListPrintsManifestAndEntries(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	configPath := filepath.Join(home, ".copilot", "config.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "inspect.tar.gz")
	if _, err := backup.Create(backup.Options{
		Home: home, Agents: []agent.Profile{agent.Copilot()}, Output: archive,
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runBackup([]string{"--list", archive}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Archive:") || !strings.Contains(out.String(), ".copilot/config.json") {
		t.Fatalf("backup listing missing metadata or entry: %q", out.String())
	}
}

func TestBackupWarnsWhenIncludingAuth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MESTRION_LANG", "en")
	var stdout, stderr bytes.Buffer
	archive := filepath.Join(home, "auth-backup.tar.gz")
	if err := runBackup([]string{"--include-auth", "-o", archive}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "--include-auth") || !strings.Contains(stderr.String(), "WARNING") {
		t.Fatalf("missing authentication warning: %q", stderr.String())
	}
}

func TestBackupUsesCustomProfileDeclaredPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MESTRION_LANG", "en")
	for path, content := range map[string]string{
		".local-agent/config.json": "config",
		".local-agent/token.json":  "token",
		".local-agent/other.json":  "not declared",
	} {
		fullPath := filepath.Join(home, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	configPath := filepath.Join(home, ".config", "mestrion", "agents.yaml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `version: 1
agents:
  - id: local-agent
    name: Local Agent
    command: local-agent-acp
    backup_paths: [".local-agent/config.json"]
    auth_paths: [".local-agent/token.json"]
`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	selectedArchive := filepath.Join(t.TempDir(), "selected.tar.gz")
	if err := runBackup([]string{"--agents", "local-agent", "-o", selectedArchive}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	manifest, entries, err := backup.Inspect(selectedArchive)
	if err != nil {
		t.Fatal(err)
	}
	foundCustom := false
	for _, profile := range manifest.Agents {
		if profile.ID == "local-agent" {
			foundCustom = true
			break
		}
	}
	if !foundCustom {
		t.Fatalf("selected backup agents = %+v", manifest.Agents)
	}
	if !archiveHasPath(entries, ".local-agent/config.json") ||
		archiveHasPath(entries, ".local-agent/token.json") ||
		archiveHasPath(entries, ".local-agent/other.json") {
		t.Fatalf("custom backup entries = %+v", entries)
	}

	allArchive := filepath.Join(t.TempDir(), "all.tar.gz")
	if err := runBackup([]string{"--agents", "all", "--include-auth", "-o", allArchive}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	manifest, entries, err = backup.Inspect(allArchive)
	if err != nil {
		t.Fatal(err)
	}
	foundCustom = false
	for _, profile := range manifest.Agents {
		if profile.ID == "local-agent" {
			foundCustom = true
			break
		}
	}
	if !foundCustom || !archiveHasPath(entries, ".local-agent/config.json") || !archiveHasPath(entries, ".local-agent/token.json") {
		t.Fatalf("all backup omitted configured custom state: agents=%+v entries=%+v", manifest.Agents, entries)
	}
}

func archiveHasPath(entries []backup.ArchiveEntry, path string) bool {
	for _, entry := range entries {
		if entry.Path == path {
			return true
		}
	}
	return false
}

func TestResolveProfilesExcludesCustomProfilesWithoutBackupPaths(t *testing.T) {
	custom := []agent.Profile{
		{ID: "empty-agent", Name: "Empty Agent", Custom: true},
		{ID: "local-agent", Name: "Local Agent", Custom: true, BackupEntries: []agent.BackupEntry{{Path: ".local-agent"}}},
	}
	all, err := resolveProfiles("all", custom)
	if err != nil {
		t.Fatal(err)
	}
	foundLocal, foundEmpty := false, false
	for _, profile := range all {
		foundLocal = foundLocal || profile.ID == "local-agent"
		foundEmpty = foundEmpty || profile.ID == "empty-agent"
	}
	if !foundLocal || foundEmpty {
		t.Fatalf("all selected profiles with empty custom profile config: local=%v empty=%v", foundLocal, foundEmpty)
	}
	if _, err := resolveProfiles("empty-agent", custom); err == nil {
		t.Fatal("explicit selection accepted a custom profile without backup paths")
	}
}
