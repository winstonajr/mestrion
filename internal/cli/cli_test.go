package cli

import (
	"bytes"
	"context"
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
	identity, err := age.GenerateX25519Identity()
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
