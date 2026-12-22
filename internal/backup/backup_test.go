package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/agent"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTar(t *testing.T, archive string) (Manifest, map[string]string) {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close archive: %v", err)
		}
	}()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := gz.Close(); err != nil {
			t.Errorf("close gzip reader: %v", err)
		}
	}()
	tr := tar.NewReader(gz)
	var m Manifest
	files := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		switch hdr.Typeflag {
		case tar.TypeReg:
			b := make([]byte, hdr.Size)
			if _, err := io.ReadFull(tr, b); err != nil {
				t.Fatal(err)
			}
			if hdr.Name == ManifestName {
				if err := json.Unmarshal(b, &m); err != nil {
					t.Fatal(err)
				}
				continue
			}
			files[hdr.Name] = string(b)
		case tar.TypeSymlink:
			files[hdr.Name] = "->" + hdr.Linkname
		}
	}
	return m, files
}

func TestRestoreDryRunAccountingAndConflicts(t *testing.T) {
	home := t.TempDir()
	settings := `{"model":"sonnet"}`
	history := "{\"type\":\"user\"}\n"
	writeFile(t, filepath.Join(home, ".claude/settings.json"), settings)
	writeFile(t, filepath.Join(home, ".claude/projects/demo/session.jsonl"), history)

	linkCreated := false
	if err := os.Symlink("settings.json", filepath.Join(home, ".claude/settings-link")); err != nil {
		t.Logf("symlink accounting assertion skipped: %v", err)
	} else {
		linkCreated = true
	}

	archive := filepath.Join(t.TempDir(), "dry-run.tar.gz")
	created, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	dest := filepath.Join(t.TempDir(), "empty-home")
	dry, err := Restore(RestoreOptions{Archive: archive, Home: dest, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run restore: %v", err)
	}
	if dry.Files != 2 {
		t.Errorf("dry-run files = %d, want 2", dry.Files)
	}
	wantBytes := int64(len(settings) + len(history))
	if dry.Bytes != wantBytes {
		t.Errorf("dry-run bytes = %d, want %d", dry.Bytes, wantBytes)
	}
	if linkCreated && dry.Symlinks != 1 {
		t.Errorf("dry-run symlinks = %d, want 1", dry.Symlinks)
	}
	wantManifestFiles := 2
	if linkCreated {
		wantManifestFiles++
	}
	if created.Manifest.Files != wantManifestFiles || dry.Manifest.Files != wantManifestFiles {
		t.Errorf("manifest files = %d (dry-run %d), want %d",
			created.Manifest.Files, dry.Manifest.Files, wantManifestFiles)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run created destination: %v", err)
	}

	conflictDest := t.TempDir()
	settingsPath := filepath.Join(conflictDest, ".claude/settings.json")
	writeFile(t, settingsPath, "keep existing")
	conflict, err := Restore(RestoreOptions{Archive: archive, Home: conflictDest, DryRun: true})
	if err == nil {
		t.Fatal("dry-run restore over an existing file should report a conflict")
	}
	if len(conflict.Conflicts) != 1 || conflict.Conflicts[0] != ".claude/settings.json" {
		t.Errorf("dry-run conflicts = %v, want [.claude/settings.json]", conflict.Conflicts)
	}
	if got, err := os.ReadFile(settingsPath); err != nil || string(got) != "keep existing" {
		t.Errorf("dry run changed existing file: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(conflictDest, ".claude/projects/demo/session.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run restored a non-conflicting file: %v", err)
	}
}

func manifestAgentIDs(manifest Manifest) []string {
	ids := make([]string, 0, len(manifest.Agents))
	for _, entry := range manifest.Agents {
		ids = append(ids, entry.ID)
	}
	return ids
}

func buildFakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	// OpenCode
	writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), `{"plugin":["ai-memory"]}`)
	writeFile(t, filepath.Join(home, ".local/share/opencode/auth.json"), `{"token":"secret"}`)
	writeFile(t, filepath.Join(home, ".local/share/opencode/log/opencode.log"), "noise")
	writeFile(t, filepath.Join(home, ".local/share/opencode/tool-output/tool_1"), "output")
	writeFile(t, filepath.Join(home, ".local/share/opencode/opencode.db-wal"), "wal-noise")
	// Copilot
	writeFile(t, filepath.Join(home, ".copilot/config.json"), `{"theme":"dark"}`)
	writeFile(t, filepath.Join(home, ".copilot/session-state/cb0ee2f6/events.jsonl"), `{"type":"user"}`+"\n")
	writeFile(t, filepath.Join(home, ".copilot/session-state/.session-operation-locks/cb0ee2f6.lock"), "lock")
	// Gemini
	writeFile(t, filepath.Join(home, ".gemini/config/skills/eng/SKILL.md"), "# Eng")
	writeFile(t, filepath.Join(home, ".gemini/antigravity-cli/conversations/abc.db"), "conv")
	writeFile(t, filepath.Join(home, ".gemini/antigravity-cli/bin/agy"), "binary")
	writeFile(t, filepath.Join(home, ".gemini/antigravity-cli/settings.json"), `{}`)
	writeFile(t, filepath.Join(home, ".gemini/oauth_creds.json"), `{"token":"secret"}`)
	writeFile(t, filepath.Join(home, ".gemini/history/one.jsonl"), "{}")
	// Claude Code
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"sonnet"}`)
	writeFile(t, filepath.Join(home, ".claude/skills/review/SKILL.md"), "# Review")
	writeFile(t, filepath.Join(home, ".claude/projects/-repo/session.jsonl"), `{"type":"user"}`+"\n")
	writeFile(t, filepath.Join(home, ".claude/debug/log.txt"), "noise")
	writeFile(t, filepath.Join(home, ".claude/.credentials.json"), `{"token":"secret"}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"ai-memory":{}}}`)
	// Codex
	writeFile(t, filepath.Join(home, ".codex/config.toml"), "model = \"gpt-6-luna\"\n")
	writeFile(t, filepath.Join(home, ".codex/sessions/2026/rollout.jsonl"), `{"type":"session"}`+"\n")
	writeFile(t, filepath.Join(home, ".codex/skills/custom/SKILL.md"), "# Custom")
	writeFile(t, filepath.Join(home, ".codex/auth.json"), `{"token":"secret"}`)
	writeFile(t, filepath.Join(home, ".codex/cache/big.bin"), "noise")
	writeFile(t, filepath.Join(home, ".codex/logs_2.sqlite"), "log-noise")
	writeFile(t, filepath.Join(home, ".codex/models_cache.json"), "{}")
	// Cursor Agent CLI
	writeFile(t, filepath.Join(home, ".cursor/cli-config.json"), `{"model":"auto"}`)
	writeFile(t, filepath.Join(home, ".cursor/chats/session-1/store.db"), "cursor session")
	writeFile(t, filepath.Join(home, ".cursor/auth.json"), `{"token":"cursor-secret"}`)
	// Cline CLI
	writeFile(t, filepath.Join(home, ".cline/data/settings/globalState.json"), `{"mode":"act"}`)
	writeFile(t, filepath.Join(home, ".cline/data/tasks/task-1/task.json"), "cline session")
	writeFile(t, filepath.Join(home, ".cline/data/secrets.json"), `{"apiKey":"cline-secret"}`)
	// Shared + symlinked skills
	writeFile(t, filepath.Join(home, ".agents/skills/shared/SKILL.md"), "# Shared")
	if err := os.MkdirAll(filepath.Join(home, ".copilot/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".gemini/config/skills/eng"), filepath.Join(home, ".copilot/skills/eng")); err != nil {
		t.Fatal(err)
	}
	// Outside-home symlink must be skipped.
	if err := os.Symlink("/etc/passwd", filepath.Join(home, ".copilot/skills/outside")); err != nil {
		t.Fatal(err)
	}

	// OpenCode SQLite database with tokens and session history.
	sqlite, err := exec.LookPath("sqlite3")
	if err != nil {
		writeFile(t, filepath.Join(home, ".codex/state_1.sqlite"), "fake-sqlite")
		writeFile(t, filepath.Join(home, ".local/share/opencode/opencode.db"), "fake-sqlite")
		return home
	}
	writeFile(t, filepath.Join(home, ".codex/state_1.sqlite-wal"), "wal-noise")
	db := filepath.Join(home, ".local/share/opencode/opencode.db")
	script := `
