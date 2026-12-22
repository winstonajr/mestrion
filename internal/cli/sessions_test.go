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
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/sessions"
)

const cliClaudeSession = `{"type":"summary","summary":"Debug deploy pipeline","leafUuid":"leaf-1"}
{"type":"user","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:00:00Z","message":{"role":"user","content":"Fix the deploy script"}}
{"type":"assistant","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:04:00Z","message":{"role":"assistant","content":[{"type":"text","text":"The pipeline uses deploy.sh."}]}}
`

const cliCodexSession = `{"timestamp":"2026-01-02T09:00:00Z","type":"session_meta","payload":{"id":"codex-1","timestamp":"2026-01-02T09:00:00Z","cwd":"/workspace/app"}}
{"timestamp":"2026-01-02T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Draft the release notes"}]}}
{"timestamp":"2026-01-02T09:03:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Here are the release notes."}]}}
`

func writeCLISessionFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setupCLISessions(t *testing.T) string {
	t.Helper()
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeCLISessionFile(t, filepath.Join(home, ".claude", "projects", "-repo", "claude-1.jsonl"), cliClaudeSession)
	writeCLISessionFile(t, filepath.Join(home, ".codex", "sessions", "2026", "01", "02",
		"rollout-2026-01-02T09-00-00-11111111-2222-3333-4444-555555555555.jsonl"), cliCodexSession)
	return home
}

