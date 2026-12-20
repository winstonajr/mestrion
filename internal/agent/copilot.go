package agent

// Copilot runs the GitHub Copilot CLI in ACP mode.
func Copilot() Profile {
	return Profile{
		ID:                    "copilot",
		Name:                  "Copilot",
		Bin:                   "copilot",
		InstallCommand:        "curl -fsSL https://gh.io/copilot-install | bash",
		DocsURL:               "https://docs.github.com/en/copilot/how-tos/set-up/install-copilot-cli",
		Args:                  []string{"--acp"},
		LoginHint:             "copilot login",
		WorkspaceSkillDirs:    []string{".github", ".agents", ".claude"},
		GlobalSkillDirs:       []string{".copilot/skills", ".agents/skills"},
		SkipPermissionsConfig: map[string]string{"allow_all": "on"},
		BackupEntries: []BackupEntry{
			{Path: ".copilot", Skip: []string{"logs", "session-state/.session-operation-locks"}},
		},
	}
}
