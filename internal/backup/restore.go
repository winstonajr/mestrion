package backup

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/i18n"
)

// RestoreOptions configures a restore.
type RestoreOptions struct {
	Archive    string
	Home       string
	Force      bool
	DryRun     bool
	Identities []age.Identity
	Progress   func(done, total int) error
}

// RestoreResult reports what a restore did (or would do).
type RestoreResult struct {
	Manifest  Manifest
	Files     int
	Symlinks  int
	Dirs      int
	Bytes     int64
	Conflicts []string
}

type archiveEntry struct {
	rel string
	typ byte
}

// ArchiveEntry describes one payload entry without extracting it.
type ArchiveEntry struct {
	Path       string
	Type       string
	Size       int64
	LinkTarget string
}

// Inspect validates and lists a backup archive without extracting its files.
func Inspect(file string) (Manifest, []ArchiveEntry, error) {
	manifest, _, err := scanArchive(file, nil)
	if err != nil {
		return Manifest{}, nil, err
	}
	_, _, tr, closeFn, err := openTar(file, nil)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer closeFn()

	var entries []ArchiveEntry
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, nil, fmt.Errorf(i18n.T("inspect: read %s: %w", "inspecionar: ler %s: %w"), file, err)
		}
		if hdr.Name == ManifestName {
			continue
		}
		rel, err := cleanArchiveName(hdr.Name)
		if err != nil {
			return Manifest{}, nil, err
		}
		entry := ArchiveEntry{Path: rel, Size: hdr.Size}
		switch hdr.Typeflag {
		case tar.TypeDir:
			entry.Type = "directory"
		case tar.TypeReg:
			entry.Type = "file"
		case tar.TypeSymlink:
			entry.Type = "symlink"
			entry.LinkTarget = hdr.Linkname
		default:
			return Manifest{}, nil, fmt.Errorf(i18n.T("restore: unsupported entry type in %q", "restore: tipo de entrada não suportado em %q"), hdr.Name)
		}
		entries = append(entries, entry)
	}
	return manifest, entries, nil
}

