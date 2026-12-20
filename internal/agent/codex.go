package agent

// Codex runs the OpenAI Codex ACP adapter (codex-acp), which serves Codex
// over ACP.
func Codex() Profile {
	return Profile{
		ID:                    "codex",
		Name:                  "Codex",
		Bin:                   "codex-acp",
		InstallCommand:        "npm install -g @agentclientprotocol/codex-acp",
		DocsURL:               "https://github.com/agentclientprotocol/codex-acp",
		LoginHint:             "codex login",
		WorkspaceSkillDirs:    []string{".agents"},
		GlobalSkillDirs:       []string{".agents/skills", ".codex/skills"},
		SkipPermissionsConfig: map[string]string{"mode": "agent-full-access"},
		BackupEntries: []BackupEntry{
			{
				Path: ".codex",
				Skip: []string{
					".tmp",
					"cache",
					"ipc",
					"log",
					"logs",
					"logs_2.sqlite",
					"logs_2.sqlite-shm",
					"logs_2.sqlite-wal",
					"models_cache.json",
					"shell_snapshots",
					"thread-writer-locks",
					"tmp",
					"vendor_imports",
				},
				SQLite: true,
			},
		},
		AuthPaths: []string{
			".codex/auth.json",
		},
	}
}
