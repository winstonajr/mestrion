package agent

// Cline runs the Cline CLI in ACP mode.
func Cline() Profile {
	return Profile{
		ID:                 "cline",
		Name:               "Cline",
		Bin:                "cline",
		Args:               []string{"--acp"},
		InstallCommand:     "npm install -g cline",
		DocsURL:            "https://docs.cline.bot/usage/acp",
		LoginHint:          "cline auth",
		WorkspaceSkillDirs: []string{".cline", ".agents"},
		GlobalSkillDirs:    []string{".cline/skills"},
		BackupEntries: []BackupEntry{
			{Path: ".cline", Skip: []string{"data/logs"}},
		},
		AuthPaths: []string{
			".cline/data/secrets.json",
		},
		MCPConfigPaths: []string{
			".cline/data/settings/cline_mcp_settings.json",
		},
	}
}
