package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
)

func writeSessionTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const claudeSessionFixture = `{"type":"summary","summary":"Debug deploy pipeline","leafUuid":"leaf-1"}
{"type":"user","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:00:00Z","message":{"role":"user","content":"Fix the deploy script"}}
not json at all
{"type":"assistant","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:01:00Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"secret chain"},{"type":"text","text":"Sure, I will inspect the pipeline."},{"type":"tool_use","id":"tool-1","name":"Read","input":{"file_path":"deploy.sh"}}]}}
{"type":"user","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:02:00Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-1","content":"echo deploy"}]}}
{"type":"user","isMeta":true,"cwd":"/repo","timestamp":"2026-01-02T10:03:00Z","message":{"role":"user","content":"meta hidden"}}
{"type":"assistant","cwd":"/repo","sessionId":"claude-1","timestamp":"2026-01-02T10:04:00Z","message":{"role":"assistant","content":[{"type":"text","text":"The pipeline uses deploy.sh."}]}}
`

const codexSessionFixture = `{"timestamp":"2026-01-02T09:00:00Z","type":"session_meta","payload":{"id":"codex-1","timestamp":"2026-01-02T09:00:00Z","cwd":"/workspace/app","originator":"codex_cli_rs"}}
{"timestamp":"2026-01-02T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Draft the release notes"}]}}
{"timestamp":"2026-01-02T09:01:00Z","type":"event_msg","payload":{"type":"user_message","message":"Draft the release notes"}}
{"timestamp":"2026-01-02T09:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Here are the release notes."}]}}
{"timestamp":"2026-01-02T09:02:00Z","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{}"}}
{"timestamp":"2026-01-02T09:02:00Z","type":"event_msg","payload":{"type":"agent_message","message":"Here are the release notes."}}
{"timestamp":"2026-01-02T09:03:00Z","type":"turn_context","payload":{"cwd":"/workspace/app","model":"gpt-5"}}
`

type sessionFixtures struct {
	home        string
	claudePath  string
	codexPath   string
	claudeBytes int64
}

func setupSessionFixtures(t *testing.T) sessionFixtures {
	t.Helper()
	home := t.TempDir()
	claudePath := filepath.Join(home, ".claude", "projects", "-repo", "claude-1.jsonl")
	codexPath := filepath.Join(home, ".codex", "sessions", "2026", "01", "02",
		"rollout-2026-01-02T09-00-00-11111111-2222-3333-4444-555555555555.jsonl")
	writeSessionTestFile(t, claudePath, claudeSessionFixture)
	writeSessionTestFile(t, codexPath, codexSessionFixture)
	return sessionFixtures{home: home, claudePath: claudePath, codexPath: codexPath, claudeBytes: int64(len(claudeSessionFixture))}
}

func TestListSessionsFromLocalAgents(t *testing.T) {
	fx := setupSessionFixtures(t)
	list, err := List(Options{Home: fx.home})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("List returned %d sessions: %+v", len(list), list)
	}
	if list[0].ID != "claude-1" || list[1].ID != "codex-1" {
		t.Fatalf("List order = %q, %q; want newest claude-1 then codex-1", list[0].ID, list[1].ID)
	}
	claude := list[0]
	if claude.Agent != AgentClaude || claude.Title != "Debug deploy pipeline" || claude.Cwd != "/repo" {
		t.Errorf("claude metadata = %+v", claude)
	}
	if want := time.Date(2026, 1, 2, 10, 4, 0, 0, time.UTC); !claude.UpdatedAt.Equal(want) {
		t.Errorf("claude updated = %s, want %s", claude.UpdatedAt, want)
	}
	if claude.Size != fx.claudeBytes || claude.MessageCount != 3 || claude.Path != fx.claudePath || claude.Archive != "" {
		t.Errorf("claude file metadata = %+v", claude)
	}
	codex := list[1]
	if codex.Agent != AgentCodex || codex.Title != "Draft the release notes" || codex.Cwd != "/workspace/app" {
		t.Errorf("codex metadata = %+v", codex)
	}
	if want := time.Date(2026, 1, 2, 9, 3, 0, 0, time.UTC); !codex.UpdatedAt.Equal(want) {
		t.Errorf("codex updated = %s, want %s", codex.UpdatedAt, want)
	}
	if codex.MessageCount != 2 || codex.Path != fx.codexPath {
		t.Errorf("codex file metadata = %+v", codex)
	}

	onlyCodex, err := List(Options{Home: fx.home, Agents: []string{AgentCodex}})
	if err != nil || len(onlyCodex) != 1 || onlyCodex[0].ID != "codex-1" {
		t.Fatalf("codex filter = %+v, %v", onlyCodex, err)
	}
	none, err := List(Options{Home: fx.home, Agents: []string{}})
	if err != nil || len(none) != 0 {
		t.Fatalf("empty filter = %+v, %v; want no sessions", none, err)
	}
}

