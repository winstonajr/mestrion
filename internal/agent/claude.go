package agent

// Claude runs the Claude Agent SDK ACP adapter (claude-agent-acp), which
// serves Claude Code over ACP.
func Claude() Profile {
	return Profile{
		ID:                    "claude",
		Name:                  "Claude Code",
		Bin:                   "claude-agent-acp",
		InstallCommand:        "npm install -g @agentclientprotocol/claude-agent-acp",
		DocsURL:               "https://github.com/agentclientprotocol/claude-agent-acp",
		LoginHint:             "claude-agent-acp --cli auth login",
		WorkspaceSkillDirs:    []string{".claude"},
		GlobalSkillDirs:       []string{".claude/skills"},
		SkipPermissionsConfig: map[string]string{"mode": "bypassPermissions"},
		ConfigOptions:         true,
		BackupEntries: []BackupEntry{
			{
				Path: ".claude",
				Skip: []string{
					"backups",
					"debug",
					"downloads",
					"ide",
					"session-env",
					"shell-snapshots",
					"statsig",
					"telemetry",
				},
			},
			{Path: ".claude.json"},
		},
		AuthPaths: []string{
			".claude/.credentials.json",
		},
	}
}
