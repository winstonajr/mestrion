package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/acp"
)

func TestAllOrdersMostToLeastUsed(t *testing.T) {
	got := Names()
	want := []string{"claude", "codex", "gemini", "opencode", "copilot", "cursor", "cline"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
}

func TestProfilesExposeSetupMetadata(t *testing.T) {
	for _, profile := range All() {
		if strings.TrimSpace(profile.InstallCommand) == "" {
			t.Errorf("%s has no install command", profile.ID)
		}
		if strings.TrimSpace(profile.DocsURL) == "" {
			t.Errorf("%s has no docs URL", profile.ID)
		}
	}
}

func TestAgentDocumentationCoversEveryProfile(t *testing.T) {
	root := filepath.Join("..", "..")
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return string(data)
	}
	backupDocs := read("docs/backup.md")
	troubleshooting := read("docs/troubleshooting.md")
	if !strings.Contains(troubleshooting, "## Missing ACP adapter") {
		t.Fatal("troubleshooting guide does not cover missing adapters")
	}
	for _, readmePath := range []string{"README.md", "README.pt-BR.md"} {
		readme := read(readmePath)
		for _, want := range []string{
			"docs/troubleshooting.md",
			"go install github.com/winstonajr/mestrion/cmd/mestrion@latest",
		} {
			if !strings.Contains(readme, want) {
				t.Errorf("%s is missing %q", readmePath, want)
			}
		}
	}
	for _, profile := range All() {
		docPath := "docs/agents/" + profile.ID + ".md"
		doc := read(docPath)
		if !strings.Contains(doc, profile.InstallCommand) {
			t.Errorf("%s does not document install command %q", docPath, profile.InstallCommand)
		}
		for _, readmePath := range []string{"README.md", "README.pt-BR.md"} {
			if !strings.Contains(read(readmePath), docPath) {
				t.Errorf("%s does not link %s", readmePath, docPath)
			}
		}
		if !strings.Contains(backupDocs, "agents/"+profile.ID+".md") {
			t.Errorf("docs/backup.md does not link %s", docPath)
		}
	}
}

func TestLookupAliases(t *testing.T) {
	cases := map[string]string{
		"claude":         "claude",
		"claude-code":    "claude",
		"cc":             "claude",
		"codex":          "codex",
		"codex-acp":      "codex",
		"cx":             "codex",
		"gemini":         "gemini",
		"agy":            "gemini",
		"antigravity":    "gemini",
		"gm":             "gemini",
		"opencode":       "opencode",
		"oc":             "opencode",
		"copilot":        "copilot",
		"github-copilot": "copilot",
		"cp":             "copilot",
		"cursor":         "cursor",
		"cursor-cli":     "cursor",
		"cur":            "cursor",
		"cline":          "cline",
		"cl":             "cline",
	}
	for input, want := range cases {
		p, ok := Lookup(input)
		if !ok || p.ID != want {
			t.Errorf("Lookup(%q) = %q, %v; want %q", input, p.ID, ok, want)
		}
	}
}

func TestCursorAndClineProfilesUseACPArguments(t *testing.T) {
	tests := []struct {
		profile Profile
		args    []string
	}{
		{profile: Cursor(), args: []string{"acp"}},
		{profile: Cline(), args: []string{"--acp"}},
	}
	for _, tt := range tests {
		if got := tt.profile.LaunchArgs(false); !reflect.DeepEqual(got, tt.args) {
			t.Errorf("%s launch args = %v, want %v", tt.profile.ID, got, tt.args)
		}
		state := tt.profile.Normalize(acp.SessionState{
			Models: &struct {
				AvailableModels []acp.Model `json:"availableModels"`
				CurrentModelID  string      `json:"currentModelId"`
			}{
				AvailableModels: []acp.Model{{ModelID: "model-a", Name: "Model A"}},
				CurrentModelID:  "model-a",
			},
			Modes: &struct {
				CurrentModeID  string     `json:"currentModeId"`
				AvailableModes []acp.Mode `json:"availableModes"`
			}{
				CurrentModeID:  "plan",
				AvailableModes: []acp.Mode{{ID: "plan", Name: "Plan"}},
			},
		})
		if state.CurrentModel != "model-a" || len(state.Models) != 1 || state.CurrentMode != "plan" || len(state.Modes) != 1 {
			t.Errorf("%s normalized state = %+v", tt.profile.ID, state)
		}
	}
}