CREATE TABLE account(id TEXT PRIMARY KEY, email TEXT);
CREATE TABLE credential(id TEXT PRIMARY KEY, value TEXT);
CREATE TABLE env_secret(id TEXT PRIMARY KEY, value TEXT);
CREATE TABLE session(id TEXT PRIMARY KEY, title TEXT);
INSERT INTO account VALUES ('a1','win@example.com');
INSERT INTO credential VALUES ('c1','sk-secret');
INSERT INTO env_secret VALUES ('e1','env-secret');
INSERT INTO session VALUES ('s1','minha sessão');
`
	cmd := exec.Command(sqlite, db)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite setup: %v: %s", err, out)
	}
	codexDB := filepath.Join(home, ".codex/state_1.sqlite")
	cmd = exec.Command(sqlite, codexDB)
	cmd.Stdin = strings.NewReader(`
CREATE TABLE threads(id TEXT PRIMARY KEY, title TEXT);
INSERT INTO threads VALUES ('t1','codex session');
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("codex sqlite setup: %v: %s", err, out)
	}
	return home
}

func TestCreateAndRestoreRoundTrip(t *testing.T) {
	home := buildFakeHome(t)
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	var backupProgressDone, backupProgressTotal int
	res, err := Create(Options{
		Home:          home,
		Agents:        agent.All(),
		IncludeShared: true,
		Output:        archive,
		Progress: func(done, total int) error {
			backupProgressDone, backupProgressTotal = done, total
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if backupProgressTotal == 0 || backupProgressDone != backupProgressTotal {
		t.Fatalf("backup progress ended at %d/%d", backupProgressDone, backupProgressTotal)
	}
	if res.Size == 0 || res.Manifest.Format != Format {
		t.Fatalf("unexpected result: %+v", res)
	}
	manifest, files := readTar(t, archive)

	for _, banned := range []string{
		"files/.local/share/opencode/auth.json",
		"files/.gemini/oauth_creds.json",
		"files/.claude/.credentials.json",
		"files/.claude/debug/log.txt",
		"files/.codex/auth.json",
		"files/.codex/cache/big.bin",
		"files/.codex/logs_2.sqlite",
		"files/.codex/models_cache.json",
		"files/.codex/state_1.sqlite-wal",
		"files/.local/share/opencode/log/opencode.log",
		"files/.local/share/opencode/opencode.db-wal",
		"files/.local/share/opencode/opencode.db-shm",
		"files/.copilot/session-state/.session-operation-locks/cb0ee2f6.lock",
		"files/.gemini/antigravity-cli/bin/agy",
		"files/.copilot/skills/outside",
		"files/.cursor/auth.json",
		"files/.cline/data/secrets.json",
	} {
		if _, ok := files[banned]; ok {
			t.Errorf("archive should not contain %s", banned)
		}
	}
	for _, want := range []string{
		"files/.config/opencode/opencode.json",
		"files/.local/share/opencode/opencode.db",
		"files/.copilot/config.json",
		"files/.copilot/session-state/cb0ee2f6/events.jsonl",
		"files/.copilot/skills/eng",
		"files/.gemini/config/skills/eng/SKILL.md",
		"files/.gemini/antigravity-cli/conversations/abc.db",
		"files/.gemini/history/one.jsonl",
		"files/.claude/settings.json",
		"files/.claude/skills/review/SKILL.md",
		"files/.claude/projects/-repo/session.jsonl",
		"files/.claude.json",
		"files/.codex/config.toml",
		"files/.codex/sessions/2026/rollout.jsonl",
		"files/.codex/skills/custom/SKILL.md",
		"files/.codex/state_1.sqlite",
		"files/.cursor/cli-config.json",
		"files/.cursor/chats/session-1/store.db",
		"files/.cline/data/settings/globalState.json",
		"files/.cline/data/tasks/task-1/task.json",
		"files/.agents/skills/shared/SKILL.md",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("archive missing %s", want)
		}
	}
	if got := files["files/.copilot/skills/eng"]; got != "->../../.gemini/config/skills/eng" {
		t.Errorf("symlink target = %q", got)
	}
	if len(manifest.Agents) < 8 {
		t.Errorf("manifest agents = %+v", manifest.Agents)
	}
	if manifest.Format != Format || len(manifest.Hashes) == 0 {
		t.Fatalf("manifest format = %q, hashes = %d; want %q with per-file hashes", manifest.Format, len(manifest.Hashes), Format)
	}
	for _, fileHash := range manifest.Hashes {
		name := payloadPrefix + fileHash.Path
		content, ok := files[name]
		if !ok {
			t.Fatalf("manifest hash references missing entry %q", name)
		}
		if strings.HasPrefix(content, "->") {
			t.Fatalf("manifest should not hash symlink %q", name)
		}
		sum := sha256.Sum256([]byte(content))
		if fileHash.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("manifest hash for %q = %s, want %x", fileHash.Path, fileHash.SHA256, sum)
		}
	}
	verified, err := Verify(archive, nil)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verified.Files == 0 || verified.Symlinks == 0 || verified.Bytes != manifest.Bytes {
		t.Fatalf("Verify result = %+v, manifest = %+v", verified, manifest)
	}

	// Verify the SQLite snapshot dropped secrets but kept sessions.
	if data, ok := files["files/.local/share/opencode/opencode.db"]; ok {
		snap := filepath.Join(t.TempDir(), "snap.db")
		writeFile(t, snap, data)
		sqlite, err := exec.LookPath("sqlite3")
		if err == nil {
			out, err := exec.Command(sqlite, snap, "select count(*) from session;").Output()
			if err != nil || strings.TrimSpace(string(out)) != "1" {
				t.Errorf("session count = %q, %v", out, err)
			}
			for _, table := range []string{"account", "credential", "env_secret"} {
				out, _ := exec.Command(sqlite, snap, "select count(*) from "+table+";").Output()
				if strings.TrimSpace(string(out)) != "0" {
					t.Errorf("table %s not scrubbed: %q", table, out)
				}
				// Make sure the secret strings are gone from the raw file too.
				if strings.Contains(string(data), "sk-secret") || strings.Contains(string(data), "env-secret") || strings.Contains(string(data), "win@example.com") {
					t.Errorf("secret bytes still present after scrubbing %s", table)
				}
			}
		}
	}

	// Dry run writes nothing.
	dest := t.TempDir()
	dry, err := Restore(RestoreOptions{Archive: archive, Home: dest, DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.Files == 0 {
		t.Errorf("dry run files = 0")
	}
	if _, err := os.Stat(filepath.Join(dest, ".copilot/config.json")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote a file")
	}

	// Real restore.
	var restoreProgressDone, restoreProgressTotal int
	rr, err := Restore(RestoreOptions{
		Archive: archive,
		Home:    dest,
		Progress: func(done, total int) error {
			restoreProgressDone, restoreProgressTotal = done, total
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restoreProgressTotal == 0 || restoreProgressDone != restoreProgressTotal {
		t.Fatalf("restore progress ended at %d/%d", restoreProgressDone, restoreProgressTotal)
	}
	if rr.Files == 0 || rr.Symlinks == 0 {
		t.Errorf("restore result: %+v", rr)
	}
	for _, rel := range []string{
		".config/opencode/opencode.json",
		".local/share/opencode/opencode.db",
		".copilot/config.json",
		".copilot/session-state/cb0ee2f6/events.jsonl",
		".gemini/config/skills/eng/SKILL.md",
		".gemini/history/one.jsonl",
		".claude/settings.json",
		".claude.json",
		".codex/config.toml",
		".codex/sessions/2026/rollout.jsonl",
		".cursor/cli-config.json",
		".cursor/chats/session-1/store.db",
		".cline/data/settings/globalState.json",
		".cline/data/tasks/task-1/task.json",
		".agents/skills/shared/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Errorf("restored file missing %s: %v", rel, err)
		}
	}
	link, err := os.Readlink(filepath.Join(dest, ".copilot/skills/eng"))
	if err != nil || filepath.ToSlash(link) != "../../.gemini/config/skills/eng" {
		t.Errorf("restored symlink = %q, %v", link, err)
	}
	for name, expected := range files {
		rel := strings.TrimPrefix(name, payloadPrefix)
		dst := filepath.Join(dest, filepath.FromSlash(rel))
		if strings.HasPrefix(expected, "->") {
			got, err := os.Readlink(dst)
			if err != nil || filepath.ToSlash(got) != strings.TrimPrefix(expected, "->") {
				t.Errorf("restored symlink %s = %q, %v; want %q", rel, got, err, strings.TrimPrefix(expected, "->"))
			}
			continue
		}
		got, err := os.ReadFile(dst)
		if err != nil {
			t.Errorf("read restored file %s: %v", rel, err)
			continue
		}
		if string(got) != expected {
			t.Errorf("restored file %s differs from archive contents", rel)
		}
	}

	// Restoring again without force must fail and keep files.
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest}); err == nil {
		t.Errorf("second restore without force should fail")
	}
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Force: true}); err != nil {
		t.Errorf("force restore: %v", err)
	}
}

func TestBackupSkipsSQLiteCompanionsWithoutSnapshotTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".local/share/opencode/opencode.db"), "db")
	writeFile(t, filepath.Join(home, ".local/share/opencode/opencode.db-wal"), "wal")
	writeFile(t, filepath.Join(home, ".local/share/opencode/opencode.db-shm"), "shm")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{Home: home, Agents: []agent.Profile{agent.OpenCode()}, Output: archive}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	_, files := readTar(t, archive)
	if _, ok := files["files/.local/share/opencode/opencode.db"]; !ok {
		t.Error("archive missing opencode.db")
	}
	for _, banned := range []string{
		"files/.local/share/opencode/opencode.db-wal",
		"files/.local/share/opencode/opencode.db-shm",
	} {
		if _, ok := files[banned]; ok {
			t.Errorf("archive should not contain %s", banned)
		}
	}
}

