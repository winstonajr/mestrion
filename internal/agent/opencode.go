package agent

// OpenCode runs the OpenCode CLI in ACP mode.
func OpenCode() Profile {
	return Profile{
		ID:                 "opencode",
		Name:               "OpenCode",
		Bin:                "opencode",
		InstallCommand:     "curl -fsSL https://opencode.ai/v2/install | bash",
		DocsURL:            "https://opencode.ai/docs/cli/",
		Args:               []string{"acp"},
		LoginHint:          "opencode auth login",
		WorkspaceSkillDirs: []string{".opencode", ".claude", ".agents"},
		GlobalSkillDirs:    []string{".config/opencode/skills", ".claude/skills", ".agents/skills"},
		ConfigOptions:      true,
		BackupEntries: []BackupEntry{
			{Path: ".config/opencode"},
			{Path: ".local/share/opencode", Skip: []string{"log", "shell", "snapshot", "repos"}, SQLite: true},
		},
		AuthPaths: []string{
			".local/share/opencode/auth.json",
		},
	}
}