func TestNormalizeClaudeUsesConfigOptionModels(t *testing.T) {
	st := acp.SessionState{
		SessionID: "c1",
		Modes: &struct {
			CurrentModeID  string     `json:"currentModeId"`
			AvailableModes []acp.Mode `json:"availableModes"`
		}{
			CurrentModeID: "auto",
			AvailableModes: []acp.Mode{
				{ID: "default", Name: "Manual"},
				{ID: "plan", Name: "Plan"},
				{ID: "auto", Name: "Auto"},
			},
		},
		ConfigOptions: []acp.ConfigOption{
			{
				ID: "model", Category: "model", CurrentValue: "default",
				Options: []acp.SelectOption{
					{Value: "default", Name: "Default (recommended)"},
					{Value: "sonnet", Name: "Sonnet 5.5"},
				},
			},
			{
				ID: "mode", Category: "mode", CurrentValue: "auto",
				Options: []acp.SelectOption{{Value: "auto", Name: "Auto"}},
			},
		},
	}
	got := Claude().Normalize(st)
	if len(got.Models) != 2 || got.CurrentModel != "default" || got.Models[0].Name != "Default (recommended)" {
		t.Fatalf("models = %+v current = %q", got.Models, got.CurrentModel)
	}
	if len(got.Modes) != 3 || got.CurrentMode != "auto" {
		t.Fatalf("modes = %+v current = %q", got.Modes, got.CurrentMode)
	}
}

func TestApplyConfigCodexResolvesVariant(t *testing.T) {
	cur := State{
		Models: []acp.Model{
			{ModelID: "gpt-6-astra[ultra]", Name: "6 Astra (ultra)"},
			{ModelID: "gpt-6-luna[low]", Name: "6 Luna (low)"},
			{ModelID: "gpt-6-luna[high]", Name: "6 Luna (high)"},
		},
		CurrentModel: "gpt-6-astra[ultra]",
	}
	got := Codex().ApplyConfig(cur, []acp.ConfigOption{
		{ID: "model", Category: "model", CurrentValue: "gpt-6-luna"},
		{ID: "reasoning_effort", Category: "thought_level", CurrentValue: "high"},
	})
	if got.CurrentModel != "gpt-6-luna[high]" {
		t.Fatalf("CurrentModel = %q", got.CurrentModel)
	}
}

func TestLookupEmptyUsesDefault(t *testing.T) {
	p, ok := Lookup("")
	if !ok || p.ID != Default().ID {
		t.Fatalf("Lookup(\"\") = %q, %v; want default %q", p.ID, ok, Default().ID)
	}
}

func TestResolveAgentPrecedence(t *testing.T) {
	binDir := t.TempDir()
	for _, name := range []string{"claude-agent-acp", "codex-acp"} {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)
	tests := []struct {
		name     string
		explicit string
		env      string
		last     string
		want     string
	}{
		{"explicit flag", "cc", "cx", "gemini", "claude"},
		{"environment", "", "cx", "cc", "codex"},
		{"last used", "", "", "cc", "claude"},
		{"fallback to installed", "", "", "gemini", "claude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.explicit, tt.env, tt.last)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != tt.want {
				t.Fatalf("Resolve() = %q, want %q", got.ID, tt.want)
			}
		})
	}
	if _, err := Resolve("unknown", "", ""); err == nil {
		t.Fatal("unknown explicit agent should return an error")
	}
}

