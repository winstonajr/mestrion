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

func TestRunConfigShowAndPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfgPath := agent.ConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"default_agent":"claude","last_agent":"codex","language":"pt-BR","theme":"dark","update_channel":"beta","update_check":false,"backup_excludes":["*.log"],"restore_behavior":"merge","keybindings":{"help":"ctrl+h"}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	var pathOut bytes.Buffer
	if err := Run(context.Background(), []string{"config", "path"}, &pathOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("config path error = %v", err)
	}
	if strings.TrimSpace(pathOut.String()) != cfgPath {
		t.Fatalf("config path = %q, want %q", pathOut.String(), cfgPath)
	}

	var jsonOut bytes.Buffer
	if err := Run(context.Background(), []string{"config", "--json"}, &jsonOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("config --json error = %v", err)
	}
	var decoded configOutput
	if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil {
		t.Fatalf("decode config --json: %v", err)
	}
	if decoded.Path != cfgPath || !decoded.Exists {
		t.Fatalf("unexpected meta: %+v", decoded)
	}
	if decoded.Config.DefaultAgent != "claude" || decoded.Config.UpdateChannel != "beta" || decoded.Config.RestoreBehavior != "merge" {
		t.Fatalf("unexpected config: %+v", decoded.Config)
	}
	if decoded.Config.UpdateCheck == nil || *decoded.Config.UpdateCheck {
		t.Fatalf("expected update_check=false, got %v", decoded.Config.UpdateCheck)
	}

	var textOut bytes.Buffer
	if err := Run(context.Background(), []string{"config"}, &textOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("config error = %v", err)
	}
	for _, want := range []string{cfgPath, "default_agent: claude", "update_channel: beta", "update_check: false", "backup_excludes: *.log", "keybindings.help: ctrl+h"} {
		if !strings.Contains(textOut.String(), want) {
			t.Fatalf("config output missing %q:\n%s", want, textOut.String())
		}
	}
}

func TestDoctorReportsConfigPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var out bytes.Buffer
	if err := Run(context.Background(), []string{"doctor", "--json"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatalf("doctor --json error = %v", err)
	}
	var report doctorReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode doctor report: %v", err)
	}
	want := agent.ConfigPath(home)
	if report.ConfigPath != want {
		t.Fatalf("doctor config_path = %q, want %q", report.ConfigPath, want)
	}
}

func TestUpdateChecksDisabledHonorsEnvOverConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfgPath := agent.ConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"update_check":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MESTRION_NO_UPDATE", "")
	if !updateChecksDisabled() {
		t.Fatal("expected update_check=false in config to disable updates")
	}
	t.Setenv("MESTRION_NO_UPDATE", "0")
	if updateChecksDisabled() {
		t.Fatal("expected MESTRION_NO_UPDATE=0 to override config")
	}
}
