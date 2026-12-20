package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadCustomProfiles(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, filepath.FromSlash(customProfilesPath))
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `version: 1
agents:
  - id: local-agent
    name: Local Agent
    command: /usr/local/bin/local-agent-acp
    args: ["--acp", "--label", "two words"]
    workspace_skill_dirs: [".local-agent"]
    global_skill_dirs: [".config/local-agent/skills"]
    backup_paths: [".local-agent/config.json"]
    auth_paths: [".local-agent/token.json"]
`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	profiles, err := LoadCustomProfiles(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 {
		t.Fatalf("loaded %d profiles, want 1", len(profiles))
	}
	got := profiles[0]
	if got.ID != "local-agent" || got.Name != "Local Agent" || got.Bin != "/usr/local/bin/local-agent-acp" || !got.Custom {
		t.Fatalf("custom profile = %+v", got)
	}
	if !reflect.DeepEqual(got.Args, []string{"--acp", "--label", "two words"}) {
		t.Fatalf("launch args = %#v", got.Args)
	}
	if !reflect.DeepEqual(got.LaunchArgs(false), got.Args) {
		t.Fatalf("LaunchArgs() = %#v, want configured arguments", got.LaunchArgs(false))
	}
	if !reflect.DeepEqual(got.BackupEntries, []BackupEntry{{Path: ".local-agent/config.json"}}) {
		t.Fatalf("backup entries = %+v", got.BackupEntries)
	}
	if !reflect.DeepEqual(got.AuthPaths, []string{".local-agent/token.json"}) {
		t.Fatalf("auth paths = %v", got.AuthPaths)
	}
	roots := got.SkillRoots("/workspace/project", home)
	if !containsPath(roots, filepath.Join(home, ".config/local-agent/skills")) {
		t.Fatalf("global custom skill root missing from %v", roots)
	}
}

func TestLoadCustomProfilesMissingFile(t *testing.T) {
	profiles, err := LoadCustomProfiles(t.TempDir())
	if err != nil || len(profiles) != 0 {
		t.Fatalf("LoadCustomProfiles() = %v, %v; want no custom profiles", profiles, err)
	}
}

func TestLoadCustomProfilesRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   string
	}{
		{
			name:   "unknown field",
			config: "version: 1\nagents: []\nunknown: true\n",
			want:   "field unknown not found",
		},
		{
			name:   "unsupported version",
			config: "version: 2\nagents: []\n",
			want:   "2",
		},
		{
			name:   "built-in id",
			config: "version: 1\nagents:\n  - id: claude\n    name: Collision\n    command: agent\n",
			want:   "claude",
		},
		{
			name:   "duplicate id",
			config: "version: 1\nagents:\n  - {id: local, name: First, command: agent}\n  - {id: local, name: Second, command: agent}\n",
			want:   "local",
		},
		{
			name:   "parent path",
			config: "version: 1\nagents:\n  - id: local\n    name: Local\n    command: agent\n    backup_paths: [../outside]\n",
			want:   "../outside",
		},
		{
			name:   "absolute path",
			config: "version: 1\nagents:\n  - id: local\n    name: Local\n    command: agent\n    global_skill_dirs: [/etc/skills]\n",
			want:   "/etc/skills",
		},
		{
			name:   "glob path",
			config: "version: 1\nagents:\n  - id: local\n    name: Local\n    command: agent\n    backup_paths: [.local/*]\n",
			want:   ".local/*",
		},
		{
			name:   "empty command",
			config: "version: 1\nagents:\n  - id: local\n    name: Local\n",
			want:   "agents[0]",
		},
		{
			name:   "multiple documents",
			config: "version: 1\nagents: []\n---\nversion: 1\nagents: []\n",
			want:   "agents.yaml",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			configPath := filepath.Join(home, filepath.FromSlash(customProfilesPath))
			if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadCustomProfiles(home)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadCustomProfiles() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestResolveWithCustomProfilesPreservesBuiltInDefault(t *testing.T) {
	custom := []Profile{{ID: "local-agent", Name: "Local Agent", Bin: "/missing/local-agent", Custom: true}}

	explicit, err := ResolveWith("local-agent", "", "", custom)
	if err != nil || explicit.ID != "local-agent" {
		t.Fatalf("explicit custom selection = %+v, %v", explicit, err)
	}
	if _, ok := LookupWith("LOCAL-AGENT", custom); !ok {
		t.Fatal("custom IDs should be resolved case-insensitively")
	}
	defaultProfile, err := ResolveWith("", "", "", custom)
	if err != nil || defaultProfile.ID != Default().ID {
		t.Fatalf("default selection = %+v, %v; want built-in default %q", defaultProfile, err, Default().ID)
	}
	if _, err := ResolveWith("unknown", "", "", custom); err == nil || !strings.Contains(err.Error(), "local-agent") {
		t.Fatalf("unknown profile error = %v; want custom profile in available list", err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	installedCustom := []Profile{{ID: "saved-agent", Name: "Saved Agent", Bin: executable, Custom: true}}
	saved, err := ResolveWith("", "", "saved-agent", installedCustom)
	if err != nil || saved.ID != "saved-agent" {
		t.Fatalf("saved custom selection = %+v, %v", saved, err)
	}
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
}