func TestSaveAndLoadLastUsedPreservesConfig(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, filepath.FromSlash(configFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"other":"preserve"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveLastUsed(home, "codex"); err != nil {
		t.Fatal(err)
	}
	got, err := LoadLastUsed(home)
	if err != nil || got != "codex" {
		t.Fatalf("LoadLastUsed() = %q, %v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config["other"] != "preserve" || config["last_agent"] != "codex" {
		t.Fatalf("config keys were not preserved: %v", config)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("config mode = %o, want 600", got)
		}
	}
}

func TestSaveAndLoadThemePreservesConfig(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, filepath.FromSlash(configFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"last_agent":"codex","other":"preserve"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveTheme(home, "grove"); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTheme(home)
	if err != nil || got != "grove" {
		t.Fatalf("LoadTheme() = %q, %v", got, err)
	}
	lastAgent, err := LoadLastUsed(home)
	if err != nil || lastAgent != "codex" {
		t.Fatalf("LoadLastUsed() = %q, %v", lastAgent, err)
	}
}

func TestNormalizeOpenCodeConfigOptions(t *testing.T) {
	st := acp.SessionState{
		SessionID: "ses_1",
		ConfigOptions: []acp.ConfigOption{
			{
				ID: "model", Category: "model", CurrentValue: "opencode/deepseek-v4.1-flash-free",
				Options: []acp.SelectOption{
					{Value: "opencode/big-pickle", Name: "OpenCode API / Big Pickle"},
					{Value: "opencode/deepseek-v4.1-flash-free", Name: "OpenCode API / DeepSeek V4.1 Flash"},
				},
			},
			{ID: "effort", Category: "thought_level", CurrentValue: "default"},
			{
				ID: "mode", Category: "mode", CurrentValue: "build",
				Options: []acp.SelectOption{
					{Value: "build", Name: "Build"},
					{Value: "plan", Name: "Plan"},
				},
			},
		},
	}
	got := OpenCode().Normalize(st)
	if len(got.Models) != 2 || got.CurrentModel != "opencode/deepseek-v4.1-flash-free" {
		t.Fatalf("models = %+v current = %q", got.Models, got.CurrentModel)
	}
	if len(got.Modes) != 2 || got.CurrentMode != "build" || got.Modes[0].Name != "Build" {
		t.Fatalf("modes = %+v current = %q", got.Modes, got.CurrentMode)
	}
}

func TestNormalizeCopilotDedupesModels(t *testing.T) {
	st := acp.SessionState{
		SessionID: "1",
		Models: &struct {
			AvailableModels []acp.Model `json:"availableModels"`
			CurrentModelID  string      `json:"currentModelId"`
		}{
			AvailableModels: []acp.Model{{ModelID: "auto", Name: "Auto"}, {ModelID: "auto", Name: "Auto"}},
			CurrentModelID:  "auto",
		},
	}
	got := Copilot().Normalize(st)
	if len(got.Models) != 1 || got.CurrentModel != "auto" {
		t.Fatalf("models = %+v current = %q", got.Models, got.CurrentModel)
	}
}

func TestApplyConfigGeminiResolvesLevel(t *testing.T) {
	cur := State{
		Models: []acp.Model{
			{ModelID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
			{ModelID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
		},
		CurrentModel: "gemini-4-neon-high",
	}
	got := Gemini().ApplyConfig(cur, []acp.ConfigOption{
		{ID: "model", Category: "model", CurrentValue: "gemini-4-neon"},
		{ID: "thought_level", Category: "thought_level", CurrentValue: "low"},
	})
	if got.CurrentModel != "gemini-4-neon-low" {
		t.Fatalf("CurrentModel = %q", got.CurrentModel)
	}
}

func TestApplyConfigOpenCodeUpdatesCurrent(t *testing.T) {
	cur := State{}
	got := OpenCode().ApplyConfig(cur, []acp.ConfigOption{
		{ID: "model", Category: "model", CurrentValue: "opencode/big-pickle", Options: []acp.SelectOption{{Value: "opencode/big-pickle", Name: "Big Pickle"}}},
		{ID: "mode", Category: "mode", CurrentValue: "plan", Options: []acp.SelectOption{{Value: "plan", Name: "Plan"}}},
	})
	if got.CurrentModel != "opencode/big-pickle" || len(got.Models) != 1 {
		t.Fatalf("models = %+v current = %q", got.Models, got.CurrentModel)
	}
	if got.CurrentMode != "plan" || len(got.Modes) != 1 {
		t.Fatalf("modes = %+v current = %q", got.Modes, got.CurrentMode)
	}
}
