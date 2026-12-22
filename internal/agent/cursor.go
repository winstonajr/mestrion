package agent

// Cursor runs the official Cursor Agent CLI in ACP mode.
func Cursor() Profile {
	return Profile{
		ID:                 "cursor",
		Name:               "Cursor",
		Bin:                "agent",
		Args:               []string{"acp"},
		InstallCommand:     "curl https://cursor.com/install -fsS | bash",
		DocsURL:            "https://cursor.com/docs/cli/using",
		LoginHint:          "agent login",
		WorkspaceSkillDirs: []string{".cursor", ".agents"},
		GlobalSkillDirs:    []string{".cursor/skills"},
		BackupEntries: []BackupEntry{
			{Path: ".cursor", Skip: []string{"cache", "logs"}},
		},
		AuthPaths: []string{
			".cursor/auth.json",
		},
		MCPConfigPaths: []string{
			".cursor/mcp.json",
		},
	}
}
