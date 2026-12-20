package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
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

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
)

// RestoreOptions configures a restore.
type RestoreOptions struct {
	Archive       string
	Home          string
	Agents        []agent.Profile
	IncludeShared bool
	Force         bool
	DryRun        bool
	Identities    []age.Identity
	Progress      func(done, total int) error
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
	rel  string
	typ  byte
	size int64
	link string
}

// ArchiveEntry describes one payload entry without extracting it.
type ArchiveEntry struct {
	Path       string
	Type       string
	Size       int64
	LinkTarget string
}

// Inspect validates and lists a backup archive without extracting its files.
func Inspect(file string) (manifest Manifest, entries []ArchiveEntry, retErr error) {
	scannedManifest, _, err := scanArchive(file, nil)
	if err != nil {
		return Manifest{}, nil, err
	}
	manifest = scannedManifest
	_, _, tr, closeFn, err := openTar(file, nil)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer func() {
		if err := closeFn(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("inspect: close archive: %w", "inspecionar: fechar arquivo: %w"), err))
		}
	}()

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
func Restore(opts RestoreOptions) (res RestoreResult, retErr error) {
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
	filtered := opts.Agents != nil || opts.IncludeShared
	selectedEntries := make(map[string]bool)
	if filtered {
		manifest, entries, err = selectRestoreContent(manifest, entries, opts.Agents, opts.IncludeShared)
		if err != nil {
			return RestoreResult{}, err
		}
		for _, entry := range entries {
			selectedEntries[entry.rel] = true
		}
	}
	res = RestoreResult{Manifest: manifest}

	var root *os.Root
	root, err = os.OpenRoot(home)
	if errors.Is(err, fs.ErrNotExist) {
		root = nil
	} else if err != nil {
		return res, fmt.Errorf(i18n.T("restore: open destination: %w", "restore: abrir destino: %w"), err)
	}
	defer func() {
		if root != nil {
			if err := root.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close destination: %w", "restore: fechar destino: %w"), err))
			}
		}
	}()

	for _, e := range entries {
		if err := validateRestoreParents(root, e.rel); err != nil {
			return res, err
		}
		if root == nil {
			continue
		}
		fi, err := root.Lstat(filepath.FromSlash(e.rel))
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
				res.Bytes += e.size
			}
		}
		return res, nil
	}

	if root == nil && len(entries) > 0 {
		if err := os.MkdirAll(home, 0o700); err != nil {
			return res, fmt.Errorf(i18n.T("restore: create destination: %w", "restore: criar destino: %w"), err)
		}
		root, err = os.OpenRoot(home)
		if err != nil {
			return res, fmt.Errorf(i18n.T("restore: open destination: %w", "restore: abrir destino: %w"), err)
		}
	}

	var restoredSymlinks []archiveEntry
	restoreComplete := false
	defer func() {
		if restoreComplete || root == nil {
			return
		}
		for _, symlink := range restoredSymlinks {
			if err := root.Remove(filepath.FromSlash(symlink.rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: remove symlink %s after failure: %w", "restore: remover symlink %s após falha: %w"), symlink.rel, err))
			}
		}
	}()

	_, _, tr, closeFn, err := openTar(opts.Archive, opts.Identities)
	if err != nil {
		return res, err
	}
	defer func() {
		if err := closeFn(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close archive: %w", "restore: fechar arquivo: %w"), err))
		}
	}()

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
		if filtered && !selectedEntries[rel] {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			return res, fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), hdr.Name)
		}
		dst := filepath.Join(home, filepath.FromSlash(rel))
		if !withinDir(home, dst) {
			return res, fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), hdr.Name)
		}
		if err := validateRestoreParents(root, rel); err != nil {
			return res, err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := restoreDir(root, rel, hdr, opts.Force); err != nil {
				return res, fmt.Errorf(i18n.T("restore: directory %s: %w", "restore: diretório %s: %w"), rel, err)
			}
		case tar.TypeSymlink:
			if err := validateLink(rel, hdr.Linkname); err != nil {
				return res, err
			}
			if err := validateSymlinkTarget(root, rel, hdr.Linkname); err != nil {
				return res, err
			}
			if err := restoreSymlink(root, rel, hdr.Linkname, opts.Force); err != nil {
				return res, fmt.Errorf(i18n.T("restore: symlink %s: %w", "restore: symlink %s: %w"), rel, err)
			}
			restoredSymlinks = append(restoredSymlinks, archiveEntry{rel: rel, typ: hdr.Typeflag, link: hdr.Linkname})
		case tar.TypeReg:
			if err := restoreFile(root, rel, hdr, tr, opts.Force); err != nil {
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
	for _, symlink := range restoredSymlinks {
		if err := validateSymlinkTarget(root, symlink.rel, symlink.link); err != nil {
			return res, fmt.Errorf(i18n.T("restore: symlink %s causes a path to escape home: %w", "restore: symlink %s faz um caminho escapar do home: %w"), symlink.rel, err)
		}
	}
	restoreComplete = true
	return res, nil
}

func validateRestoreParents(root *os.Root, rel string) error {
	if root == nil {
		return nil
	}
	parent := filepath.Dir(filepath.FromSlash(rel))
	if parent == "." {
		return nil
	}
	current := "."
	for _, part := range strings.Split(parent, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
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

func scanArchive(file string, identities []age.Identity) (manifest Manifest, entries []archiveEntry, retErr error) {
	_, _, tr, closeFn, err := openTar(file, identities)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer func() {
		if err := closeFn(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close archive: %w", "restore: fechar arquivo: %w"), err))
		}
	}()

	foundManifest := false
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
		entries = append(entries, archiveEntry{rel: rel, typ: hdr.Typeflag, size: hdr.Size, link: hdr.Linkname})
	}
	if !foundManifest {
		return Manifest{}, nil, errors.New(i18n.T("restore: file is not a mestrion backup (missing manifest)", "restore: arquivo não é um backup do mestrion (manifesto ausente)"))
	}
	return manifest, entries, nil
}

func selectRestoreContent(manifest Manifest, entries []archiveEntry, profiles []agent.Profile, includeShared bool) (Manifest, []archiveEntry, error) {
	if len(profiles) == 0 && !includeShared {
		return Manifest{}, nil, errors.New(i18n.T("restore: no agents selected", "restore: nenhum agente selecionado"))
	}

	selectedIDs := make(map[string]bool, len(profiles)+1)
	for _, profile := range profiles {
		found := false
		for _, archived := range manifest.Agents {
			if archived.ID == profile.ID {
				found = true
				break
			}
		}
		if !found {
			return Manifest{}, nil, fmt.Errorf(i18n.T(
				"restore: agent %q is not present in the archive",
				"restore: agente %q não está presente no arquivo",
			), profile.ID)
		}
		selectedIDs[profile.ID] = true
	}
	if includeShared {
		selectedIDs["shared"] = true
	}

	selectedManifest := manifest
	selectedManifest.Agents = nil
	selectedManifest.Files = 0
	selectedManifest.Bytes = 0
	for _, archived := range manifest.Agents {
		if selectedIDs[archived.ID] {
			selectedManifest.Agents = append(selectedManifest.Agents, archived)
			selectedManifest.Files += archived.Files
			selectedManifest.Bytes += archived.Bytes
		}
	}

	selectedEntries := make([]archiveEntry, 0, len(entries))
	for _, entry := range entries {
		if restoreEntrySelected(entry.rel, profiles, includeShared) {
			selectedEntries = append(selectedEntries, entry)
		}
	}
	return selectedManifest, selectedEntries, nil
}

func restoreEntrySelected(rel string, profiles []agent.Profile, includeShared bool) bool {
	for _, profile := range profiles {
		for _, entry := range profile.BackupEntries {
			if restorePathWithin(rel, entry.Path) {
				return true
			}
		}
		for _, authPath := range profile.AuthPaths {
			if restorePathWithin(rel, authPath) {
				return true
			}
		}
	}
	if includeShared {
		for _, entry := range agent.SharedBackupEntries {
			if restorePathWithin(rel, entry.Path) {
				return true
			}
		}
	}
	return false
}

func restorePathWithin(rel, root string) bool {
	root = cleanHomeRel(root)
	return root != "" && (rel == root || strings.HasPrefix(rel, root+"/"))
}

func openTar(file string, identities []age.Identity) (*os.File, *gzip.Reader, *tar.Reader, func() error, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("restore: abrir %s: %w", file, err)
	}
	archive, err := archiveReader(f, identities)
	if err != nil {
		return nil, nil, nil, nil, errors.Join(err, closeArchiveFile(f))
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return nil, nil, nil, nil, errors.Join(fmt.Errorf("restore: gzip: %w", err), closeArchiveFile(f))
	}
	tr := tar.NewReader(gz)
	return f, gz, tr, func() error {
		return errors.Join(gz.Close(), f.Close())
	}, nil
}

func closeArchiveFile(file *os.File) error {
	if err := file.Close(); err != nil {
		return fmt.Errorf(i18n.T("restore: close archive file: %w", "restore: fechar arquivo do backup: %w"), err)
	}
	return nil
}

func cleanArchiveName(name string) (string, error) {
	if !strings.HasPrefix(name, payloadPrefix) {
		return "", fmt.Errorf(i18n.T("restore: unexpected entry %q", "restore: entrada inesperada %q"), name)
	}
	rel := strings.TrimPrefix(name, payloadPrefix)
	rel = strings.TrimSuffix(rel, "/")
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), name)
	}
	rel = path.Clean(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") ||
		strings.ContainsRune(rel, 0) || strings.Contains(rel, `\`) || hasWindowsVolumePrefix(rel) ||
		!filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf(i18n.T("restore: invalid path %q", "restore: caminho inválido %q"), name)
	}
	return rel, nil
}

func validateLink(rel, link string) error {
	if link == "" || isAbsoluteLink(link) || strings.ContainsRune(link, 0) || strings.Contains(link, `\`) {
		return fmt.Errorf(i18n.T("restore: invalid symlink in %q", "restore: symlink inválido em %q"), rel)
	}
	resolved := path.Clean(path.Join(path.Dir(rel), link))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf(i18n.T("restore: symlink %q points outside home", "restore: symlink %q aponta para fora do home"), rel)
	}
	return nil
}

func validateSymlinkTarget(root *os.Root, rel, link string) error {
	current := filepath.Dir(filepath.FromSlash(rel))
	pending := strings.Split(filepath.ToSlash(link), "/")
	followed := 0

	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if current == "." {
				return fmt.Errorf(i18n.T("restore: symlink %q points outside home", "restore: symlink %q aponta para fora do home"), rel)
			}
			current = filepath.Dir(current)
		default:
			next := filepath.Join(current, filepath.FromSlash(part))
			info, err := root.Lstat(next)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf(i18n.T("restore: inspect symlink target %q: %w", "restore: verificar destino do symlink %q: %w"), rel, err)
			}
			if err == nil && info.Mode()&os.ModeSymlink != 0 {
				followed++
				if followed > 255 {
					return fmt.Errorf(i18n.T("restore: too many symlinks while resolving %q", "restore: symlinks demais ao resolver %q"), rel)
				}
				target, err := root.Readlink(next)
				if err != nil {
					return fmt.Errorf(i18n.T("restore: read symlink target %s: %w", "restore: ler destino do symlink %s: %w"), next, err)
				}
				if isAbsoluteLink(target) {
					return fmt.Errorf(i18n.T("restore: symlink %q points outside home", "restore: symlink %q aponta para fora do home"), rel)
				}
				current = filepath.Dir(next)
				pending = append(strings.Split(filepath.ToSlash(target), "/"), pending...)
				continue
			}
			current = next
		}
		if !filepath.IsLocal(current) {
			return fmt.Errorf(i18n.T("restore: symlink %q points outside home", "restore: symlink %q aponta para fora do home"), rel)
		}
	}
	return nil
}

func isAbsoluteLink(link string) bool {
	return path.IsAbs(link) || filepath.IsAbs(filepath.FromSlash(link)) || hasWindowsVolumePrefix(link)
}

func hasWindowsVolumePrefix(p string) bool {
	return len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':'
}

func withinDir(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func restoreDir(root *os.Root, rel string, hdr *tar.Header, force bool) error {
	dst := filepath.FromSlash(rel)
	mode := os.FileMode(hdr.Mode).Perm()
	if mode == 0 {
		mode = 0o755
	}
	if fi, err := root.Lstat(dst); err == nil {
		if !fi.IsDir() {
			if !force {
				return errors.New(i18n.T("already exists and is not a directory", "já existe e não é diretório"))
			}
			if err := root.Remove(dst); err != nil {
				return err
			}
		} else {
			return nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.MkdirAll(dst, mode|0o700); err != nil {
		return err
	}
	_ = root.Chmod(dst, mode)
	if !hdr.ModTime.IsZero() {
		_ = root.Chtimes(dst, hdr.ModTime, hdr.ModTime)
	}
	return nil
}

func restoreSymlink(root *os.Root, rel, link string, force bool) error {
	dst := filepath.FromSlash(rel)
	if err := root.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if fi, err := root.Lstat(dst); err == nil {
		if !force {
			return errors.New(i18n.T("already exists", "já existe"))
		}
		if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			return errors.New(i18n.T("a directory exists at this path", "existe um diretório nesse caminho"))
		}
		if err := root.Remove(dst); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return root.Symlink(filepath.FromSlash(link), dst)
}

func restoreFile(root *os.Root, rel string, hdr *tar.Header, r io.Reader, force bool) (retErr error) {
	dst := filepath.FromSlash(rel)
	parent := filepath.Dir(dst)
	if err := root.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(hdr.Mode).Perm()
	if mode == 0 {
		mode = 0o600
	}
	if !force {
		f, err := root.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		return writeRestored(root, f, dst, hdr, r)
	}

	tmp, tmpName, err := createRestoreTemp(root, parent)
	if err != nil {
		return err
	}
	cleanup := true
	tmpOpen := true
	defer func() {
		if tmpOpen {
			if err := tmp.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close temporary file: %w", "restore: fechar arquivo temporário: %w"), err))
			}
		}
		if cleanup {
			if err := root.Remove(tmpName); err != nil && !errors.Is(err, fs.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: remove temporary file: %w", "restore: remover arquivo temporário: %w"), err))
			}
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := writeRestored(root, tmp, tmpName, hdr, r); err != nil {
		tmpOpen = false
		return err
	}
	tmpOpen = false
	if err := root.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func createRestoreTemp(root *os.Root, parent string) (*os.File, string, error) {
	for range 10 {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, "", fmt.Errorf(i18n.T("restore: generate temporary filename: %w", "restore: gerar nome de arquivo temporário: %w"), err)
		}
		name := filepath.Join(parent, ".mestrion-restore-"+hex.EncodeToString(random[:]))
		file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return file, name, nil
	}
	return nil, "", errors.New(i18n.T("restore: could not create a temporary file", "restore: não foi possível criar um arquivo temporário"))
}

func writeRestored(root *os.Root, f *os.File, name string, hdr *tar.Header, r io.Reader) error {
	if _, err := io.Copy(f, r); err != nil {
		if closeErr := f.Close(); closeErr != nil {
			return errors.Join(err, fmt.Errorf(i18n.T("restore: close %s: %w", "restore: fechar %s: %w"), name, closeErr))
		}
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf(i18n.T("restore: close %s: %w", "restore: fechar %s: %w"), name, err)
	}
	if !hdr.ModTime.IsZero() {
		_ = root.Chtimes(name, hdr.ModTime, hdr.ModTime)
	}
	return nil
}
