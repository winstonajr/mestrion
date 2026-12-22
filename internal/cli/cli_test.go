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
	"github.com/winstonajr/mestrion/internal/i18n"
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
	if err := Run(context.Background(), []string{"--lang", "fr", "--help"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "en, pt-BR, es") {
		t.Fatalf("Run(--lang fr) error = %v, want supported language list", err)
	}
}

func TestLanguageSpanishOutput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"flag", []string{"--lang", "es", "--help"}, nil},
		{"environment", []string{"--help"}, map[string]string{"MESTRION_LANG": "es"}},
		{"system locale", []string{"--help"}, map[string]string{
			"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "es_ES.UTF-8",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if err := i18n.SetOverride(""); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := i18n.SetOverride(""); err != nil {
					t.Fatal(err)
				}
			})
			var stdout, stderr bytes.Buffer
			if err := Run(context.Background(), tt.args, &stdout, &stderr); err != nil {
				t.Fatalf("Run(%v): %v", tt.args, err)
			}
			if !strings.Contains(stderr.String(), "Uso: ") {
				t.Fatalf("Run(%v) stderr = %q, want Spanish usage text", tt.args, stderr.String())
			}
		})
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

func TestResolveRestoreSelection(t *testing.T) {
	tests := []struct {
		name          string
		value         string
		agentIDs      []string
		includeShared bool
		wantErr       bool
	}{
		{name: "default all", value: "all", agentIDs: []string{}, includeShared: false},
		{name: "all localized", value: "todos", agentIDs: []string{}, includeShared: false},
		{name: "selected agents", value: "claude,codex", agentIDs: []string{"claude", "codex"}, includeShared: true},
		{name: "deduplicated aliases", value: "claude,cc", agentIDs: []string{"claude"}, includeShared: true},
		{name: "unknown agent", value: "unknown", wantErr: true},
		{name: "all mixed with agent", value: "all,claude", wantErr: true},
		{name: "empty selection", value: " , ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profiles, includeShared, err := resolveRestoreSelection(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("resolveRestoreSelection(%q) error = %v, wantErr %v", tt.value, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if includeShared != tt.includeShared {
				t.Fatalf("includeShared = %t, want %t", includeShared, tt.includeShared)
			}
			gotIDs := make([]string, len(profiles))
			for i, profile := range profiles {
				gotIDs[i] = profile.ID
			}
			if !reflect.DeepEqual(gotIDs, tt.agentIDs) {
				t.Fatalf("selected agent IDs = %v, want %v", gotIDs, tt.agentIDs)
			}
		})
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
	t.Setenv("USERPROFILE", home)
	config := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"model":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	codexConfig := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexConfig), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexConfig, []byte("model = \"other\""), 0o600); err != nil {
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
		"backup", "--agents=claude,codex", "--recipient", identity.Recipient().String(), "-o", archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted backup command: %v", err)
	}
	output.Reset()
	if err := Run(context.Background(), []string{
		"restore", "--agents=claude", "--identity", identityFile, "--dest", destination, archive,
	}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("encrypted restore command: %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(destination, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"demo"}` {
		t.Fatalf("restored content = %q, %v", restored, err)
	}
	if _, err := os.Stat(filepath.Join(destination, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("unselected agent was restored from encrypted archive: %v", err)
	}
	if output.Len() == 0 {
		t.Fatalf("restore output = %q", output.String())
	}
	if !strings.Contains(output.String(), "claude") || strings.Contains(output.String(), "codex") {
		t.Fatalf("selective restore output includes unexpected agents: %q", output.String())
	}
	output.Reset()
	if err := Run(context.Background(), []string{"verify", "--identity", identityFile, archive}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("verify encrypted archive: %v", err)
	}
	if !strings.Contains(output.String(), "OK") {
		t.Fatalf("verify output = %q", output.String())
	}
}

func TestRestoreMergeAndBackupFlags(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".claude", "settings.json"), `{"model":"archive"}`)
	write(filepath.Join(home, ".claude", "projects", "demo", "session.jsonl"), `{"type":"user"}`+"\n")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Run(context.Background(), []string{"backup", "--agents=claude", "-o", archive}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("backup command: %v", err)
	}
	dest := t.TempDir()
	existing := filepath.Join(dest, ".claude", "settings.json")
	write(existing, "keep existing")

	var out, errOut bytes.Buffer
	if err := Run(context.Background(), []string{"restore", "--agents=claude", "--dest", dest, archive}, &out, &errOut); err == nil {
		t.Fatal("restore without merge should report conflicts")
	}
	out.Reset()
	if err := Run(context.Background(), []string{"restore", "--agents=claude", "--dest", dest, "--merge", "keep-existing", archive}, &out, &errOut); err != nil {
		t.Fatalf("merge keep-existing: %v", err)
	}
	if !strings.Contains(out.String(), "kept: .claude/settings.json") || !strings.Contains(out.String(), "Merge summary: 1 kept") {
		t.Fatalf("keep-existing output = %q", out.String())
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "keep existing" {
		t.Fatalf("kept settings = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".claude", "projects", "demo", "session.jsonl")); err != nil {
		t.Fatalf("missing file was not restored: %v", err)
	}

	out.Reset()
	if err := Run(context.Background(), []string{"restore", "--agents=claude", "--dest", dest, "--merge", "prefer-archive", "--backup-existing", archive}, &out, &errOut); err != nil {
		t.Fatalf("merge prefer-archive with backup: %v", err)
	}
	if !strings.Contains(out.String(), "replaced: .claude/settings.json") ||
		!strings.Contains(out.String(), "backed up: .claude/settings.json") ||
		!strings.Contains(out.String(), "Existing paths backed up to") {
		t.Fatalf("prefer-archive output = %q", out.String())
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != `{"model":"archive"}` {
		t.Fatalf("replaced settings = %q, %v", got, err)
	}

	if err := Run(context.Background(), []string{"restore", "--agents=claude", "--dest", dest, "--merge", "invalid", archive}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "unknown merge strategy") {
		t.Fatalf("invalid merge error = %v", err)
	}
	if err := Run(context.Background(), []string{"restore", "--agents=claude", "--dest", dest, "--merge", "keep-existing", "--force", archive}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("merge+force error = %v", err)
	}
}

func TestVerifyCommandReportsOKAndCorruption(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	config := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"model":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Run(context.Background(), []string{"backup", "--agents=claude", "-o", archive}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("backup command: %v", err)
	}
	var output bytes.Buffer
	if err := Run(context.Background(), []string{"verify", archive}, &output, &bytes.Buffer{}); err != nil {
		t.Fatalf("verify command: %v", err)
	}
	if !strings.Contains(output.String(), "OK") || !strings.Contains(output.String(), ".tar.gz") {
		t.Fatalf("verify output = %q", output.String())
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	err = Run(context.Background(), []string{"verify", archive}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "corrupt") || !strings.Contains(err.Error(), archive) {
		t.Fatalf("corrupt verify error = %v", err)
	}
}

func TestBackupAndRestoreWithPostQuantumAgeRecipient(t *testing.T) {
	home, destination := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
	t.Setenv("USERPROFILE", home)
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
	t.Setenv("USERPROFILE", home)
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