func runSessionsCLI(args ...string) (string, string, error) {
	var out, errOut bytes.Buffer
	err := Run(context.Background(), args, &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestSessionsListCommandJSONAndHuman(t *testing.T) {
	home := setupCLISessions(t)
	out, _, err := runSessionsCLI("sessions", "list", "--json")
	if err != nil {
		t.Fatalf("sessions list --json: %v", err)
	}
	var list []sessions.Session
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode list JSON: %v\n%s", err, out)
	}
	if len(list) != 2 || list[0].ID != "claude-1" || list[1].ID != "codex-1" {
		t.Fatalf("list JSON = %+v", list)
	}
	if list[0].Agent != "claude" || list[0].Title != "Debug deploy pipeline" || !strings.HasPrefix(list[0].Path, home) {
		t.Errorf("claude list JSON = %+v", list[0])
	}

	human, _, err := runSessionsCLI("sessions", "list")
	if err != nil {
		t.Fatalf("sessions list: %v", err)
	}
	for _, want := range []string{"AGENT", "claude", "codex", "claude-1", "Debug deploy pipeline", "2026-01-02T10:04:00Z", "claude-1.jsonl"} {
		if !strings.Contains(human, want) {
			t.Errorf("human list missing %q:\n%s", want, human)
		}
	}

	filtered, _, err := runSessionsCLI("sessions", "list", "--agent", "cc", "--json")
	if err != nil {
		t.Fatalf("sessions list --agent cc: %v", err)
	}
	if err := json.Unmarshal([]byte(filtered), &list); err != nil || len(list) != 1 || list[0].Agent != "claude" {
		t.Fatalf("filtered list = %s, %v", filtered, err)
	}

	unsupportedOut, unsupportedErr, err := runSessionsCLI("sessions", "list", "--agent", "gemini", "--json")
	if err != nil {
		t.Fatalf("unsupported agent list: %v", err)
	}
	if strings.TrimSpace(unsupportedOut) != "[]" || !strings.Contains(unsupportedErr, "not supported") {
		t.Fatalf("unsupported agent output/err = %q / %q", unsupportedOut, unsupportedErr)
	}
	if _, _, err := runSessionsCLI("sessions", "list", "--agent", "unknown"); err == nil {
		t.Fatal("unknown agent should fail")
	}
}

func TestSessionsSearchCommand(t *testing.T) {
	setupCLISessions(t)
	out, _, err := runSessionsCLI("sessions", "search", "pipeline", "--json")
	if err != nil {
		t.Fatalf("sessions search --json: %v", err)
	}
	var matches []sessions.Match
	if err := json.Unmarshal([]byte(out), &matches); err != nil {
		t.Fatalf("decode search JSON: %v\n%s", err, out)
	}
	if len(matches) != 1 || matches[0].ID != "claude-1" || matches[0].Matches < 1 || !strings.Contains(matches[0].Snippet, "pipeline") {
		t.Fatalf("search JSON = %+v", matches)
	}

	human, _, err := runSessionsCLI("sessions", "search", "release", "notes")
	if err != nil {
		t.Fatalf("sessions search human: %v", err)
	}
	if !strings.Contains(human, "codex-1") || !strings.Contains(human, "Draft the release notes") {
		t.Errorf("human search output = %q", human)
	}
	none, _, err := runSessionsCLI("sessions", "search", "absent-token")
	if err != nil || !strings.Contains(none, "No matching sessions.") {
		t.Fatalf("empty search = %q, %v", none, err)
	}
	if _, _, err := runSessionsCLI("sessions", "search"); err == nil {
		t.Fatal("search without query should fail")
	}
}

func TestSessionsExportCommand(t *testing.T) {
	setupCLISessions(t)
	md, _, err := runSessionsCLI("sessions", "export", "claude-1")
	if err != nil {
		t.Fatalf("sessions export md: %v", err)
	}
	for _, want := range []string{"# Debug deploy pipeline", "- Agent: Claude Code", "## User", "Fix the deploy script", "The pipeline uses deploy.sh."} {
		if !strings.Contains(md, want) {
			t.Errorf("export markdown missing %q:\n%s", want, md)
		}
	}

	for _, args := range [][]string{
		{"sessions", "export", "codex-1", "--format", "json"},
		{"sessions", "export", "codex-1", "--json"},
	} {
		out, _, err := runSessionsCLI(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		var tr sessions.Transcript
		if err := json.Unmarshal([]byte(out), &tr); err != nil {
			t.Fatalf("decode export JSON %v: %v\n%s", args, err, out)
		}
		if tr.ID != "codex-1" || tr.Agent != "codex" || len(tr.Messages) != 2 || tr.Messages[1].Text != "Here are the release notes." {
			t.Fatalf("export JSON %v = %+v", args, tr)
		}
	}

	if _, _, err := runSessionsCLI("sessions", "export", "claude-1", "--format", "pdf"); err == nil {
		t.Fatal("unsupported format should fail")
	}
	if _, _, err := runSessionsCLI("sessions", "export", "claude-1", "--json", "--format", "md"); err == nil {
		t.Fatal("--json with --format md should fail")
	}
	if _, _, err := runSessionsCLI("sessions", "export"); err == nil {
		t.Fatal("export without ID should fail")
	}
	if _, _, err := runSessionsCLI("sessions", "export", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing export error = %v", err)
	}
}

func TestSessionsArchiveAndUsageErrors(t *testing.T) {
	home := setupCLISessions(t)
	archive := filepath.Join(t.TempDir(), "sessions.tar.gz")
	if _, err := backup.Create(backup.Options{
		Home:   home,
		Agents: []agent.Profile{agent.Claude(), agent.Codex()},
		Output: archive,
	}); err != nil {
		t.Fatalf("create archive: %v", err)
	}

	out, _, err := runSessionsCLI("sessions", "list", "--archive", archive, "--json")
	if err != nil {
		t.Fatalf("sessions list --archive: %v", err)
	}
	var list []sessions.Session
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 2 {
		t.Fatalf("archive list = %s, %v", out, err)
	}
	for _, s := range list {
		if s.Archive != archive {
			t.Errorf("archive session missing archive path: %+v", s)
		}
	}
	md, _, err := runSessionsCLI("sessions", "export", "codex-1", "--archive", archive)
	if err != nil || !strings.Contains(md, "# Draft the release notes") {
		t.Fatalf("archive export = %q, %v", md, err)
	}
	if _, _, err := runSessionsCLI("sessions", "list", "--identity", "key.txt"); err == nil {
		t.Fatal("--identity without --archive should fail")
	}

	if usage, _, err := runSessionsCLI("sessions", "--help"); err != nil || !strings.Contains(usage, "sessions <command>") || !strings.Contains(usage, "export <id>") {
		t.Fatalf("sessions help = %q, %v", usage, err)
	}
	if _, _, err := runSessionsCLI("sessions"); err == nil {
		t.Fatal("sessions without command should fail")
	}
	if _, _, err := runSessionsCLI("sessions", "bogus"); err == nil {
		t.Fatal("unknown sessions command should fail")
	}
}

// #117: the CLI surfaces malformed-record warnings on stderr (text mode) and
// in the warnings field (JSON mode) without leaking payloads.
func TestSessionsListMalformedWarning(t *testing.T) {
	home := setupCLISessions(t)
	path := filepath.Join(home, ".claude", "projects", "-repo", "claude-1.jsonl")
	writeCLISessionFile(t, path, "{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"ok\"}}\nbroken SECRET-PAYLOAD-3\n")

	_, stderr, err := runSessionsCLI("sessions", "list")
	if err != nil {
		t.Fatalf("sessions list: %v", err)
	}
	if !strings.Contains(stderr, "warning") || !strings.Contains(stderr, "1 malformed") || !strings.Contains(stderr, "lines 2") {
		t.Errorf("stderr = %q, want malformed-record warning", stderr)
	}
	if strings.Contains(stderr, "SECRET-PAYLOAD-3") {
		t.Errorf("stderr leaked malformed payload: %q", stderr)
	}

	out, _, err := runSessionsCLI("sessions", "list", "--json")
	if err != nil {
		t.Fatalf("sessions list --json: %v", err)
	}
	var list []sessions.Session
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode list JSON: %v\n%s", err, out)
	}
	found := false
	for _, s := range list {
		if s.ID == "claude-1" {
			found = len(s.Warnings) == 1 && strings.Contains(s.Warnings[0], "1 malformed")
		}
		if len(s.Warnings) == 0 && s.ID != "codex-1" {
			t.Errorf("clean/unknown session gained warnings: %+v", s)
		}
	}
	if !found {
		t.Errorf("JSON list missing warnings for damaged session: %+v", list)
	}
}