func TestListSessionsDegradesForMalformedTranscripts(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "projects", "demo", "damaged.jsonl")
	writeSessionTestFile(t, path, "not json\n{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"recovered text\"}}\n")
	list, err := List(Options{Home: home})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != "damaged" || list[0].Title != "recovered text" || list[0].MessageCount != 1 {
		t.Fatalf("malformed transcript result = %+v", list)
	}
}

func TestSearchSessionsUsesVisibleTextOnly(t *testing.T) {
	fx := setupSessionFixtures(t)
	for _, tc := range []struct {
		query string
		id    string
		want  string
	}{
		{"pipeline", "claude-1", "pipeline"},
		{"RELEASE notes", "codex-1", "release notes"},
		{"deploy", "claude-1", "deploy"},
	} {
		matches, err := Search(Options{Home: fx.home}, tc.query)
		if err != nil {
			t.Fatalf("Search(%q): %v", tc.query, err)
		}
		if len(matches) != 1 || matches[0].ID != tc.id {
			t.Fatalf("Search(%q) = %+v, want %s", tc.query, matches, tc.id)
		}
		if matches[0].Matches < 1 || !strings.Contains(strings.ToLower(matches[0].Snippet), strings.ToLower(tc.want)) {
			t.Errorf("Search(%q) matches/snippet = %d/%q", tc.query, matches[0].Matches, matches[0].Snippet)
		}
	}
	for _, hidden := range []string{"secret chain", "meta hidden", "echo deploy", "tool_result"} {
		matches, err := Search(Options{Home: fx.home}, hidden)
		if err != nil {
			t.Fatalf("Search(%q): %v", hidden, err)
		}
		if len(matches) != 0 {
			t.Errorf("Search(%q) unexpectedly matched hidden text: %+v", hidden, matches)
		}
	}
	empty, err := Search(Options{Home: fx.home}, "absent-token")
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("miss = %#v, %v; want empty non-nil slice", empty, err)
	}
	if _, err := Search(Options{Home: fx.home}, "   "); err == nil {
		t.Fatal("empty query should fail")
	}
}

func TestExportSessionMarkdownAndJSON(t *testing.T) {
	fx := setupSessionFixtures(t)
	tr, err := Load(Options{Home: fx.home}, "claude-1")
	if err != nil {
		t.Fatalf("Load claude: %v", err)
	}
	if len(tr.Messages) != 3 || tr.Messages[0].Role != "user" || tr.Messages[1].Role != "assistant" {
		t.Fatalf("claude messages = %+v", tr.Messages)
	}
	md := ExportMarkdown(tr)
	for _, want := range []string{
		"# Debug deploy pipeline", "- Agent: Claude Code", "- Session: claude-1",
		"- Directory: /repo", "## User", "Fix the deploy script",
		"## Assistant", "Sure, I will inspect the pipeline.", "The pipeline uses deploy.sh.",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	for _, hidden := range []string{"secret chain", "echo deploy", "meta hidden"} {
		if strings.Contains(md, hidden) {
			t.Errorf("markdown included hidden content %q:\n%s", hidden, md)
		}
	}

	data, err := ExportJSON(tr)
	if err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	var decoded Transcript
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode export JSON: %v", err)
	}
	if decoded.ID != "claude-1" || decoded.Agent != AgentClaude || len(decoded.Messages) != 3 {
		t.Fatalf("decoded JSON = %+v", decoded)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("JSON export should end with a newline")
	}

	codex, err := Load(Options{Home: fx.home}, "codex-1")
	if err != nil {
		t.Fatalf("Load codex: %v", err)
	}
	if len(codex.Messages) != 2 || codex.Messages[0].Text != "Draft the release notes" || codex.Messages[1].Text != "Here are the release notes." {
		t.Fatalf("codex messages = %+v", codex.Messages)
	}
	codexMD := ExportMarkdown(codex)
	for _, want := range []string{"# Draft the release notes", "- Agent: Codex", "## User", "Here are the release notes."} {
		if !strings.Contains(codexMD, want) {
			t.Errorf("codex markdown missing %q:\n%s", want, codexMD)
		}
	}
}

