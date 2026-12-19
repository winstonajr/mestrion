package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallerDoesNotOverwriteExistingShortCommand(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("install.sh integration test targets Linux")
	}
	tmp := t.TempDir()
	fixtures := filepath.Join(tmp, "fixtures")
	if err := os.MkdirAll(fixtures, 0o755); err != nil {
		t.Fatal(err)
	}
	asset := "mestrion_0.1.0_linux_amd64.tar.gz"
	archivePath := filepath.Join(fixtures, asset)
	if err := writeInstallFixture(archivePath); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	checksum := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), asset)
	if err := os.WriteFile(filepath.Join(fixtures, "mestrion_0.1.0_checksums.txt"), []byte(checksum), 0o600); err != nil {
		t.Fatal(err)
	}

	fakePath := filepath.Join(tmp, "path")
	if err := os.MkdirAll(fakePath, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeCommand := filepath.Join(fakePath, "msn")
	if err := os.WriteFile(fakeCommand, []byte("#!/bin/sh\necho unrelated command\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	curl := `#!/bin/sh
out=
src=
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then out="$2"; shift 2; else src="$1"; shift; fi
done
base=${src##*/}
cp "$FIXTURE_DIR/$base" "$out"
`
	if err := os.WriteFile(filepath.Join(fakePath, "curl"), []byte(curl), 0o755); err != nil {
		t.Fatal(err)
	}

	_, currentFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(currentFile), "../.."))
	script := filepath.Join(repoRoot, "install.sh")
	cmd := exec.Command("sh", script)
	cmd.Env = append(os.Environ(),
		"FIXTURE_DIR="+fixtures,
		"MESTRION_VERSION=0.1.0",
		"MESTRION_INSTALL_DIR="+filepath.Join(tmp, "install"),
		"PATH="+fakePath+":"+os.Getenv("PATH"),
		"HOME="+tmp,
	)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, output.String())
	}
	if !strings.Contains(output.String(), "msn já existe") {
		t.Fatalf("installer did not report existing command:\n%s", output.String())
	}
	got, err := os.ReadFile(fakeCommand)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "#!/bin/sh\necho unrelated command\n" {
		t.Fatalf("existing command was modified: %q", got)
	}
	if _, err := os.Stat(filepath.Join(tmp, "install", "mestrion")); err != nil {
		t.Fatalf("mestrion binary was not installed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(tmp, "install", "msn")); !os.IsNotExist(err) {
		t.Fatalf("short alias should have been skipped, Lstat error: %v", err)
	}
}

func writeInstallFixture(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	data := []byte("#!/bin/sh\nexit 0\n")
	if err := tw.WriteHeader(&tar.Header{Name: "mestrion/mestrion", Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(data); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}