func TestRestoreSelectedAgentsIncludesSharedAndPreservesUnselectedState(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), "claude settings")
	writeFile(t, filepath.Join(home, ".codex/config.toml"), "codex config")
	writeFile(t, filepath.Join(home, ".agents/skills/shared/SKILL.md"), "shared skill")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude(), agent.Codex()},
		IncludeShared: true, Output: archive,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".codex/config.toml"), "existing codex config")
	options := RestoreOptions{
		Archive: archive, Home: dest, Agents: []agent.Profile{agent.Claude()},
		IncludeShared: true,
	}
	dry, err := Restore(RestoreOptions{
		Archive: options.Archive, Home: options.Home, Agents: options.Agents,
		IncludeShared: options.IncludeShared, DryRun: true,
	})
	if err != nil {
		t.Fatalf("selective dry run: %v", err)
	}
	if dry.Files != 2 || dry.Bytes != int64(len("claude settings")+len("shared skill")) {
		t.Fatalf("selective dry-run totals = %d files, %d bytes", dry.Files, dry.Bytes)
	}
	if got := manifestAgentIDs(dry.Manifest); strings.Join(got, ",") != "claude,shared" {
		t.Fatalf("selective dry-run agents = %v", got)
	}

	result, err := Restore(options)
	if err != nil {
		t.Fatalf("selective restore: %v", err)
	}
	if result.Files != 2 || result.Bytes != int64(len("claude settings")+len("shared skill")) {
		t.Fatalf("selective restore totals = %d files, %d bytes", result.Files, result.Bytes)
	}
	for _, rel := range []string{
		".claude/settings.json",
		".agents/skills/shared/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Errorf("selected file %s was not restored: %v", rel, err)
		}
	}
	codex, err := os.ReadFile(filepath.Join(dest, ".codex/config.toml"))
	if err != nil || string(codex) != "existing codex config" {
		t.Fatalf("unselected file changed: %q, %v", codex, err)
	}

	if _, err := Restore(options); err == nil {
		t.Fatal("selective restore should report conflicts for selected existing files")
	}
	options.Force = true
	if _, err := Restore(options); err != nil {
		t.Fatalf("selective force restore: %v", err)
	}
	codex, err = os.ReadFile(filepath.Join(dest, ".codex/config.toml"))
	if err != nil || string(codex) != "existing codex config" {
		t.Fatalf("force restore changed unselected file: %q, %v", codex, err)
	}
}

