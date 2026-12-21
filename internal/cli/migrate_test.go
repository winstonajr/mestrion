package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/backup"
)

func TestBackupAndRestoreStreamThroughStdoutStdin(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var archive, backupStatus bytes.Buffer
	if err := runBackup([]string{"--agents", "claude", "-o", "-"}, &archive, &backupStatus); err != nil {
		t.Fatalf("streaming backup: %v", err)
	}
	if !bytes.HasPrefix(archive.Bytes(), []byte{0x1f, 0x8b}) {
		t.Fatalf("stdout does not contain a gzip archive: % x", archive.Bytes()[:min(8, archive.Len())])
	}
	if !strings.Contains(backupStatus.String(), "Backup created: -") || !strings.Contains(backupStatus.String(), "streamed to stdout") {
		t.Fatalf("backup status = %q, want streaming summary on stderr", backupStatus.String())
	}

	dest := t.TempDir()
	var out, restoreStatus bytes.Buffer
	if err := runRestoreWithInput([]string{"--agents", "claude", "--dest", dest, "-"}, bytes.NewReader(archive.Bytes()), &out, &restoreStatus); err != nil {
		t.Fatalf("streaming restore: %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(dest, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"demo"}` {
		t.Fatalf("restored settings = %q, %v", restored, err)
	}
	if !strings.Contains(out.String(), "Backup restored") {
		t.Fatalf("restore output = %q", out.String())
	}
}

func TestEncryptedBackupAndRestoreStreamThroughStdoutStdin(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"encrypted"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	identity, err := age.GenerateX25519Identity() //nolint:staticcheck // Exercise legacy recipient compatibility.
	if err != nil {
		t.Fatal(err)
	}
	identityFile := filepath.Join(t.TempDir(), "identity.txt")
	if err := os.WriteFile(identityFile, []byte(identity.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var archive, backupStatus bytes.Buffer
	if err := runBackup([]string{"--agents", "claude", "--recipient", identity.Recipient().String(), "-o", "-"}, &archive, &backupStatus); err != nil {
		t.Fatalf("encrypted streaming backup: %v", err)
	}
	if bytes.HasPrefix(archive.Bytes(), []byte{0x1f, 0x8b}) {
		t.Fatal("encrypted stream starts with gzip magic")
	}

	dest := t.TempDir()
	var out, restoreStatus bytes.Buffer
	if err := runRestoreWithInput([]string{"--identity", identityFile, "--dest", dest, "-"}, bytes.NewReader(archive.Bytes()), &out, &restoreStatus); err != nil {
		t.Fatalf("encrypted streaming restore: %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(dest, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"encrypted"}` {
		t.Fatalf("restored settings = %q, %v", restored, err)
	}
}

func TestQuoteRemoteCommand(t *testing.T) {
	got := quoteRemoteCommand([]string{"mestrion", "restore", "--dest", "/tmp/a b", "it's", "-"})
	want := `'mestrion' 'restore' '--dest' '/tmp/a b' 'it'"'"'s' '-'`
	if got != want {
		t.Fatalf("quoteRemoteCommand() = %q, want %q", got, want)
	}
}

func TestValidateSSHHost(t *testing.T) {
	for _, host := range []string{"", "-oProxyCommand=x", "user@host name", "user@host\nx"} {
		if err := validateSSHHost(host); err == nil {
			t.Errorf("validateSSHHost(%q) accepted invalid host", host)
		}
	}
	for _, host := range []string{"host", "user@host", "user@192.0.2.1", "user@host:22"} {
		if err := validateSSHHost(host); err != nil {
			t.Errorf("validateSSHHost(%q) = %v", host, err)
		}
	}
}

func prepareMigrateHome(t *testing.T) string {
	t.Helper()
	t.Setenv("MESTRION_LANG", "en")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"migrated"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(home, ".claude", ".credentials.json")
	if err := os.WriteFile(credentials, []byte(`{"token":"must-not-travel"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

type migrateCall struct {
	host    string
	command string
}

func stubMigrateSSH(t *testing.T, fn func(context.Context, string, string, string, io.Writer, io.Writer) error) {
	t.Helper()
	old := runMigrateSSH
	runMigrateSSH = fn
	t.Cleanup(func() {
		runMigrateSSH = old
	})
}

func TestMigrateSuccessRunsDryRunThenRestoresAfterConfirmation(t *testing.T) {
	prepareMigrateHome(t)
	remote := t.TempDir()
	var calls []migrateCall
	stubMigrateSSH(t, func(_ context.Context, host, command, archivePath string, stdout, _ io.Writer) error {
		calls = append(calls, migrateCall{host: host, command: command})
		manifest, entries, err := backup.Inspect(archivePath)
		if err != nil {
			return err
		}
		if manifest.IncludeAuth {
			return errors.New("credentials were included without --include-auth")
		}
		for _, entry := range entries {
			if strings.Contains(entry.Path, ".credentials.json") {
				return errors.New("credentials were archived without --include-auth")
			}
		}
		if strings.Contains(command, "--dry-run") {
			_, err := backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: remote, DryRun: true})
			if err == nil {
				_, _ = fmt.Fprintln(stdout, "Dry run: 1 file would be restored")
			}
			return err
		}
		_, err = backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: remote})
		return err
	})

	var out, errOut bytes.Buffer
	err := runMigrate(context.Background(), []string{"--agents", "claude", "demo@example.test"}, strings.NewReader("y\n"), &out, &errOut)
	if err != nil {
		t.Fatalf("runMigrate: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("ssh calls = %d, want 2 (dry-run then restore)", len(calls))
	}
	if !strings.Contains(calls[0].command, "'mestrion' 'restore' '--agents' 'claude' '--dry-run' '-'") {
		t.Fatalf("dry-run command = %q", calls[0].command)
	}
	if strings.Contains(calls[1].command, "--dry-run") || !strings.HasSuffix(calls[1].command, "'-'") {
		t.Fatalf("restore command = %q", calls[1].command)
	}
	if calls[0].host != "demo@example.test" || calls[1].host != "demo@example.test" {
		t.Fatalf("ssh hosts = %q, %q", calls[0].host, calls[1].host)
	}
	restored, err := os.ReadFile(filepath.Join(remote, ".claude", "settings.json"))
	if err != nil || string(restored) != `{"model":"migrated"}` {
		t.Fatalf("restored settings = %q, %v", restored, err)
	}
	if _, err := os.Stat(filepath.Join(remote, ".claude", ".credentials.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("credentials were restored by default: %v", err)
	}
	if !strings.Contains(errOut.String(), "[y/N]") {
		t.Fatalf("confirmation prompt missing: %q", errOut.String())
	}
	if !strings.Contains(out.String(), "Dry run: 1 file would be restored") || !strings.Contains(out.String(), "Migration complete") {
		t.Fatalf("migrate output = %q", out.String())
	}
}

func TestMigrateCancellationLeavesRemoteUntouched(t *testing.T) {
	prepareMigrateHome(t)
	remote := t.TempDir()
	calls := 0
	stubMigrateSSH(t, func(_ context.Context, _, command, archivePath string, _, _ io.Writer) error {
		calls++
		if !strings.Contains(command, "--dry-run") {
			t.Fatal("restore ran after cancellation")
		}
		_, err := backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: remote, DryRun: true})
		return err
	})

	var out, errOut bytes.Buffer
	err := runMigrate(context.Background(), []string{"--agents", "claude", "demo@example.test"}, strings.NewReader("n\n"), &out, &errOut)
	if err != nil {
		t.Fatalf("cancelled migrate returned error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("ssh calls = %d, want 1", calls)
	}
	if !strings.Contains(errOut.String(), "Migration cancelled") {
		t.Fatalf("cancellation message missing: %q", errOut.String())
	}
	if _, err := os.Stat(filepath.Join(remote, ".claude")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled migration wrote remote files: %v", err)
	}
}

func TestMigrateDryRunExitsBeforeConfirmation(t *testing.T) {
	prepareMigrateHome(t)
	remote := t.TempDir()
	calls := 0
	stubMigrateSSH(t, func(_ context.Context, _, _, archivePath string, _, _ io.Writer) error {
		calls++
		_, err := backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: remote, DryRun: true})
		return err
	})
	var out, errOut bytes.Buffer
	if err := runMigrate(context.Background(), []string{"--agents", "claude", "--dry-run", "demo@example.test"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("runMigrate --dry-run: %v", err)
	}
	if calls != 1 {
		t.Fatalf("ssh calls = %d, want 1", calls)
	}
	if !strings.Contains(out.String(), "Dry run complete") {
		t.Fatalf("dry-run output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(remote, ".claude")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run wrote remote files: %v", err)
	}
}

func TestMigrateReportsTransferFailure(t *testing.T) {
	prepareMigrateHome(t)
	transferErr := errors.New("ssh: connection refused")
	stubMigrateSSH(t, func(context.Context, string, string, string, io.Writer, io.Writer) error {
		return transferErr
	})
	err := runMigrate(context.Background(), []string{"--agents", "claude", "--yes", "demo@example.test"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, transferErr) || !strings.Contains(err.Error(), "remote dry-run") || !strings.Contains(err.Error(), "demo@example.test") {
		t.Fatalf("transfer failure error = %v", err)
	}
}

func TestMigrateReportsRemoteRestoreConflict(t *testing.T) {
	prepareMigrateHome(t)
	remote := t.TempDir()
	existing := filepath.Join(remote, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(existing), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("keep existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	stubMigrateSSH(t, func(_ context.Context, _, _, archivePath string, _, _ io.Writer) error {
		calls++
		_, err := backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: remote, DryRun: true})
		return err
	})
	err := runMigrate(context.Background(), []string{"--agents", "claude", "--yes", "demo@example.test"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "remote dry-run") || !strings.Contains(err.Error(), "already exist") {
		t.Fatalf("conflict error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("ssh calls = %d, want 1 (restore must not run after conflict)", calls)
	}
	got, err := os.ReadFile(existing)
	if err != nil || string(got) != "keep existing" {
		t.Fatalf("existing file changed = %q, %v", got, err)
	}
}

func TestMigrateRestoreFailureIsReported(t *testing.T) {
	prepareMigrateHome(t)
	restoreErr := errors.New("connection reset by peer")
	calls := 0
	stubMigrateSSH(t, func(_ context.Context, _, command, archivePath string, stdout, _ io.Writer) error {
		calls++
		if strings.Contains(command, "--dry-run") {
			_, err := backup.Restore(backup.RestoreOptions{Archive: archivePath, Home: t.TempDir(), DryRun: true})
			return err
		}
		return restoreErr
	})
	err := runMigrate(context.Background(), []string{"--agents", "claude", "--yes", "demo@example.test"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, restoreErr) || !strings.Contains(err.Error(), "remote restore") {
		t.Fatalf("restore failure error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("ssh calls = %d, want 2", calls)
	}
}

func TestMigrateRequiresHostAndValidOptions(t *testing.T) {
	if err := runMigrate(context.Background(), nil, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("migrate without host should fail")
	}
	if err := runMigrate(context.Background(), []string{"--agents", "unknown", "--yes", "host"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("migrate with unknown agent should fail")
	}
	if err := runMigrate(context.Background(), []string{"-oProxyCommand=id", "host"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("migrate with invalid host should fail")
	}
}
