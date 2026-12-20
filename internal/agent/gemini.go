package agent

// Gemini runs the Antigravity CLI (agy), which serves Gemini models.
func Gemini() Profile {
	return Profile{
		ID:                  "gemini",
		Name:                "Gemini",
		Bin:                 "agy",
		InstallCommand:      "curl -fsSL https://antigravity.google/cli/install.sh | bash",
		DocsURL:             "https://antigravity.google/docs/cli",
		Args:                []string{"acp"},
		WorkspaceSkillDirs:  []string{".agents", ".agent", "_agents", "_agent"},
		GlobalSkillDirs:     []string{".gemini/config/skills", ".gemini/antigravity-cli/skills", ".gemini/antigravity-cli/builtin/skills"},
		SkipPermissionsArgs: []string{"--dangerously-skip-permissions"},
		BackupEntries: []BackupEntry{
			{Path: ".gemini/config"},
			{Path: ".gemini/antigravity-cli", Skip: []string{"bin", "log", "cache"}},
			{Path: ".gemini/antigravity-acp"},
			{Path: ".gemini/settings.json"},
			{Path: ".gemini/projects.json"},
			{Path: ".gemini/history"},
		},
		AuthPaths: []string{
			".gemini/oauth_creds.json",
			".gemini/google_accounts.json",
			".gemini/antigravity-acp/acp_token.json",
		},
	}
}
