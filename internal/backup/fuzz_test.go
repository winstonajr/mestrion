package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
)

type fuzzTarEntry struct {
	name    string
	typ     byte
	link    string
	content []byte
}

func fuzzArchiveBytes(format string, entries ...fuzzTarEntry) []byte {
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	manifest, _ := json.Marshal(Manifest{Format: format})
	_ = tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o600, Size: int64(len(manifest)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(manifest)
	for _, entry := range entries {
		typ := entry.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0o600,
			Typeflag: typ,
			Linkname: entry.link,
			Size:     int64(len(entry.content)),
		}
		if typ == tar.TypeSymlink || typ == tar.TypeDir {
			header.Size = 0
		}
		_ = tw.WriteHeader(header)
		if header.Size > 0 {
			_, _ = tw.Write(entry.content)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return out.Bytes()
}

func FuzzScanArchive(f *testing.F) {
	f.Add(fuzzArchiveBytes(Format,
		fuzzTarEntry{name: payloadPrefix + ".claude/settings.json", content: []byte(`{"model":"sonnet"}`)},
		fuzzTarEntry{name: payloadPrefix + ".copilot/skills/link", typ: tar.TypeSymlink, link: "../../.agents/skills/shared"},
	))
	f.Add(fuzzArchiveBytes(Format, fuzzTarEntry{name: "files/../escape.txt", content: []byte("escape")}))
	f.Add(fuzzArchiveBytes(Format, fuzzTarEntry{name: "files/duplicate", content: []byte("one")}, fuzzTarEntry{name: "files/duplicate", content: []byte("two")}))
	f.Add(fuzzArchiveBytes("other/v9"))
	f.Add([]byte("not a gzip archive"))
	f.Add([]byte{0x1f, 0x8b, 0x08, 0x00})
	f.Add([]byte(ageHeader + "\n"))

	dir := f.TempDir()
	archivePath := filepath.Join(dir, "archive")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(archivePath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, _ = scanArchive(archivePath, nil)
		_, _, _ = Inspect(archivePath)
	})
}

func FuzzScanEncryptedArchive(f *testing.F) {
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		f.Fatal(err)
	}
	var encrypted bytes.Buffer
	writer, err := age.Encrypt(&encrypted, identity.Recipient())
	if err != nil {
		f.Fatal(err)
	}
	if _, err := writer.Write(fuzzArchiveBytes(Format, fuzzTarEntry{name: payloadPrefix + ".codex/config.toml", content: []byte("model = \"gpt-6-luna\"\n")})); err != nil {
		f.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		f.Fatal(err)
	}
	f.Add(encrypted.Bytes())
	f.Add([]byte(ageHeader + "\nnot a valid header"))
	f.Add([]byte(ageHeader + "\n-> X25519 invalid\n"))

	identities := []age.Identity{identity}
	dir := f.TempDir()
	archivePath := filepath.Join(dir, "archive.age")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(archivePath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, _ = scanArchive(archivePath, identities)
		_, _, _ = Inspect(archivePath)
	})
}

func FuzzCleanArchiveName(f *testing.F) {
	for _, seed := range []string{
		"files/.claude/settings.json",
		"files/.codex/sessions/2026/rollout.jsonl",
		"files/../escape",
		"files/C:/outside",
		`files/a\b`,
		"files/\x00",
		"files/./a//b",
		"other/file",
		"files",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		rel, err := cleanArchiveName(name)
		if err != nil {
			return
		}
		if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") ||
			strings.ContainsRune(rel, 0) || strings.Contains(rel, `\`) || hasWindowsVolumePrefix(rel) ||
			!filepath.IsLocal(filepath.FromSlash(rel)) {
			t.Fatalf("cleanArchiveName(%q) returned unsafe path %q", name, rel)
		}
	})
}

func FuzzValidateRestoreParents(f *testing.F) {
	home, root := setupFuzzHome(f)
	linkCreated := os.Symlink("nested", filepath.Join(home, "files", "link")) == nil
	for _, seed := range []string{
		"files/plain/file.txt",
		"files/nested/file.txt",
		"files/link/file.txt",
		"files/link",
		"file.txt",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, rel string) {
		err := validateRestoreParents(root, rel)
		if linkCreated && strings.HasPrefix(filepath.ToSlash(rel), "files/link/") && err == nil {
			t.Fatalf("validateRestoreParents(%q) accepted a symlink parent", rel)
		}
	})
}

func FuzzValidateSymlinkTarget(f *testing.F) {
	home, root := setupFuzzHome(f)
	goodCreated := os.Symlink("nested", filepath.Join(home, "files", "good-link")) == nil
	loopCreated := os.Symlink("loop", filepath.Join(home, "files", "loop")) == nil
	outsideCreated := os.Symlink("../../outside", filepath.Join(home, "files", "outside-link")) == nil

	for _, seed := range []string{
		"nested/file.txt",
		"../outside",
		"../../outside",
		"/etc/passwd",
		"good-link",
		"loop",
		"outside-link",
		`..\outside`,
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, link string) {
		const rel = "files/link"
		if err := validateLink(rel, link); err != nil {
			return
		}
		err := validateSymlinkTarget(root, rel, link)
		if goodCreated && link == "good-link" && err != nil {
			t.Fatalf("validateSymlinkTarget(%q) = %v, want valid in-home target", link, err)
		}
		if loopCreated && link == "loop" && err == nil {
			t.Fatalf("validateSymlinkTarget(%q) accepted a symlink loop", link)
		}
		if outsideCreated && link == "outside-link" && err == nil {
			t.Fatalf("validateSymlinkTarget(%q) accepted an escaping symlink target", link)
		}
		if err != nil {
			return
		}
		resolved := path.Clean(path.Join(path.Dir(rel), filepath.ToSlash(link)))
		if resolved == ".." || strings.HasPrefix(resolved, "../") || strings.HasPrefix(resolved, "/") {
			t.Fatalf("validateSymlinkTarget(%q) accepted lexical escape %q", link, resolved)
		}
	})
}

func setupFuzzHome(f *testing.F) (string, *os.Root) {
	home := filepath.Join(f.TempDir(), "home")
	for _, dir := range []string{"files/nested", "files/plain"} {
		if err := os.MkdirAll(filepath.Join(home, filepath.FromSlash(dir)), 0o700); err != nil {
			f.Fatal(err)
		}
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() {
		if err := root.Close(); err != nil {
			f.Errorf("close fuzz home: %v", err)
		}
	})
	return home, root
}