func TestRestoreRejectsSelectedAgentMissingFromArchive(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), "claude settings")
	archive := filepath.Join(t.TempDir(), "claude.tar.gz")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, IncludeShared: true, Output: archive,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	dest := t.TempDir()
	_, err := Restore(RestoreOptions{
		Archive: archive, Home: dest, Agents: []agent.Profile{agent.Codex()},
		IncludeShared: true,
	})
	if err == nil || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("restore missing agent error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".claude/settings.json")); !os.IsNotExist(err) {
		t.Fatalf("restore wrote data before rejecting the missing agent: %v", err)
	}
}

func TestProgressCallbackErrorsAbortBackupAndRestore(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{}`)
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	progressErr := errors.New("progress output failed")

	_, err := Create(Options{
		Home:   home,
		Agents: []agent.Profile{agent.Claude()},
		Output: archive,
		Progress: func(int, int) error {
			return progressErr
		},
	})
	if !errors.Is(err, progressErr) {
		t.Fatalf("Create error = %v, want progress error", err)
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed backup left an archive behind: %v", err)
	}

	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
	}); err != nil {
		t.Fatalf("Create archive for restore test: %v", err)
	}
	_, err = Restore(RestoreOptions{
		Archive: archive,
		Home:    t.TempDir(),
		Progress: func(int, int) error {
			return progressErr
		},
	})
	if !errors.Is(err, progressErr) {
		t.Fatalf("Restore error = %v, want progress error", err)
	}
}

func TestCreateKeepsAuthWhenRequested(t *testing.T) {
	home := buildFakeHome(t)
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	res, err := Create(Options{
		Home:        home,
		Agents:      agent.All(),
		IncludeAuth: true,
		Output:      archive,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !res.Manifest.IncludeAuth {
		t.Errorf("manifest should record IncludeAuth")
	}
	_, files := readTar(t, archive)
	if _, ok := files["files/.gemini/oauth_creds.json"]; !ok {
		t.Errorf("oauth creds missing with IncludeAuth")
	}
	if _, ok := files["files/.local/share/opencode/auth.json"]; !ok {
		t.Errorf("opencode auth missing with IncludeAuth")
	}
	if _, ok := files["files/.claude/.credentials.json"]; !ok {
		t.Errorf("claude credentials missing with IncludeAuth")
	}
	if _, ok := files["files/.codex/auth.json"]; !ok {
		t.Errorf("codex auth missing with IncludeAuth")
	}
	if _, ok := files["files/.cursor/auth.json"]; !ok {
		t.Errorf("cursor auth missing with IncludeAuth")
	}
	if _, ok := files["files/.cline/data/secrets.json"]; !ok {
		t.Errorf("cline secrets missing with IncludeAuth")
	}
	if len(res.Warnings) == 0 {
		// The outside-home symlink should at least have been reported.
		t.Log("no warnings (unexpected but harmless)")
	}
}

func TestEncryptedBackupRestoresWithPassphrase(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"theme":"dark"}`)
	recipient, err := age.NewScryptRecipient("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	recipient.SetWorkFactor(10)
	identity, err := age.NewScryptIdentity("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.tar.gz.age")
	created, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
		Recipients: []age.Recipient{recipient},
	})
	if err != nil {
		t.Fatalf("Create encrypted backup: %v", err)
	}
	if !created.Manifest.Encrypted {
		t.Fatal("encrypted flag is missing from the manifest")
	}
	encrypted, err := IsEncrypted(archive)
	if err != nil || !encrypted {
		t.Fatalf("IsEncrypted() = %v, %v", encrypted, err)
	}
	dest := t.TempDir()
	result, err := Restore(RestoreOptions{Archive: archive, Home: dest, Identities: []age.Identity{identity}})
	if err != nil {
		t.Fatalf("Restore encrypted backup: %v", err)
	}
	if !result.Manifest.Encrypted {
		t.Fatal("restored manifest does not identify encryption")
	}
	verified, err := Verify(archive, []age.Identity{identity})
	if err != nil || verified.Files != 1 {
		t.Fatalf("Verify encrypted backup = %+v, %v", verified, err)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != `{"theme":"dark"}` {
		t.Fatalf("restored file = %q, %v", got, err)
	}

	wrongIdentity, err := age.NewScryptIdentity("incorrect passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(RestoreOptions{Archive: archive, Home: t.TempDir(), Identities: []age.Identity{wrongIdentity}}); err == nil {
		t.Fatal("wrong passphrase must not decrypt the backup")
	}
}

func TestEncryptedBackupSupportsAgeRecipientKey(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"demo"}`)
	identity, err := age.GenerateX25519Identity() //nolint:staticcheck // Exercise backward compatibility with legacy recipients.
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.age")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
		Recipients: []age.Recipient{identity.Recipient()},
	}); err != nil {
		t.Fatalf("Create recipient-encrypted backup: %v", err)
	}
	dest := t.TempDir()
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Identities: []age.Identity{identity}}); err != nil {
		t.Fatalf("Restore with age identity: %v", err)
	}
}

func TestEncryptedBackupSupportsPostQuantumAgeRecipientKey(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"demo"}`)
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.age")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
		Recipients: []age.Recipient{identity.Recipient()},
	}); err != nil {
		t.Fatalf("Create recipient-encrypted backup: %v", err)
	}
	dest := t.TempDir()
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Identities: []age.Identity{identity}}); err != nil {
		t.Fatalf("Restore with age identity: %v", err)
	}
}

