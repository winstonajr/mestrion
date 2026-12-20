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
			for _, want := range []string{"mestrion", "msn", "cc", "cx", "gm", "oc", "cp", "backup", "restore", "update", "doctor", "setup", "--fix", "--yes", agentFlag} {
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
