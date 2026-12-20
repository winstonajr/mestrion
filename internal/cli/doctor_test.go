package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/winstonajr/mestrion/internal/agent"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("MESTRION_TEST_ACP_MODE"); mode != "" {
		runFakeACPAgent(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakeACPAgent(mode string) {
	if mode == "exit" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if mode == "timeout" {
			continue
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return
		}
		if mode == "protocol_failure" {
			fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"error\":{\"code\":-32000,\"message\":\"test failure\"}}\n", request.ID)
			return
		}
		if request.Method != "initialize" {
			fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"error\":{\"code\":-32601,\"message\":\"unexpected method\"}}\n", request.ID)
			return
		}
		fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"protocolVersion\":1}}\n", request.ID)
		return
	}
}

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
	if strings.Contains(out.String(), `"acp_initialization"`) {
		t.Fatal("doctor included ACP results without the opt-in flag")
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

func missingAdaptersEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MESTRION_LANG", "en")
	t.Setenv("PATH", t.TempDir())
}

func stubInstaller(t *testing.T, run func(context.Context, string, io.Writer) error) {
	t.Helper()
	original := installAdapter
	installAdapter = run
	t.Cleanup(func() { installAdapter = original })
}

func TestDoctorJSONReportsSetupMetadataForMissingAgents(t *testing.T) {
	missingAdaptersEnv(t)

	var out, errOut bytes.Buffer
	if err := Run(context.Background(), []string{"doctor", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("doctor --json: %v", err)
	}
	var report doctorReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report: %v\n%s", err, out.String())
	}
	missing := 0
	for _, item := range report.Agents {
		if item.Binary == "" || item.DocsURL == "" {
			t.Errorf("agent %s missing binary or docs URL: %+v", item.ID, item)
		}
		if item.Installed {
			continue
		}
		missing++
		if item.InstallCommand == "" {
			t.Errorf("missing agent %s has no install command", item.ID)
		}
	}
	if missing != len(agent.All()) {
		t.Fatalf("missing agents = %d, want %d", missing, len(agent.All()))
	}
}