func TestVerifyDetectsCorruptArchivesAndManifestMismatches(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	content := `{"model":"sonnet"}`
	goodSum := sha256.Sum256([]byte(content))
	goodHash := hex.EncodeToString(goodSum[:])
	validManifest := Manifest{
		Format: Format,
		Files:  1,
		Bytes:  int64(len(content)),
		Hashes: []FileHash{{Path: ".claude/settings.json", SHA256: goodHash}},
	}

	t.Run("tampered file", func(t *testing.T) {
		archive := filepath.Join(t.TempDir(), "tampered.tar.gz")
		makeArchiveWithManifest(t, archive, validManifest, map[string]string{
			"files/.claude/settings.json": `{"model":"evil"}`,
		})
		_, err := Verify(archive, nil)
		if err == nil || !strings.Contains(err.Error(), ".claude/settings.json") || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("Verify tampered archive error = %v", err)
		}
		if _, err := Restore(RestoreOptions{Archive: archive, Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("Restore tampered archive error = %v", err)
		}
	})

	t.Run("missing hash", func(t *testing.T) {
		archive := filepath.Join(t.TempDir(), "missing-hash.tar.gz")
		manifest := validManifest
		manifest.Hashes = nil
		makeArchiveWithManifest(t, archive, manifest, map[string]string{
			"files/.claude/settings.json": content,
		})
		_, err := Verify(archive, nil)
		if err == nil || !strings.Contains(err.Error(), "missing a hash") {
			t.Fatalf("Verify missing-hash archive error = %v", err)
		}
	})

	t.Run("manifest totals mismatch", func(t *testing.T) {
		archive := filepath.Join(t.TempDir(), "totals.tar.gz")
		manifest := validManifest
		manifest.Files = 2
		makeArchiveWithManifest(t, archive, manifest, map[string]string{
			"files/.claude/settings.json": content,
		})
		_, err := Verify(archive, nil)
		if err == nil || !strings.Contains(err.Error(), "manifest records 2 files") {
			t.Fatalf("Verify totals mismatch error = %v", err)
		}
	})

	t.Run("truncated archive", func(t *testing.T) {
		home := t.TempDir()
		writeFile(t, filepath.Join(home, ".claude/settings.json"), content)
		archive := filepath.Join(t.TempDir(), "truncated.tar.gz")
		if _, err := Create(Options{Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		data, err := os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(archive, data[:len(data)/2], 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = Verify(archive, nil)
		if err == nil || !strings.Contains(err.Error(), "corrupt") {
			t.Fatalf("Verify truncated archive error = %v", err)
		}
	})
}

func TestVerifyAcceptsV1Archive(t *testing.T) {
	archive := filepath.Join("testdata", "mestrion-backup-v1-v0.6.1.tar.gz")
	res, err := Verify(archive, nil)
	if err != nil {
		t.Fatalf("Verify legacy archive: %v", err)
	}
	if res.Manifest.Format != FormatV1 || res.Files != 2 || res.Bytes != res.Manifest.Bytes {
		t.Fatalf("unexpected legacy verify result: %+v", res)
	}
}

func TestCreateRefusesOverwrite(t *testing.T) {
	home := buildFakeHome(t)
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	writeFile(t, archive, "existing")
	if _, err := Create(Options{Home: home, Agents: agent.All(), Output: archive}); err == nil {
		t.Fatalf("Create should refuse to overwrite")
	}
	if _, err := Create(Options{Home: home, Agents: agent.All(), Output: archive, Force: true}); err != nil {
		t.Fatalf("Create with Force: %v", err)
	}
}

func makeArchive(t *testing.T, path, format string, entries map[string]string) {
	t.Helper()
	manifest := Manifest{Format: format}
	if format == Format {
		names := make([]string, 0, len(entries))
		for name := range entries {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			content := entries[name]
			rel := strings.TrimSuffix(strings.TrimPrefix(name, payloadPrefix), "/")
			sum := sha256.Sum256([]byte(content))
			manifest.Hashes = append(manifest.Hashes, FileHash{Path: rel, SHA256: hex.EncodeToString(sum[:])})
			manifest.Files++
			manifest.Bytes += int64(len(content))
		}
	}
	makeArchiveWithManifest(t, path, manifest, entries)
}

func makeArchiveWithManifest(t *testing.T, path string, manifest Manifest, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close archive: %v", err)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	b, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(b); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		content := entries[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func makeSymlinkArchive(t *testing.T, archive string, entries []struct {
	name    string
	typ     byte
	link    string
	content string
}) {
	t.Helper()
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close archive: %v", err)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	manifest, err := json.Marshal(Manifest{Format: Format})
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o600, Size: int64(len(manifest)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(manifest); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0o700,
			Typeflag: entry.typ,
			Linkname: entry.link,
			Size:     int64(len(entry.content)),
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRejectsTraversal(t *testing.T) {
	for _, name := range []string{
		"files/../escape.txt",
		"files/.copilot/../../escape.txt",
		"files//etc/passwd",
		"other/escape.txt",
	} {
		archive := filepath.Join(t.TempDir(), "evil.tar.gz")
		makeArchive(t, archive, Format, map[string]string{name: "pwned"})
		dest := t.TempDir()
		if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Force: true}); err == nil {
			t.Errorf("entry %q should be rejected", name)
		}
	}
}

func TestRestoreRejectsSymlinkChainEscape(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "symlink-chain.tar.gz")
	makeSymlinkArchive(t, archive, []struct {
		name    string
		typ     byte
		link    string
		content string
	}{
		{name: "files/dir", typ: tar.TypeDir},
		{name: "files/escape", typ: tar.TypeSymlink, link: "dir/sub/.."},
		{name: "files/dir/sub", typ: tar.TypeSymlink, link: ".."},
	})

	if _, err := Restore(RestoreOptions{Archive: archive, Home: home, Force: true}); err == nil {
		t.Fatal("expected symlink chain escape to be rejected")
	}
	if _, err := os.Lstat(filepath.Join(home, "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsafe symlink remains: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "dir", "sub")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsafe symlink chain member remains: %v", err)
	}
}

func TestRestoreRefusesSymlinkCreationThroughArchiveLink(t *testing.T) {
	home := t.TempDir()
	archive := filepath.Join(t.TempDir(), "symlink-parent.tar.gz")
	makeSymlinkArchive(t, archive, []struct {
		name    string
		typ     byte
		link    string
		content string
	}{
		{name: "files/target", typ: tar.TypeDir},
		{name: "files/redirect", typ: tar.TypeSymlink, link: "target"},
		{name: "files/redirect/payload", typ: tar.TypeSymlink, link: "safe"},
	})

	if _, err := Restore(RestoreOptions{Archive: archive, Home: home, Force: true}); err == nil {
		t.Fatal("restore should reject symlink creation through an archive symlink")
	}
	if _, err := os.Lstat(filepath.Join(home, "target", "payload")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore created a symlink through an archive symlink parent: %v", err)
	}
}

func TestRestoreRejectsSymlinkTargetThroughExistingLink(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, "redirect")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "symlink-target.tar.gz")
	makeSymlinkArchive(t, archive, []struct {
		name    string
		typ     byte
		link    string
		content string
	}{
		{name: "files/escape", typ: tar.TypeSymlink, link: "redirect"},
	})

	if _, err := Restore(RestoreOptions{Archive: archive, Home: home, Force: true}); err == nil {
		t.Fatal("restore should reject a symlink target that resolves through an outside link")
	}
	if _, err := os.Lstat(filepath.Join(home, "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore created a symlink through an existing outside link: %v", err)
	}
}