func TestLoadSessionErrorsAndReadOnly(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	fx := setupSessionFixtures(t)
	before, err := os.Stat(fx.claudePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeContent, err := os.ReadFile(fx.claudePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Options{Home: fx.home}, "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing session error = %v", err)
	}
	if _, err := Load(Options{Home: fx.home}, "  "); err == nil {
		t.Fatal("empty session ID should fail")
	}
	after, err := os.Stat(fx.claudePath)
	if err != nil {
		t.Fatal(err)
	}
	afterContent, err := os.ReadFile(fx.claudePath)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) || string(beforeContent) != string(afterContent) {
		t.Fatal("session discovery or export modified the transcript file")
	}
}

func TestSessionsFromBackupArchive(t *testing.T) {
	fx := setupSessionFixtures(t)
	archive := filepath.Join(t.TempDir(), "sessions.tar.gz")
	if _, err := backup.Create(backup.Options{
		Home:   fx.home,
		Agents: []agent.Profile{agent.Claude(), agent.Codex()},
		Output: archive,
	}); err != nil {
		t.Fatalf("create archive: %v", err)
	}
	list, err := List(Options{Archive: archive})
	if err != nil {
		t.Fatalf("List archive: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("archive sessions = %+v", list)
	}
	for _, s := range list {
		if s.Archive != archive || filepath.IsAbs(s.Path) || !strings.HasPrefix(s.Path, ".") {
			t.Errorf("archive session path/archive = %+v", s)
		}
	}
	matches, err := Search(Options{Archive: archive}, "pipeline")
	if err != nil || len(matches) != 1 || matches[0].ID != "claude-1" {
		t.Fatalf("Search archive = %+v, %v", matches, err)
	}
	tr, err := Load(Options{Archive: archive}, "claude-1")
	if err != nil {
		t.Fatalf("Load archive: %v", err)
	}
	if len(tr.Messages) != 3 || tr.Archive != archive || tr.Path == fx.claudePath {
		t.Fatalf("archive transcript = %+v", tr)
	}
}

func TestSessionsFromEncryptedArchive(t *testing.T) {
	fx := setupSessionFixtures(t)
	recipient, err := age.NewScryptRecipient("sessions passphrase")
	if err != nil {
		t.Fatal(err)
	}
	recipient.SetWorkFactor(10)
	identity, err := age.NewScryptIdentity("sessions passphrase")
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "sessions.tar.gz.age")
	if _, err := backup.Create(backup.Options{
		Home:       fx.home,
		Agents:     []agent.Profile{agent.Claude(), agent.Codex()},
		Recipients: []age.Recipient{recipient},
		Output:     archive,
	}); err != nil {
		t.Fatalf("create encrypted archive: %v", err)
	}
	if _, err := List(Options{Archive: archive}); err == nil {
		t.Fatal("listing an encrypted archive without identities should fail")
	}
	list, err := List(Options{Archive: archive, Identities: []age.Identity{identity}})
	if err != nil || len(list) != 2 {
		t.Fatalf("encrypted archive sessions = %+v, %v", list, err)
	}
	if _, err := Load(Options{Archive: archive, Identities: []age.Identity{identity}}, "codex-1"); err != nil {
		t.Fatalf("load encrypted archive session: %v", err)
	}
}

func TestLoadAmbiguousArchiveSessionID(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	writeSessionTestFile(t, filepath.Join(home, ".claude", "projects", "one", "duplicate.jsonl"),
		"{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"first\"}}\n")
	writeSessionTestFile(t, filepath.Join(home, ".claude", "projects", "two", "duplicate.jsonl"),
		"{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"second\"}}\n")
	archive := filepath.Join(t.TempDir(), "duplicate-sessions.tar.gz")
	if _, err := backup.Create(backup.Options{
		Home:   home,
		Agents: []agent.Profile{agent.Claude()},
		Output: archive,
	}); err != nil {
		t.Fatalf("create archive: %v", err)
	}

	if _, err := Load(Options{Archive: archive}, "duplicate"); err == nil || !strings.Contains(err.Error(), "ambiguous across claude, claude") {
		t.Fatalf("Load duplicate archive ID error = %v", err)
	}
}

func BenchmarkListSessionsFromLargeArchives(b *testing.B) {
	for _, count := range []int{8, 64} {
		b.Run(fmt.Sprintf("%d_sessions", count), func(b *testing.B) {
			archive := func() string {
				home := b.TempDir()
				payload := strings.Repeat("x", 128<<10)
				content := "{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"" + payload + "\"}}\n"
				for i := 0; i < count; i++ {
					path := filepath.Join(home, ".claude", "projects", "large", fmt.Sprintf("session-%03d.jsonl", i))
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						b.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						b.Fatal(err)
					}
				}
				archive := filepath.Join(b.TempDir(), "large-sessions.tar.gz")
				if _, err := backup.Create(backup.Options{
					Home:   home,
					Agents: []agent.Profile{agent.Claude()},
					Output: archive,
				}); err != nil {
					b.Fatalf("create archive: %v", err)
				}
				return archive
			}()
			b.ReportAllocs()
			b.SetBytes(int64(count * 128 << 10))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				list, err := List(Options{Archive: archive})
				if err != nil {
					b.Fatal(err)
				}
				if len(list) != count {
					b.Fatalf("List returned %d sessions, want %d", len(list), count)
				}
			}
		})
	}
}

