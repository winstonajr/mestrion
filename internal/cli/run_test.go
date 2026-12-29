package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunNonInteractiveJSONAndRedaction(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	prev := runACPFunc
	t.Cleanup(func() { runACPFunc = prev })
	runACPFunc = func(_ context.Context, req runRequest, onEvent func(runEvent)) (runResult, error) {
		ev := runEvent{Type: "message", Text: "token=sk-1234567890abcdef1234", SessionID: "s1"}
		if onEvent != nil {
			onEvent(ev)
		}
		return runResult{
			SessionID:  "s1",
			Output:     "Done. Key: Bearer eyJhbGciOiJIUzI1NiJ9.abc.def and ghp_abcdefghijklmnopqrstuvwxyz123456",
			StopReason: "end_turn",
			Events:     []runEvent{ev},
		}, nil
	}

	var out bytes.Buffer
	err := runNonInteractive(context.Background(), []string{"-p", "hello", "--agent", "claude", "--json"}, nil, &out, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("runNonInteractive() error = %v", err)
	}
	var res runResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode json: %v\n%s", err, out.String())
	}
	if res.Agent != "claude" || res.SessionID != "s1" || res.ExitCode != ExitSuccess {
		t.Fatalf("unexpected result: %+v", res)
	}
	if strings.Contains(res.Output, "eyJhbGciOi") || strings.Contains(res.Output, "ghp_") {
		t.Fatalf("secret leaked in output: %q", res.Output)
	}
	if !strings.Contains(res.Output, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in output: %q", res.Output)
	}
	if len(res.Events) != 1 || strings.Contains(res.Events[0].Text, "sk-1234567890") {
		t.Fatalf("secret leaked in event: %+v", res.Events)
	}
}

func TestRunNonInteractiveJSONLFromStdin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	prev := runACPFunc
	t.Cleanup(func() { runACPFunc = prev })
	runACPFunc = func(_ context.Context, req runRequest, onEvent func(runEvent)) (runResult, error) {
		if req.Prompt != "from stdin" {
			t.Fatalf("prompt = %q, want 'from stdin'", req.Prompt)
		}
		ev := runEvent{Type: "message", Text: "ok", SessionID: "s2"}
		if onEvent != nil {
			onEvent(ev)
		}
		return runResult{SessionID: "s2", Output: "ok", StopReason: "end_turn"}, nil
	}

	var out bytes.Buffer
	err := runNonInteractive(context.Background(), []string{"--agent", "claude", "--output-format", "jsonl"}, strings.NewReader("from stdin\n"), &out, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("runNonInteractive() error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d jsonl lines, want 2:\n%s", len(lines), out.String())
	}
	var last runEvent
	if err := json.Unmarshal([]byte(lines[1]), &last); err != nil {
		t.Fatalf("decode final jsonl event: %v", err)
	}
	if last.Type != "result" || last.Text != "ok" {
		t.Fatalf("unexpected final event: %+v", last)
	}
}

func TestRunNonInteractiveExitCodes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	prev := runACPFunc
	t.Cleanup(func() { runACPFunc = prev })

	cases := []struct {
		name     string
		err      error
		wantCode int
	}{
		{"agent failure", errors.New("boom"), ExitAgentFailure},
		{"permission denied", &ExitError{Code: ExitPermissionDenied, Err: errors.New("denied")}, ExitPermissionDenied},
		{"timeout", &ExitError{Code: ExitTimeout, Err: context.DeadlineExceeded}, ExitTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runACPFunc = func(_ context.Context, _ runRequest, _ func(runEvent)) (runResult, error) {
				return runResult{SessionID: "s3"}, tc.err
			}
			var out bytes.Buffer
			err := runNonInteractive(context.Background(), []string{"-p", "hi", "--agent", "claude", "--json"}, nil, &out, &bytes.Buffer{})
			var exitErr *ExitError
			if !errors.As(err, &exitErr) || exitErr.Code != tc.wantCode {
				t.Fatalf("error = %v, want ExitError code %d", err, tc.wantCode)
			}
			var res runResult
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatalf("decode json: %v", err)
			}
			if res.ExitCode != tc.wantCode {
				t.Fatalf("json exit_code = %d, want %d", res.ExitCode, tc.wantCode)
			}
		})
	}
}

func TestBackupAndRestoreJSONOutput(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	skillDir := filepath.Join(home, ".claude", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "out.tar.gz")

	var bkOut bytes.Buffer
	if err := Run(context.Background(), []string{"backup", "-o", archive, "--agents", "claude", "--json"}, &bkOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("backup --json error = %v", err)
	}
	var bk map[string]any
	if err := json.Unmarshal(bkOut.Bytes(), &bk); err != nil {
		t.Fatalf("decode backup --json: %v\n%s", err, bkOut.String())
	}
	if bk["path"] != archive {
		t.Fatalf("backup path = %v, want %s", bk["path"], archive)
	}

	dest := t.TempDir()
	var rsOut bytes.Buffer
	if err := Run(context.Background(), []string{"restore", "--dest", dest, "--dry-run", "--json", archive}, &rsOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("restore --json error = %v", err)
	}
	var rs map[string]any
	if err := json.Unmarshal(rsOut.Bytes(), &rs); err != nil {
		t.Fatalf("decode restore --json: %v\n%s", err, rsOut.String())
	}
	if rs["dry_run"] != true || rs["dest"] != dest {
		t.Fatalf("unexpected restore json: %+v", rs)
	}
}