func TestCleanArchiveNameRejectsNUL(t *testing.T) {
	if _, err := cleanArchiveName("files/a\x00b"); err == nil {
		t.Fatal("expected NUL path to be rejected")
	}
}

func TestCleanArchiveNameRejectsPlatformSpecificPaths(t *testing.T) {
	for _, name := range []string{"files/..\\outside", "files/C:/outside"} {
		t.Run(name, func(t *testing.T) {
			if _, err := cleanArchiveName(name); err == nil {
				t.Fatalf("expected platform-specific path %q to be rejected", name)
			}
		})
	}
}

func TestRestoreRejectsSymlinkEscape(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "link.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	fileClosed := false
	defer func() {
		if !fileClosed {
			if err := f.Close(); err != nil {
				t.Errorf("close archive: %v", err)
			}
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	b, err := json.Marshal(Manifest{Format: Format})
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(b); err != nil {
		t.Fatal(err)
	}
	for _, link := range []struct {
		name string
		path string
	}{
		{name: "files/.copilot/evil", path: "../../outside"},
		{name: "files/.copilot/evil2", path: "/etc/passwd"},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: link.name, Typeflag: tar.TypeSymlink, Linkname: link.path}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	fileClosed = true
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(RestoreOptions{Archive: archive, Home: t.TempDir()}); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
}

func TestRestoreRefusesPreexistingSymlinkParent(t *testing.T) {
	outside := t.TempDir()
	marker := filepath.Join(outside, "marker")
	writeFile(t, marker, "unchanged")
	home := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, ".copilot")); err != nil {
		t.Skipf("symlink creation is unavailable on this platform: %v", err)
	}
	archive := filepath.Join(t.TempDir(), "symlink-parent.tar.gz")
	makeArchive(t, archive, Format, map[string]string{
		"files/.copilot/config.json": `{"unexpected":true}`,
	})
	if _, err := Restore(RestoreOptions{Archive: archive, Home: home, Force: true}); err == nil {
		t.Fatal("restore through a pre-existing symlink parent should fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("restore wrote outside the selected home, stat error: %v", err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "unchanged" {
		t.Fatalf("outside marker changed: %q, %v", got, err)
	}
}

func TestRestoreRejectsWrongFormat(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "bad.tar.gz")
	makeArchive(t, archive, "other/v9", nil)
	if _, err := Restore(RestoreOptions{Archive: archive, Home: t.TempDir()}); err == nil {
		t.Fatalf("expected format error")
	}
}