func TestDoctorFixSkipsInstalledAdapters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MESTRION_LANG", "en")
	binDir := t.TempDir()
	for _, profile := range agent.All() {
		script := "#!/bin/sh\nprintf 'test 1.0.0\\n'\n"
		if err := os.WriteFile(filepath.Join(binDir, profile.Bin), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)
	var calls []string
	stubInstaller(t, func(_ context.Context, command string, _ io.Writer) error {
		calls = append(calls, command)
		return nil
	})

	var out, errOut bytes.Buffer
	if err := runDoctor(context.Background(), []string{"--fix"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("doctor --fix: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("installer ran for installed adapters: %v", calls)
	}
	if strings.Contains(errOut.String(), "not installed") {
		t.Fatalf("unexpected install prompt for installed adapters: %q", errOut.String())
	}
}

func TestDoctorFixDeclinedDoesNotRunInstaller(t *testing.T) {
	missingAdaptersEnv(t)
	var calls []string
	stubInstaller(t, func(_ context.Context, command string, _ io.Writer) error {
		calls = append(calls, command)
		return nil
	})

	var out, errOut bytes.Buffer
	input := strings.Repeat("n\n", len(agent.All()))
	if err := runDoctor(context.Background(), []string{"--fix"}, strings.NewReader(input), &out, &errOut); err != nil {
		t.Fatalf("doctor --fix: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("installer ran without consent: %v", calls)
	}
	if !strings.Contains(out.String(), "binary: claude-agent-acp") ||
		!strings.Contains(out.String(), "install: npm install -g @agentclientprotocol/claude-agent-acp") ||
		!strings.Contains(out.String(), "docs: https://github.com/agentclientprotocol/claude-agent-acp") {
		t.Fatalf("report missing setup guidance: %q", out.String())
	}
	if !strings.Contains(errOut.String(), "Skipped Claude Code.") {
		t.Fatalf("declined install missing skip message: %q", errOut.String())
	}
}

func TestDoctorFixInstallsOnlyConfirmedAdapters(t *testing.T) {
	missingAdaptersEnv(t)
	var calls []string
	stubInstaller(t, func(_ context.Context, command string, _ io.Writer) error {
		calls = append(calls, command)
		return nil
	})

	var out, errOut bytes.Buffer
	if err := runDoctor(context.Background(), []string{"--fix"}, strings.NewReader("y\n"), &out, &errOut); err != nil {
		t.Fatalf("doctor --fix: %v", err)
	}
	if len(calls) != 1 || calls[0] != agent.Claude().InstallCommand {
		t.Fatalf("installer calls = %v, want only %q", calls, agent.Claude().InstallCommand)
	}
}

func TestDoctorFixYesInstallsMissingAdapters(t *testing.T) {
	missingAdaptersEnv(t)
	var calls []string
	stubInstaller(t, func(_ context.Context, command string, _ io.Writer) error {
		calls = append(calls, command)
		return nil
	})

	var out, errOut bytes.Buffer
	if err := runDoctor(context.Background(), []string{"--fix", "--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("doctor --fix --yes: %v", err)
	}
	if len(calls) != len(agent.All()) {
		t.Fatalf("installer calls = %d, want %d", len(calls), len(agent.All()))
	}
	for _, profile := range agent.All() {
		found := false
		for _, command := range calls {
			if command == profile.InstallCommand {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("installer never ran %q", profile.InstallCommand)
		}
	}
	if !strings.Contains(errOut.String(), "Installed Claude Code.") {
		t.Fatalf("missing success message: %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Next: run codex login to authenticate.") {
		t.Fatalf("missing login hint: %q", errOut.String())
	}
}

func TestDoctorFixReportsFailedInstall(t *testing.T) {
	missingAdaptersEnv(t)
	stubInstaller(t, func(_ context.Context, _ string, _ io.Writer) error {
		return errors.New("boom")
	})

	var out, errOut bytes.Buffer
	err := runDoctor(context.Background(), []string{"--fix", "-y"}, strings.NewReader(""), &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("doctor --fix error = %v, want install failure", err)
	}
	if !strings.Contains(errOut.String(), "Failed to install Claude Code: boom") {
		t.Fatalf("missing failure message: %q", errOut.String())
	}
}

func TestDoctorFixRejectsJSONOutput(t *testing.T) {
	missingAdaptersEnv(t)
	var out, errOut bytes.Buffer
	err := runDoctor(context.Background(), []string{"--json", "--fix"}, strings.NewReader(""), &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--json") {
		t.Fatalf("doctor --json --fix error = %v, want conflict", err)
	}
}

func TestSetupCommandInstallsMissingAdapters(t *testing.T) {
	missingAdaptersEnv(t)
	calls := 0
	stubInstaller(t, func(_ context.Context, _ string, _ io.Writer) error {
		calls++
		return nil
	})

	var out, errOut bytes.Buffer
	if err := runSetup(context.Background(), []string{"--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("setup --yes: %v", err)
	}
	if calls != len(agent.All()) {
		t.Fatalf("installer calls = %d, want %d", calls, len(agent.All()))
	}
}

func TestDoctorACPTimeoutValidation(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "timeout requires ACP opt-in", args: []string{"--acp-timeout", "1s"}, want: "--acp-timeout requires --acp"},
		{name: "timeout is bounded", args: []string{"--acp", "--acp-timeout", "31s"}, want: "no more than 30s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runDoctor(context.Background(), tt.args, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("runDoctor() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

func TestDoctorACPResultJSONShape(t *testing.T) {
	data, err := json.Marshal(doctorAgent{
		ACPInitialization: &doctorACPResult{Status: "initialized"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		ACPInitialization struct {
			Status string `json:"status"`
		} `json:"acp_initialization"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.ACPInitialization.Status != "initialized" {
		t.Fatalf("ACP status = %q, want initialized", result.ACPInitialization.Status)
	}
}

func TestDoctorACPInitialization(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	profile := agent.Profile{
		ID:   "doctor-test",
		Name: "Doctor Test Agent",
		Bin:  executable,
		Args: []string{"-test.run=^TestDoctorACPHelper$"},
	}
	tests := []struct {
		name       string
		mode       string
		timeout    time.Duration
		wantStatus string
	}{
		{name: "initialized", mode: "success", timeout: 5 * time.Second, wantStatus: "initialized"},
		{name: "protocol failure", mode: "protocol_failure", timeout: 5 * time.Second, wantStatus: "failed"},
		{name: "process exits before initialize", mode: "exit", timeout: 5 * time.Second, wantStatus: "failed"},
		{name: "timeout", mode: "timeout", timeout: 300 * time.Millisecond, wantStatus: "timeout"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MESTRION_TEST_ACP_MODE", tt.mode)
			result := checkACPInitialization(profile, tt.timeout)
			if result.Status != tt.wantStatus {
				t.Fatalf("checkACPInitialization() status = %q, want %q", result.Status, tt.wantStatus)
			}
		})
	}
}