// Restore extracts a backup archive into the destination home.
func Restore(opts RestoreOptions) (RestoreResult, error) {
	if opts.Home == "" {
		return RestoreResult{}, errors.New(i18n.T("restore: destination home not provided", "restore: home de destino não informado"))
	}
	if opts.Archive == "" {
		return RestoreResult{}, errors.New(i18n.T("restore: backup file not provided", "restore: arquivo de backup não informado"))
	}
	home, err := filepath.Abs(opts.Home)
	if err != nil {
		return RestoreResult{}, fmt.Errorf(i18n.T("restore: destination: %w", "restore: destino: %w"), err)
	}

	manifest, entries, err := scanArchive(opts.Archive, opts.Identities)
	if err != nil {
		return RestoreResult{}, err
	}
	res := RestoreResult{Manifest: manifest}

	for _, e := range entries {
		if err := validateRestoreParents(home, e.rel); err != nil {
			return res, err
		}
		dst := filepath.Join(home, filepath.FromSlash(e.rel))
		fi, err := os.Lstat(dst)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, fmt.Errorf(i18n.T("restore: check %s: %w", "restore: verificar %s: %w"), e.rel, err)
		}
		if e.typ == tar.TypeDir {
			if !fi.IsDir() {
				res.Conflicts = append(res.Conflicts, e.rel)
			}
			continue
		}
		res.Conflicts = append(res.Conflicts, e.rel)
	}
	if len(res.Conflicts) > 0 && !opts.Force {
		return res, fmt.Errorf(i18n.T("restore: %d path(s) already exist in %s (use --force to overwrite)", "restore: %d caminho(s) já existem em %s (use --force para sobrescrever)"), len(res.Conflicts), home)
	}

	for _, e := range entries {
		switch e.typ {
		case tar.TypeDir:
			res.Dirs++
		case tar.TypeSymlink:
			res.Symlinks++
		}
	}
	if opts.DryRun {
		for _, e := range entries {
			if e.typ == tar.TypeReg {
				res.Files++
			}
		}
		res.Bytes = manifest.Bytes
		return res, nil
	}

	_, _, tr, closeFn, err := openTar(opts.Archive, opts.Identities)
	if err != nil {
		return res, err
	}
	defer closeFn()

	progressDone := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, fmt.Errorf(i18n.T("restore: read %s: %w", "restore: ler %s: %w"), opts.Archive, err)
		}
		if hdr.Name == ManifestName {
			continue
		}
		rel, err := cleanArchiveName(hdr.Name)
		if err != nil {
			return res, err
		}
		dst := filepath.Join(home, filepath.FromSlash(rel))
		if !withinDir(home, dst) {
			return res, fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), hdr.Name)
		}
		if err := validateRestoreParents(home, rel); err != nil {
			return res, err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := restoreDir(dst, hdr, opts.Force); err != nil {
				return res, fmt.Errorf(i18n.T("restore: directory %s: %w", "restore: diretório %s: %w"), rel, err)
			}
		case tar.TypeSymlink:
			if err := validateLink(rel, hdr.Linkname); err != nil {
				return res, err
			}
			if err := restoreSymlink(dst, hdr.Linkname, opts.Force); err != nil {
				return res, fmt.Errorf(i18n.T("restore: symlink %s: %w", "restore: symlink %s: %w"), rel, err)
			}
		case tar.TypeReg:
			if err := restoreFile(dst, hdr, tr, opts.Force); err != nil {
				return res, fmt.Errorf(i18n.T("restore: file %s: %w", "restore: arquivo %s: %w"), rel, err)
			}
			res.Files++
			res.Bytes += hdr.Size
		default:
			return res, fmt.Errorf(i18n.T("restore: unsupported entry type in %q", "restore: tipo de entrada não suportado em %q"), hdr.Name)
		}
		progressDone++
		if opts.Progress != nil {
			if err := opts.Progress(progressDone, len(entries)); err != nil {
				return res, fmt.Errorf(i18n.T("restore: progress: %w", "restore: progresso: %w"), err)
			}
		}
	}
	return res, nil
}

func validateRestoreParents(home, rel string) error {
	parent := filepath.Dir(filepath.FromSlash(rel))
	if parent == "." {
		return nil
	}
	current := home
	for _, part := range strings.Split(parent, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return fmt.Errorf(i18n.T("restore: inspect destination parent %s: %w", "restore: verificar diretório pai %s: %w"), current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf(i18n.T("restore: refusing to write through unsafe parent %q", "restore: recusando gravar através do diretório pai inseguro %q"), current)
		}
	}
	return nil
}

func scanArchive(file string, identities []age.Identity) (Manifest, []archiveEntry, error) {
	_, _, tr, closeFn, err := openTar(file, identities)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer closeFn()

	var manifest Manifest
	foundManifest := false
	var entries []archiveEntry
	seen := map[string]bool{}

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, nil, fmt.Errorf(i18n.T("restore: read %s: %w", "restore: ler %s: %w"), file, err)
		}
		if hdr.Name == ManifestName {
			if hdr.Typeflag != tar.TypeReg {
				return Manifest{}, nil, errors.New(i18n.T("restore: invalid manifest", "restore: manifesto inválido"))
			}
			if hdr.Size > 1<<20 {
				return Manifest{}, nil, errors.New(i18n.T("restore: manifest too large", "restore: manifesto grande demais"))
			}
			b, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: manifest: %w", "restore: manifesto: %w"), err)
			}
			if err := json.Unmarshal(b, &manifest); err != nil {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: manifest: %w", "restore: manifesto: %w"), err)
			}
			if manifest.Format != Format {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: unsupported format %q (expected %q)", "restore: formato não suportado %q (esperado %q)"), manifest.Format, Format)
			}
			foundManifest = true
			continue
		}
		rel, err := cleanArchiveName(hdr.Name)
		if err != nil {
			return Manifest{}, nil, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg:
		case tar.TypeSymlink:
			if err := validateLink(rel, hdr.Linkname); err != nil {
				return Manifest{}, nil, err
			}
		default:
			return Manifest{}, nil, fmt.Errorf(i18n.T("restore: unsupported entry type in %q", "restore: tipo de entrada não suportado em %q"), hdr.Name)
		}
		if hdr.Typeflag != tar.TypeDir {
			if seen[rel] {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: duplicate entry %q", "restore: entrada duplicada %q"), rel)
			}
			seen[rel] = true
		}
		entries = append(entries, archiveEntry{rel: rel, typ: hdr.Typeflag})
	}
	if !foundManifest {
		return Manifest{}, nil, errors.New(i18n.T("restore: file is not a mestrion backup (missing manifest)", "restore: arquivo não é um backup do mestrion (manifesto ausente)"))
	}
	return manifest, entries, nil
}