func TestInspectListsManifestAndContentsWithoutExtracting(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "inspect.tar.gz")
	sum := sha256.Sum256([]byte("model"))
	manifest := Manifest{
		Format: Format, IncludeAuth: true,
		Agents: []AgentSummary{{ID: "codex", Files: 1, Bytes: 5}},
		Files:  1, Bytes: 5,
		Hashes: []FileHash{{Path: ".codex/config.toml", SHA256: hex.EncodeToString(sum[:])}},
	}
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "files/.codex/config.toml", Mode: 0o600, Size: 5, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("model")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	gotManifest, entries, err := Inspect(archive)
	if err != nil {
		t.Fatal(err)
	}
	if gotManifest.Format != Format || !gotManifest.IncludeAuth || len(gotManifest.Agents) != 1 {
		t.Fatalf("unexpected manifest: %+v", gotManifest)
	}
	if len(entries) != 1 || entries[0].Path != ".codex/config.toml" || entries[0].Type != "file" || entries[0].Size != 5 {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestRestoreCompatibilityWithV061Archive(t *testing.T) {
	archive := filepath.Join("testdata", "mestrion-backup-v1-v0.6.1.tar.gz")
	manifest, entries, err := Inspect(archive)
	if err != nil {
		t.Fatalf("Inspect legacy archive: %v", err)
	}
	if manifest.Format != FormatV1 || !strings.HasPrefix(manifest.Version, "v0.6.1") {
		t.Fatalf("unexpected legacy manifest: %+v", manifest)
	}
	if manifest.Files != 2 || len(entries) != 5 {
		t.Fatalf("legacy manifest entries = %d files, %d paths; want 2 files, 5 paths", manifest.Files, len(entries))
	}

	dest := t.TempDir()
	result, err := Restore(RestoreOptions{Archive: archive, Home: dest})
	if err != nil {
		t.Fatalf("Restore legacy archive: %v", err)
	}
	if result.Files != 2 || result.Bytes != manifest.Bytes {
		t.Fatalf("restore result = %d files, %d bytes; want 2 files, %d bytes", result.Files, result.Bytes, manifest.Bytes)
	}
	for path, want := range map[string]string{
		".claude/settings.json":          "{\"model\":\"sonnet\",\"theme\":\"legacy-test\"}\n",
		".claude/skills/review/SKILL.md": "# Legacy fixture skill\n\nRestored from Mestrion v0.6.1.\n",
	} {
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(path)))
		if err != nil || string(got) != want {
			t.Errorf("restored %s = %q, %v; want %q", path, got, err, want)
		}
	}

	conflictResult, err := Restore(RestoreOptions{Archive: archive, Home: dest})
	if err == nil || len(conflictResult.Conflicts) != 2 {
		t.Fatalf("restore over existing files = conflicts %v, error %v; want 2 conflicts", conflictResult.Conflicts, err)
	}
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "modified")
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Force: true}); err != nil {
		t.Fatalf("force restore legacy archive: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != "{\"model\":\"sonnet\",\"theme\":\"legacy-test\"}\n" {
		t.Fatalf("force restore settings = %q, %v", got, err)
	}
}

func TestCreateExcludesSkippedPathsAndKeepsStateCounts(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".copilot/config.json"), `{"theme":"dark"}`)
	writeFile(t, filepath.Join(home, ".copilot/session-state/cb0ee2f6/events.jsonl"), `{"type":"user"}`+"\n")
	writeFile(t, filepath.Join(home, ".copilot/session-state/.session-operation-locks/cb0ee2f6.lock"), "lock")
	writeFile(t, filepath.Join(home, ".copilot/logs/cli.log"), "noise")
	writeFile(t, filepath.Join(home, ".copilot/logs/nested/debug.log"), "noise")
	profile := agent.Profile{
		ID:   "copilot",
		Name: "Copilot",
		BackupEntries: []agent.BackupEntry{
			{Path: ".copilot", Skip: []string{"logs", "session-state/.session-operation-locks"}},
		},
	}
	archive := filepath.Join(t.TempDir(), "exclusion.tar.gz")
	res, err := Create(Options{
		Home:   home,
		Agents: []agent.Profile{profile},
		Output: archive,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	manifest, files := readTar(t, archive)

	for _, banned := range []string{
		"files/.copilot/logs/cli.log",
		"files/.copilot/logs/nested/debug.log",
		"files/.copilot/session-state/.session-operation-locks/cb0ee2f6.lock",
	} {
		if _, ok := files[banned]; ok {
			t.Errorf("excluded path %s was archived", banned)
		}
	}
	for _, kept := range []string{
		"files/.copilot/config.json",
		"files/.copilot/session-state/cb0ee2f6/events.jsonl",
	} {
		if _, ok := files[kept]; !ok {
			t.Errorf("retained path %s missing from archive", kept)
		}
	}
	if len(files) != 2 {
		t.Errorf("archive holds %d files, want 2: %v", len(files), files)
	}
	if manifest.Files != 2 || res.Manifest.Files != 2 {
		t.Errorf("manifest files = %d (result %d), want 2", manifest.Files, res.Manifest.Files)
	}
	if len(manifest.Agents) != 1 || manifest.Agents[0].ID != "copilot" || manifest.Agents[0].Files != 2 {
		t.Errorf("manifest agents = %+v, want one copilot entry with 2 files", manifest.Agents)
	}
}

func TestRestoreRollsBackNewFilesOnFailure(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"demo"}`)
	writeFile(t, filepath.Join(home, ".claude/projects/demo/session.jsonl"), `{"type":"user"}`+"\n")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	progressErr := errors.New("stop mid restore")
	_, err := Restore(RestoreOptions{
		Archive: archive,
		Home:    dest,
		Progress: func(done, total int) error {
			if done == total {
				return progressErr
			}
			return nil
		},
	})
	if !errors.Is(err, progressErr) {
		t.Fatalf("Restore error = %v, want progress error", err)
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed restore left paths behind: %v", entries)
	}
}

func TestRestoreFailureRestoresOverwrittenFiles(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), "new settings")
	writeFile(t, filepath.Join(home, ".claude/projects/demo/session.jsonl"), "new session")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	existing := filepath.Join(dest, ".claude", "settings.json")
	writeFile(t, existing, "original settings")
	progressErr := errors.New("stop mid restore")
	_, err := Restore(RestoreOptions{
		Archive: archive,
		Home:    dest,
		Force:   true,
		Progress: func(done, total int) error {
			if done == total {
				return progressErr
			}
			return nil
		},
	})
	if !errors.Is(err, progressErr) {
		t.Fatalf("Restore error = %v, want progress error", err)
	}
	got, err := os.ReadFile(existing)
	if err != nil || string(got) != "original settings" {
		t.Fatalf("overwritten file was not restored: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".claude", "projects", "demo", "session.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new file from failed force restore was left behind: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(existing))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".mestrion-restore-") {
			t.Fatalf("rollback left temporary file %q", entry.Name())
		}
	}
}

func TestRestoreForceCleansOverwriteBackups(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/settings.json"), "new")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "old")
	if _, err := Restore(RestoreOptions{Archive: archive, Home: dest, Force: true}); err != nil {
		t.Fatalf("force restore: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dest, ".claude"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".mestrion-restore-") {
			t.Fatalf("successful restore left backup file %q", entry.Name())
		}
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude", "settings.json"))
	if err != nil || string(got) != "new" {
		t.Fatalf("restored file = %q, %v", got, err)
	}
}

func TestRestoreMergeKeepExisting(t *testing.T) {
	source := t.TempDir()
	writeFile(t, filepath.Join(source, ".claude/settings.json"), "archive settings")
	writeFile(t, filepath.Join(source, ".claude/projects/demo/session.jsonl"), "archive session")
	archive := filepath.Join(t.TempDir(), "merge-keep.tar.gz")
	if _, err := Create(Options{Home: source, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "existing settings")
	dry, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergeKeepExisting, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run keep-existing: %v", err)
	}
	if len(dry.Kept) != 1 || dry.Kept[0] != ".claude/settings.json" || len(dry.Replaced) != 0 {
		t.Fatalf("dry-run merge result = kept %v replaced %v", dry.Kept, dry.Replaced)
	}
	if dry.Files != 1 || dry.Bytes != int64(len("archive session")) {
		t.Fatalf("dry-run files/bytes = %d/%d, want missing session only", dry.Files, dry.Bytes)
	}
	if _, err := os.Stat(filepath.Join(dest, ".claude/projects/demo/session.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run wrote missing file: %v", err)
	}

	res, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergeKeepExisting})
	if err != nil {
		t.Fatalf("keep-existing restore: %v", err)
	}
	if len(res.Kept) != 1 || res.Kept[0] != ".claude/settings.json" || len(res.Replaced) != 0 {
		t.Fatalf("merge result = kept %v replaced %v", res.Kept, res.Replaced)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != "existing settings" {
		t.Fatalf("kept settings = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(dest, ".claude/projects/demo/session.jsonl"))
	if err != nil || string(got) != "archive session" {
		t.Fatalf("restored missing session = %q, %v", got, err)
	}
}

func TestRestoreMergeKeepNewer(t *testing.T) {
	source := t.TempDir()
	old := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	now := time.Now().Truncate(time.Second)
	keepSource := filepath.Join(source, ".claude/settings.json")
	replaceSource := filepath.Join(source, ".claude/other.json")
	writeFile(t, keepSource, "archive old")
	writeFile(t, replaceSource, "archive new")
	if err := os.Chtimes(keepSource, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replaceSource, now, now); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "merge-newer.tar.gz")
	if _, err := Create(Options{Home: source, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	keepDest := filepath.Join(dest, ".claude/settings.json")
	replaceDest := filepath.Join(dest, ".claude/other.json")
	writeFile(t, keepDest, "existing newer")
	writeFile(t, replaceDest, "existing older")
	newerThanArchive := time.Now().Truncate(time.Second)
	if err := os.Chtimes(keepDest, newerThanArchive, newerThanArchive); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replaceDest, old, old); err != nil {
		t.Fatal(err)
	}

	dry, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergeKeepNewer, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run keep-newer: %v", err)
	}
	if len(dry.Kept) != 1 || dry.Kept[0] != ".claude/settings.json" ||
		len(dry.Replaced) != 1 || dry.Replaced[0] != ".claude/other.json" {
		t.Fatalf("dry-run keep-newer = kept %v replaced %v", dry.Kept, dry.Replaced)
	}
	if dry.Files != 1 || dry.Bytes != int64(len("archive new")) {
		t.Fatalf("dry-run counts = %d files, %d bytes", dry.Files, dry.Bytes)
	}

	res, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergeKeepNewer})
	if err != nil {
		t.Fatalf("keep-newer restore: %v", err)
	}
	if len(res.Kept) != 1 || res.Kept[0] != ".claude/settings.json" ||
		len(res.Replaced) != 1 || res.Replaced[0] != ".claude/other.json" {
		t.Fatalf("keep-newer result = kept %v replaced %v", res.Kept, res.Replaced)
	}
	got, err := os.ReadFile(keepDest)
	if err != nil || string(got) != "existing newer" {
		t.Fatalf("newer existing file = %q, %v", got, err)
	}
	got, err = os.ReadFile(replaceDest)
	if err != nil || string(got) != "archive new" {
		t.Fatalf("replaced older file = %q, %v", got, err)
	}
}

func TestRestoreBackupExistingPreservesFilesAndSymlinks(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	source := t.TempDir()
	writeFile(t, filepath.Join(source, ".claude/settings.json"), "archive settings")
	if err := os.Symlink("settings.json", filepath.Join(source, ".claude/link")); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	archive := filepath.Join(t.TempDir(), "merge-backup.tar.gz")
	if _, err := Create(Options{Home: source, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "original settings")
	if err := os.Symlink("old-target", filepath.Join(dest, ".claude/link")); err != nil {
		t.Fatal(err)
	}
	dry, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergePreferArchive, BackupExisting: true, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run prefer-archive: %v", err)
	}
	if len(dry.Replaced) != 2 || len(dry.BackedUp) != 2 || dry.BackupDir != "" {
		t.Fatalf("dry-run backup result = replaced %v backed up %v dir %q", dry.Replaced, dry.BackedUp, dry.BackupDir)
	}

	res, err := Restore(RestoreOptions{Archive: archive, Home: dest, Merge: MergePreferArchive, BackupExisting: true})
	if err != nil {
		t.Fatalf("prefer-archive with backup: %v", err)
	}
	if len(res.Replaced) != 2 || len(res.BackedUp) != 2 || res.BackupDir == "" {
		t.Fatalf("backup result = replaced %v backed up %v dir %q", res.Replaced, res.BackedUp, res.BackupDir)
	}
	if !strings.HasPrefix(res.BackupDir, dest+string(os.PathSeparator)) {
		t.Fatalf("backup dir %q is not inside destination %q", res.BackupDir, dest)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != "archive settings" {
		t.Fatalf("restored settings = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(res.BackupDir, ".claude/settings.json"))
	if err != nil || string(got) != "original settings" {
		t.Fatalf("backed up settings = %q, %v", got, err)
	}
	link, err := os.Readlink(filepath.Join(dest, ".claude/link"))
	if err != nil || link != "settings.json" {
		t.Fatalf("restored symlink = %q, %v", link, err)
	}
	backupLink, err := os.Readlink(filepath.Join(res.BackupDir, ".claude/link"))
	if err != nil || backupLink != "old-target" {
		t.Fatalf("backed up symlink = %q, %v", backupLink, err)
	}
	entries, err := os.ReadDir(filepath.Join(dest, ".claude"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".mestrion-restore-") {
			t.Fatalf("restore left temporary backup %q", entry.Name())
		}
	}
}

func TestRestoreBackupExistingRollsBackOnFailure(t *testing.T) {
	source := t.TempDir()
	writeFile(t, filepath.Join(source, ".claude/settings.json"), "archive settings")
	writeFile(t, filepath.Join(source, ".claude/projects/demo/session.jsonl"), "archive session")
	archive := filepath.Join(t.TempDir(), "merge-rollback.tar.gz")
	if _, err := Create(Options{Home: source, Agents: []agent.Profile{agent.Claude()}, Output: archive}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "original settings")
	writeFile(t, filepath.Join(dest, ".claude/projects/demo/session.jsonl"), "original session")
	progressErr := errors.New("stop mid restore")
	_, err := Restore(RestoreOptions{
		Archive: archive, Home: dest, Merge: MergePreferArchive, BackupExisting: true,
		Progress: func(done, total int) error {
			if done == total {
				return progressErr
			}
			return nil
		},
	})
	if !errors.Is(err, progressErr) {
		t.Fatalf("restore error = %v, want progress error", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != "original settings" {
		t.Fatalf("settings after rollback = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(dest, ".claude/projects/demo/session.jsonl"))
	if err != nil || string(got) != "original session" {
		t.Fatalf("session after rollback = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".mestrion")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback left backup directory: %v", err)
	}
}

func TestRestoreMergeEncryptedArchive(t *testing.T) {
	source := t.TempDir()
	writeFile(t, filepath.Join(source, ".claude/settings.json"), "encrypted archive")
	recipient, err := age.NewScryptRecipient("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	recipient.SetWorkFactor(10)
	identity, err := age.NewScryptIdentity("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "merge.tar.gz.age")
	if _, err := Create(Options{
		Home: source, Agents: []agent.Profile{agent.Claude()}, Output: archive,
		Recipients: []age.Recipient{recipient},
	}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	writeFile(t, filepath.Join(dest, ".claude/settings.json"), "existing")
	res, err := Restore(RestoreOptions{
		Archive: archive, Home: dest, Merge: MergePreferArchive,
		BackupExisting: true, Identities: []age.Identity{identity},
	})
	if err != nil {
		t.Fatalf("encrypted merge restore: %v", err)
	}
	if len(res.Replaced) != 1 || len(res.BackedUp) != 1 || res.BackupDir == "" {
		t.Fatalf("encrypted merge result = %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(dest, ".claude/settings.json"))
	if err != nil || string(got) != "encrypted archive" {
		t.Fatalf("restored encrypted settings = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(res.BackupDir, ".claude/settings.json"))
	if err != nil || string(got) != "existing" {
		t.Fatalf("backed up encrypted settings = %q, %v", got, err)
	}
}

// #115: a source changed after planning (simulated via the progress callback,
// which runs while the archive is being written) must not produce an archive
// whose manifest hashes disagree with the archived bytes.
func TestCreateHashesMatchArchivedBytesWhenSourceChanges(t *testing.T) {
	home := t.TempDir()
	settingsPath := filepath.Join(home, ".claude/settings.json")
	original := `{"model":"sonnet"}`
	writeFile(t, settingsPath, original)
	writeFile(t, filepath.Join(home, ".claude/projects/demo/session.jsonl"), "{}\n")

	archive := filepath.Join(t.TempDir(), "mutating.tar.gz")
	mutated := false
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
		Progress: func(done, total int) error {
			if !mutated {
				mutated = true
				// Same length, different bytes: only a hash/payload mismatch
				// (not a size error) can betray staging regressions.
				return os.WriteFile(settingsPath, []byte(`{"model":"opus"  }`), 0o600)
			}
			return nil
		},
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !mutated {
		t.Fatal("progress callback never ran; mutation not exercised")
	}
	if _, err := Verify(archive, nil); err != nil {
		t.Fatalf("Verify rejected archive created while source changed: %v", err)
	}
	_, files := readTar(t, archive)
	if got := files["files/.claude/settings.json"]; got != original {
		t.Errorf("archived settings = %q, want staged original %q", got, original)
	}
}
