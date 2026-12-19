package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/agent"
)

func TestDoctorJSONReportsReadinessWithoutSecrets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MESTRION_LANG", "en")
	path := filepath.Join(home, ".claude", ".credentials.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"token":"doctor-must-not-print-this"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	copilot := filepath.Join(binDir, agent.Copilot().Bin)
	if err := os.WriteFile(copilot, []byte("#!/bin/sh\nprintf 'Copilot CLI 1.2.3\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	var out bytes.Buffer
	if err := Run(context.Background(), []string{"doctor", "--json"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "doctor-must-not-print-this") {
		t.Fatal("doctor output exposed credential contents")
	}
	var report doctorReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report: %v\n%s", err, out.String())
	}
	if report.SQLite3 {
		t.Fatal("doctor reported sqlite3 available when it is absent from PATH")
	}
	var claudeFound, copilotFound bool
	for _, item := range report.Agents {
		switch item.ID {
		case "claude":
			claudeFound = true
			if !item.CredentialsPresent || item.EstimatedBytes == 0 {
				t.Errorf("Claude diagnostics missing credentials or size: %+v", item)
			}
		case "copilot":
			copilotFound = true
			if !item.Installed || item.Version != "Copilot CLI 1.2.3" {
				t.Errorf("Copilot diagnostics incorrect: %+v", item)
			}
		}
	}
	if !claudeFound || !copilotFound {
		t.Fatalf("doctor omitted agents: %+v", report.Agents)
	}
}
