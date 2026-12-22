package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompletionScriptsCoverBothNamesAgentsAndSubcommands(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			var out bytes.Buffer
			if err := runCompletion([]string{shell}, &out); err != nil {
				t.Fatal(err)
			}
			script := out.String()
			agentFlag := "--agent"
			if shell == "fish" {
				agentFlag = "-l agent"
			}
			for _, want := range []string{"mestrion", "msn", "cc", "cx", "gm", "oc", "cp", "backup", "restore", "sessions", "list", "search", "export", "update", "doctor", "setup", "--fix", "--yes", agentFlag} {
				needle := want
				if shell == "fish" && strings.HasPrefix(want, "--") {
					needle = `-l "` + strings.TrimPrefix(want, "--") + `"`
				}
				if !strings.Contains(script, needle) {
					t.Errorf("%s completion missing %q", shell, want)
				}
			}
		})
	}
}

func TestCompletionRejectsUnknownShell(t *testing.T) {
	if err := runCompletion([]string{"tcsh"}, &bytes.Buffer{}); err == nil {
		t.Fatal("runCompletion(tcsh) should fail")
	}
}

func TestCompletionScriptsIncludeContextAwareOptionsAndFiles(t *testing.T) {
	fileMarkers := map[string]string{
		"bash":       "compgen -f",
		"zsh":        "_files",
		"fish":       "__fish_seen_subcommand_from restore rs",
		"powershell": "Get-ChildItem",
	}
	flags := []string{"--agents", "--include-auth", "--encrypt", "--recipient", "--force", "--jobs", "--merge", "--backup-existing", "--list", "-o", "--dest", "--identity", "--archive", "--format", "--json", "--dry-run", "--remote-bin", "--yes"}
	for shell, marker := range fileMarkers {
		t.Run(shell, func(t *testing.T) {
			var out bytes.Buffer
			if err := runCompletion([]string{shell}, &out); err != nil {
				t.Fatal(err)
			}
			script := out.String()
			if !strings.Contains(script, marker) {
				t.Errorf("%s completion missing file completion marker %q", shell, marker)
			}
			for _, want := range []string{"backup", "bk", "restore", "rs", "migrate", "sessions"} {
				if !strings.Contains(script, want) {
					t.Errorf("%s completion missing subcommand %q", shell, want)
				}
			}
			for _, flag := range flags {
				needle := flag
				switch {
				case shell == "fish" && strings.HasPrefix(flag, "--"):
					needle = "-l " + strings.TrimPrefix(flag, "--")
				case shell == "fish":
					needle = "-s " + strings.TrimPrefix(flag, "-")
				}
				if !strings.Contains(script, needle) {
					t.Errorf("%s completion missing context-aware flag %q", shell, flag)
				}
			}
		})
	}
}