func TestSessionsInvalidArchive(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "not-backup.tar.gz")
	if err := os.WriteFile(bad, []byte("not a backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := List(Options{Archive: bad}); err == nil {
		t.Fatal("invalid archive should fail")
	}
}

func TestCodexIDFallsBackToFilenameUUID(t *testing.T) {
	home := t.TempDir()
	uuid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	path := filepath.Join(home, ".codex", "sessions", "2025", "12", "01",
		"rollout-2025-12-01T08-00-00-"+uuid+".jsonl")
	writeSessionTestFile(t, path,
		`{"timestamp":"2025-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":"Hello from fallback"}}`+"\n")
	list, err := List(Options{Home: home})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != uuid {
		t.Fatalf("fallback ID = %+v", list)
	}
	if list[0].Title != "Hello from fallback" {
		t.Fatalf("fallback title = %q", list[0].Title)
	}
}

func TestUnsupportedAgentDirectoriesIgnored(t *testing.T) {
	home := t.TempDir()
	writeSessionTestFile(t, filepath.Join(home, ".gemini", "history", "one.jsonl"), `{"type":"user"}`+"\n")
	list, err := List(Options{Home: home})
	if err != nil || len(list) != 0 {
		t.Fatalf("unsupported agent files = %+v, %v", list, err)
	}
	if _, err := Load(Options{Home: home}, "missing"); err == nil {
		t.Fatal("missing session should fail on unsupported formats")
	}
}

// #117: malformed lines are counted/reported (with line numbers, never the
// payload) while surrounding valid records still parse, for both parsers.
func TestMalformedRecordsReportedWithoutPayload(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	writeSessionTestFile(t, filepath.Join(home, ".claude", "projects", "demo", "damaged-claude.jsonl"),
		"{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"before\"}}\n"+
			"not json SECRET-PAYLOAD-1\n"+
			"{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":\"after\"}}\n")
	writeSessionTestFile(t, filepath.Join(home, ".codex", "sessions", "damaged-codex.jsonl"),
		"{\"timestamp\":\"2026-01-02T09:00:00Z\",\"type\":\"session_meta\",\"payload\":{\"id\":\"codex-damaged\"}}\n"+
			"{broken SECRET-PAYLOAD-2\n"+
			"{\"timestamp\":\"2026-01-02T09:01:00Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello\"}}\n")
	writeSessionTestFile(t, filepath.Join(home, ".claude", "projects", "demo", "clean.jsonl"),
		"{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"clean\"}}\n")

	list, err := List(Options{Home: home})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byID := map[string]Session{}
	for _, s := range list {
		byID[s.ID] = s
	}
	for id, wantLines := range map[string]string{
		"damaged-claude": "lines 2",
		"codex-damaged":  "lines 2",
	} {
		s, ok := byID[id]
		if !ok {
			t.Fatalf("session %q missing from %+v", id, list)
		}
		if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "1 malformed") || !strings.Contains(s.Warnings[0], wantLines) {
			t.Errorf("%s warnings = %v, want one diagnostic naming %s", id, s.Warnings, wantLines)
		}
		if s.MessageCount != 2 && id == "damaged-claude" {
			t.Errorf("claude valid records around malformed line lost: %+v", s)
		}
		for _, w := range s.Warnings {
			if strings.Contains(w, "SECRET-PAYLOAD") {
				t.Errorf("warning leaked malformed payload: %q", w)
			}
		}
	}
	if clean := byID["clean"]; len(clean.Warnings) != 0 {
		t.Errorf("valid transcript gained warnings: %v", clean.Warnings)
	}

	tr, err := Load(Options{Home: home}, "damaged-claude")
	if err != nil {
		t.Fatalf("Load damaged: %v", err)
	}
	if len(tr.Messages) != 2 || tr.Messages[1].Text != "after" || len(tr.Warnings) != 1 {
		t.Errorf("loaded damaged transcript = %+v", tr)
	}
	data, err := ExportJSON(tr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SECRET-PAYLOAD") {
		t.Errorf("exported JSON leaked malformed payload:\n%s", data)
	}
}