func openTar(file string, identities []age.Identity) (*os.File, *gzip.Reader, *tar.Reader, func(), error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("restore: abrir %s: %w", file, err)
	}
	archive, err := archiveReader(f, identities)
	if err != nil {
		f.Close()
		return nil, nil, nil, nil, err
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		f.Close()
		return nil, nil, nil, nil, fmt.Errorf("restore: gzip: %w", err)
	}
	tr := tar.NewReader(gz)
	return f, gz, tr, func() {
		gz.Close()
		f.Close()
	}, nil
}

func cleanArchiveName(name string) (string, error) {
	if !strings.HasPrefix(name, payloadPrefix) {
		return "", fmt.Errorf(i18n.T("restore: unexpected entry %q", "restore: entrada inesperada %q"), name)
	}
	rel := strings.TrimPrefix(name, payloadPrefix)
	rel = strings.TrimSuffix(rel, "/")
	rel = path.Clean(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), name)
	}
	return rel, nil
}

func validateLink(rel, link string) error {
	if link == "" || strings.HasPrefix(link, "/") || strings.ContainsRune(link, 0) {
		return fmt.Errorf(i18n.T("restore: invalid symlink in %q", "restore: symlink inválido em %q"), rel)
	}
	resolved := path.Clean(path.Join(path.Dir(rel), link))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf(i18n.T("restore: symlink %q points outside home", "restore: symlink %q aponta para fora do home"), rel)
	}
	return nil
}

func withinDir(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func restoreDir(dst string, hdr *tar.Header, force bool) error {
	mode := os.FileMode(hdr.Mode).Perm()
	if mode == 0 {
		mode = 0o755
	}
	if fi, err := os.Lstat(dst); err == nil {
		if !fi.IsDir() {
			if !force {
				return errors.New(i18n.T("already exists and is not a directory", "já existe e não é diretório"))
			}
			if err := os.Remove(dst); err != nil {
				return err
			}
		} else {
			return nil
		}
	}
	if err := os.MkdirAll(dst, mode|0o700); err != nil {
		return err
	}
	_ = os.Chmod(dst, mode)
	if !hdr.ModTime.IsZero() {
		_ = os.Chtimes(dst, hdr.ModTime, hdr.ModTime)
	}
	return nil
}

func restoreSymlink(dst, link string, force bool) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if fi, err := os.Lstat(dst); err == nil {
		if !force {
			return errors.New(i18n.T("already exists", "já existe"))
		}
		if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			return errors.New(i18n.T("a directory exists at this path", "existe um diretório nesse caminho"))
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	return os.Symlink(link, dst)
}

func restoreFile(dst string, hdr *tar.Header, r io.Reader, force bool) error {
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(hdr.Mode).Perm()
	if mode == 0 {
		mode = 0o600
	}
	if !force {
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		return writeRestored(f, dst, hdr, r)
	}

	tmp, err := os.CreateTemp(parent, ".mestrion-restore-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := writeRestored(tmp, tmpName, hdr, r); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeRestored(f *os.File, name string, hdr *tar.Header, r io.Reader) error {
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !hdr.ModTime.IsZero() {
		_ = os.Chtimes(name, hdr.ModTime, hdr.ModTime)
	}
	return nil
}
