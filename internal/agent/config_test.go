package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadUserConfigMissingReturnsZero(t *testing.T) {
	home := t.TempDir()
	cfg, err := LoadUserConfig(home)
	if err != nil {
		t.Fatalf("LoadUserConfig() error = %v", err)
	}
	if cfg.DefaultAgent != "" || cfg.LastAgent != "" || cfg.Language != "" || cfg.UpdateCheck != nil {
		t.Fatalf("expected zero config, got %+v", cfg)
	}
}

func TestLoadUserConfigBackwardCompatibility(t *testing.T) {
	home := t.TempDir()
	path := ConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"last_agent":"codex","theme":"nord"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadUserConfig(home)
	if err != nil {
		t.Fatalf("LoadUserConfig() error = %v", err)
	}
	if cfg.LastAgent != "codex" || cfg.Theme != "nord" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if got := cfg.EffectiveAgent(); got != "codex" {
		t.Fatalf("EffectiveAgent() = %q, want codex", got)
	}
}

func TestLoadUserConfigEffectiveAgentPrecedence(t *testing.T) {
	cfg := UserConfig{DefaultAgent: "claude", LastAgent: "codex"}
	if got := cfg.EffectiveAgent(); got != "claude" {
		t.Fatalf("EffectiveAgent() = %q, want claude", got)
	}
}

func TestLoadUserConfigValidationErrors(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	cases := []struct {
		name string
		body string
		want string
	}{
		{"invalid json", `{broken`, "decode user config"},
		{"invalid language", `{"language":"fr"}`, "unsupported language"},
		{"invalid update channel", `{"update_channel":"nightly"}`, "unsupported update_channel"},
		{"invalid restore behavior", `{"restore_behavior":"skip"}`, "unsupported restore_behavior"},
		{"empty exclude", `{"backup_excludes":["*.log",""]}`, "backup_excludes[1]"},
		{"empty keybinding key", `{"keybindings":{"":"ctrl+k"}}`, "keybindings action name"},
		{"empty keybinding value", `{"keybindings":{"help":"  "}}`, `keybindings["help"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			path := ConfigPath(home)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadUserConfig(home)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}
