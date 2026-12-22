package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
)

// Restore merge strategies for existing destination paths.
const (
	MergeKeepExisting  = "keep-existing"
	MergeKeepNewer     = "keep-newer"
	MergePreferArchive = "prefer-archive"
)

// RestoreOptions configures a restore.
type RestoreOptions struct {
	Archive        string
	Home           string
	Agents         []agent.Profile
	IncludeShared  bool
	Force          bool
	DryRun         bool
	Merge          string
	BackupExisting bool
	Identities     []age.Identity
	Progress       func(done, total int) error
}

// RestoreResult reports what a restore did (or would do).
type RestoreResult struct {
	Manifest  Manifest
	Files     int
	Symlinks  int
	Dirs      int
	Bytes     int64
	Conflicts []string
	Kept      []string
	Replaced  []string
	BackedUp  []string
	BackupDir string
}

type archiveEntry struct {
	rel     string
	typ     byte
	size    int64
	link    string
	modTime time.Time
}

// ArchiveEntry describes one payload entry without extracting it.
type ArchiveEntry struct {
	Path       string
	Type       string
	Size       int64
	LinkTarget string
}

// VerifyResult reports the contents validated by Verify.
type VerifyResult struct {
	Manifest Manifest
	Files    int
	Symlinks int
	Dirs     int
	Bytes    int64
}

// Verify checks archive structure, per-file SHA-256 hashes (format v2) and
// manifest totals without writing any files.
func Verify(file string, identities []age.Identity) (VerifyResult, error) {
	manifest, entries, err := scanArchive(file, identities)
	if err != nil {
		return VerifyResult{}, fmt.Errorf(i18n.T("verify: corrupt archive %s: %w", "verificar: arquivo corrompido %s: %w"), file, err)
	}
	res := VerifyResult{Manifest: manifest}
	for _, entry := range entries {
		switch entry.typ {
		case tar.TypeReg:
			res.Files++
			res.Bytes += entry.size
		case tar.TypeSymlink:
			res.Symlinks++
		case tar.TypeDir:
			res.Dirs++
		}
	}
	if err := verifyManifestTotals(manifest, res); err != nil {
		return VerifyResult{}, fmt.Errorf(i18n.T("verify: corrupt archive %s: %w", "verificar: arquivo corrompido %s: %w"), file, err)
	}
	return res, nil
}

func verifyManifestTotals(manifest Manifest, res VerifyResult) error {
	if manifest.Files != res.Files+res.Symlinks {
		return fmt.Errorf(i18n.T("manifest records %d files, archive contains %d", "manifesto registra %d arquivos, arquivo contém %d"), manifest.Files, res.Files+res.Symlinks)
	}
	if manifest.Bytes != res.Bytes {
		return fmt.Errorf(i18n.T("manifest records %d bytes, archive contains %d", "manifesto registra %d bytes, arquivo contém %d"), manifest.Bytes, res.Bytes)
	}
	var agentFiles int
	var agentBytes int64
	for _, summary := range manifest.Agents {
		if summary.Files < 0 || summary.Bytes < 0 {
			return errors.New(i18n.T("manifest contains negative agent totals", "manifesto contém totais negativos de agente"))
		}
		agentFiles += summary.Files
		agentBytes += summary.Bytes
	}
	if len(manifest.Agents) > 0 && (agentFiles != manifest.Files || agentBytes != manifest.Bytes) {
		return fmt.Errorf(i18n.T("agent totals (%d files, %d bytes) do not match manifest totals (%d files, %d bytes)",
			"totais dos agentes (%d arquivos, %d bytes) não correspondem aos totais do manifesto (%d arquivos, %d bytes)"),
			agentFiles, agentBytes, manifest.Files, manifest.Bytes)
	}
	return nil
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
	switch opts.Merge {
	case "", MergeKeepExisting, MergeKeepNewer, MergePreferArchive:
	default:
		return RestoreResult{}, fmt.Errorf(i18n.T("restore: unknown merge strategy %q (choose keep-existing, keep-newer or prefer-archive)", "restore: estratégia de mesclagem desconhecida %q (escolha keep-existing, keep-newer ou prefer-archive)"), opts.Merge)
	}
	if opts.Merge != "" && opts.Force {
		return RestoreResult{}, errors.New(i18n.T("restore: --merge and --force cannot be combined", "restore: --merge e --force não podem ser combinados"))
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
	// Destination-aware portability preflight (#116): on Windows, reject paths
	// Windows cannot represent and case-insensitive collisions before any
	// planning reads or writes touch the destination.
	if runtime.GOOS == "windows" {
		if err := preflightWindowsPaths(entries); err != nil {
			return RestoreResult{Manifest: manifest}, err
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

	type restoreAction int
	const (
		actionRestore restoreAction = iota
		actionKeep
		actionReplace
	)
	type restorePlan struct {
		action restoreAction
	}
	plans := make([]restorePlan, len(entries))
	existing := make([]fs.FileInfo, len(entries))
	for i, e := range entries {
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
		if e.typ == tar.TypeDir && fi.IsDir() {
			continue
		}
		existing[i] = fi
		res.Conflicts = append(res.Conflicts, e.rel)
	}
	if len(res.Conflicts) > 0 && opts.Merge == "" && !opts.Force {
		return res, fmt.Errorf(i18n.T("restore: %d path(s) already exist in %s (use --force to overwrite)", "restore: %d caminho(s) já existem em %s (use --force para sobrescrever)"), len(res.Conflicts), home)
	}

	for i, e := range entries {
		if existing[i] == nil {
			continue
		}
		if existing[i].IsDir() {
			if opts.Merge == MergeKeepExisting || opts.Merge == MergeKeepNewer {
				plans[i].action = actionKeep
				res.Kept = append(res.Kept, e.rel)
				continue
			}
			return res, fmt.Errorf(i18n.T("restore: %q is an existing directory and cannot be replaced by an archived file or symlink", "restore: %q é um diretório existente e não pode ser substituído por um arquivo ou symlink do backup"), e.rel)
		}
		replace := false
		switch opts.Merge {
		case "":
			replace = opts.Force
		case MergeKeepExisting:
			replace = false
		case MergePreferArchive:
			replace = true
		case MergeKeepNewer:
			replace = e.modTime.After(existing[i].ModTime())
		}
		if !replace {
			plans[i].action = actionKeep
			res.Kept = append(res.Kept, e.rel)
			continue
		}
		plans[i].action = actionReplace
		res.Replaced = append(res.Replaced, e.rel)
		if opts.BackupExisting {
			res.BackedUp = append(res.BackedUp, e.rel)
		}
	}

	for i, e := range entries {
		if plans[i].action == actionKeep {
			continue
		}
		switch e.typ {
		case tar.TypeDir:
			res.Dirs++
		case tar.TypeSymlink:
			res.Symlinks++
		case tar.TypeReg:
			res.Files++
			res.Bytes += e.size
		}
	}
	if opts.DryRun {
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
	var journal *restoreJournal
	if root != nil {
		journal = &restoreJournal{root: root}
	}
	restoreComplete := false
	defer func() {
		if restoreComplete || journal == nil {
			return
		}
		if err := journal.rollback(); err != nil {
			retErr = errors.Join(retErr, err)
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
	entryIndex := -1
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
		entryIndex++
		plan := plans[entryIndex]
		if plan.action == actionKeep {
			progressDone++
			if opts.Progress != nil {
				if err := opts.Progress(progressDone, len(entries)); err != nil {
					return res, fmt.Errorf(i18n.T("restore: progress: %w", "restore: progresso: %w"), err)
				}
			}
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
		replace := plan.action == actionReplace
		if replace {
			if err := journal.prepare(rel, opts.BackupExisting); err != nil {
				return res, err
			}
			if opts.BackupExisting && res.BackupDir == "" && journal.backupRoot != "" {
				res.BackupDir = filepath.Join(home, filepath.FromSlash(journal.backupRoot))
			}
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := restoreDir(root, rel, hdr, replace, journal); err != nil {
				return res, fmt.Errorf(i18n.T("restore: directory %s: %w", "restore: diretório %s: %w"), rel, err)
			}
		case tar.TypeSymlink:
			if err := validateLink(rel, hdr.Linkname); err != nil {
				return res, err
			}
			if err := validateSymlinkTarget(root, rel, hdr.Linkname); err != nil {
				return res, err
			}
			if err := restoreSymlink(root, rel, hdr.Linkname, replace, journal); err != nil {
				return res, fmt.Errorf(i18n.T("restore: symlink %s: %w", "restore: symlink %s: %w"), rel, err)
			}
			restoredSymlinks = append(restoredSymlinks, archiveEntry{rel: rel, typ: hdr.Typeflag, link: hdr.Linkname})
		case tar.TypeReg:
			if err := restoreFile(root, rel, hdr, tr, replace, journal); err != nil {
				return res, fmt.Errorf(i18n.T("restore: file %s: %w", "restore: arquivo %s: %w"), rel, err)
			}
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
	if journal != nil {
		if err := journal.discardBackups(); err != nil {
			return res, err
		}
	}
	return res, nil
}

type restoreBackup struct {
	path     string
	backup   string
	preserve bool
}

type restoreJournal struct {
	root       *os.Root
	created    []string
	backups    []restoreBackup
	backupRoot string
	backupDirs []string
}

func (j *restoreJournal) prepare(rel string, preserve bool) error {
	if j == nil || j.root == nil {
		return nil
	}
	dst := filepath.FromSlash(rel)
	if preserve {
		if err := j.ensureBackupRoot(); err != nil {
			return err
		}
		backup := filepath.Join(filepath.FromSlash(j.backupRoot), dst)
		if parent := path.Dir(path.Join(j.backupRoot, rel)); parent != "." && parent != j.backupRoot {
			if err := mkdirAllTrackedInto(j.root, parent, 0o700, &j.backupDirs); err != nil {
				return fmt.Errorf(i18n.T("restore: create backup directory for %s: %w", "restore: criar diretório de backup para %s: %w"), rel, err)
			}
		}
		if err := j.root.Rename(dst, backup); err != nil {
			return fmt.Errorf(i18n.T("restore: move existing %s to backup: %w", "restore: mover %s existente para backup: %w"), dst, err)
		}
		j.backups = append(j.backups, restoreBackup{path: dst, backup: backup, preserve: true})
		return nil
	}
	backup, err := j.moveToBackup(dst)
	if err != nil {
		return err
	}
	j.backups = append(j.backups, restoreBackup{path: dst, backup: backup})
	return nil
}

func (j *restoreJournal) ensureBackupRoot() error {
	if j.backupRoot != "" {
		return nil
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	for range 10 {
		var random [4]byte
		if _, err := rand.Read(random[:]); err != nil {
			return fmt.Errorf(i18n.T("restore: generate backup directory name: %w", "restore: gerar nome do diretório de backup: %w"), err)
		}
		rootRel := path.Join(".mestrion/restore-backups", stamp+"-"+hex.EncodeToString(random[:]))
		if _, err := j.root.Lstat(filepath.FromSlash(rootRel)); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := mkdirAllTrackedInto(j.root, rootRel, 0o700, &j.backupDirs); err != nil {
			return fmt.Errorf(i18n.T("restore: create backup directory: %w", "restore: criar diretório de backup: %w"), err)
		}
		j.backupRoot = rootRel
		return nil
	}
	return errors.New(i18n.T("restore: could not create a backup directory", "restore: não foi possível criar um diretório de backup"))
}

func (j *restoreJournal) moveToBackup(dst string) (string, error) {
	parent := filepath.Dir(dst)
	for range 10 {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return "", fmt.Errorf(i18n.T("restore: generate backup filename: %w", "restore: gerar nome de backup temporário: %w"), err)
		}
		backup := filepath.Join(parent, ".mestrion-restore-backup-"+hex.EncodeToString(random[:]))
		if _, err := j.root.Lstat(backup); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err := j.root.Rename(dst, backup); err != nil {
			return "", fmt.Errorf(i18n.T("restore: preserve existing %s: %w", "restore: preservar %s existente: %w"), dst, err)
		}
		return backup, nil
	}
	return "", errors.New(i18n.T("restore: could not create a backup filename", "restore: não foi possível criar um nome de backup"))
}

func (j *restoreJournal) rollback() error {
	var errs []error
	for i := len(j.created) - 1; i >= 0; i-- {
		path := j.created[i]
		if err := j.root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf(i18n.T("restore: remove partial path %s: %w", "restore: remover caminho parcial %s: %w"), path, err))
		}
	}
	for i := len(j.backups) - 1; i >= 0; i-- {
		b := j.backups[i]
		if err := j.root.Remove(b.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf(i18n.T("restore: remove partial path %s: %w", "restore: remover caminho parcial %s: %w"), b.path, err))
		}
		if err := j.root.Rename(b.backup, b.path); err != nil {
			errs = append(errs, fmt.Errorf(i18n.T("restore: restore existing %s: %w", "restore: restaurar %s existente: %w"), b.path, err))
		}
	}
	for i := len(j.backupDirs) - 1; i >= 0; i-- {
		if err := j.root.Remove(j.backupDirs[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf(i18n.T("restore: remove backup directory %s: %w", "restore: remover diretório de backup %s: %w"), j.backupDirs[i], err))
		}
	}
	return errors.Join(errs...)
}

func (j *restoreJournal) discardBackups() error {
	var errs []error
	for _, b := range j.backups {
		if b.preserve {
			continue
		}
		if err := j.root.Remove(b.backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf(i18n.T("restore: remove overwrite backup %s: %w", "restore: remover backup de sobrescrita %s: %w"), b.backup, err))
		}
	}
	j.backups = nil
	return errors.Join(errs...)
}

func mkdirAllTracked(root *os.Root, rel string, mode fs.FileMode, journal *restoreJournal) error {
	var created *[]string
	if journal != nil {
		created = &journal.created
	}
	return mkdirAllTrackedInto(root, rel, mode, created)
}

func mkdirAllTrackedInto(root *os.Root, rel string, mode fs.FileMode, created *[]string) error {
	rel = path.Clean(strings.TrimSuffix(rel, "/"))
	if rel == "." || rel == "" {
		return nil
	}
	current := ""
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." {
			continue
		}
		current = path.Join(current, part)
		full := filepath.FromSlash(current)
		info, err := root.Lstat(full)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%s exists and is not a directory", full)
			}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(full, mode); err != nil {
			return err
		}
		if created != nil {
			*created = append(*created, full)
		}
	}
	return nil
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
	computed := map[string]string{}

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
			if manifest.Format != Format && manifest.Format != FormatV1 {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: unsupported format %q (supported: %q, %q)", "restore: formato não suportado %q (suportados: %q, %q)"), manifest.Format, FormatV1, Format)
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
		if hdr.Typeflag == tar.TypeReg {
			sum := sha256.New()
			if _, err := io.Copy(sum, tr); err != nil {
				return Manifest{}, nil, fmt.Errorf(i18n.T("restore: read %s: %w", "restore: ler %s: %w"), hdr.Name, err)
			}
			computed[rel] = hex.EncodeToString(sum.Sum(nil))
		}
		entries = append(entries, archiveEntry{rel: rel, typ: hdr.Typeflag, size: hdr.Size, link: hdr.Linkname, modTime: hdr.ModTime})
	}
	if !foundManifest {
		return Manifest{}, nil, errors.New(i18n.T("restore: file is not a mestrion backup (missing manifest)", "restore: arquivo não é um backup do mestrion (manifesto ausente)"))
	}
	if manifest.Format == Format {
		if err := validateManifestHashes(manifest, entries, computed); err != nil {
			return Manifest{}, nil, err
		}
	}
	return manifest, entries, nil
}

func validateManifestHashes(manifest Manifest, entries []archiveEntry, computed map[string]string) error {
	expected := make(map[string]string, len(manifest.Hashes))
	for _, fileHash := range manifest.Hashes {
		digest := strings.ToLower(fileHash.SHA256)
		if fileHash.Path == "" || len(digest) != sha256.Size*2 {
			return fmt.Errorf(i18n.T("restore: invalid manifest hash entry for %q", "restore: entrada de hash inválida no manifesto para %q"), fileHash.Path)
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return fmt.Errorf(i18n.T("restore: invalid manifest hash for %q: %w", "restore: hash inválido no manifesto para %q: %w"), fileHash.Path, err)
		}
		if _, duplicate := expected[fileHash.Path]; duplicate {
			return fmt.Errorf(i18n.T("restore: duplicate hash for %q in manifest", "restore: hash duplicado para %q no manifesto"), fileHash.Path)
		}
		expected[fileHash.Path] = digest
	}

	fileCount := 0
	for _, entry := range entries {
		if entry.typ != tar.TypeReg {
			continue
		}
		fileCount++
		want, ok := expected[entry.rel]
		if !ok {
			return fmt.Errorf(i18n.T("restore: manifest is missing a hash for %q", "restore: manifesto não tem hash para %q"), entry.rel)
		}
		got := computed[entry.rel]
		if want != got {
			return fmt.Errorf(i18n.T("restore: checksum mismatch for %q: expected %s, got %s", "restore: checksum não corresponde para %q: esperado %s, obtido %s"), entry.rel, want, got)
		}
	}
	if len(expected) != fileCount {
		var missing []string
		for rel := range expected {
			if _, ok := computed[rel]; !ok {
				missing = append(missing, rel)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			return fmt.Errorf(i18n.T("restore: manifest lists hashes for missing file(s): %s", "restore: manifesto lista hashes de arquivo(s) ausente(s): %s"), strings.Join(missing, ", "))
		}
		return fmt.Errorf(i18n.T("restore: manifest hash count (%d) does not match archive files (%d)", "restore: quantidade de hashes no manifesto (%d) não corresponde aos arquivos do backup (%d)"), len(expected), fileCount)
	}
	return nil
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

// windowsReservedNames are DOS device names Windows refuses as path
// components, with or without an extension.
var windowsReservedNames = func() map[string]bool {
	names := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 1; i <= 9; i++ {
		names["COM"+string(rune('0'+i))] = true
		names["LPT"+string(rune('0'+i))] = true
	}
	return names
}()

// windowsInvalidComponent reports whether one slash-separated path component
// cannot be represented on Windows: reserved device names, characters Windows
// forbids, trailing dots/spaces, or control characters. It is pure and
// host-independent so tests exercise Windows rules on every CI host (#116).
func windowsInvalidComponent(component string) bool {
	if component == "" {
		return true
	}
	if strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
		return true
	}
	for _, r := range component {
		if r < 0x20 || unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
			return true
		}
	}
	stem := component
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	stem = strings.TrimRight(stem, " .")
	return windowsReservedNames[strings.ToUpper(stem)]
}

// validateWindowsPortablePath rejects a single archive path that Windows
// cannot represent.
func validateWindowsPortablePath(rel string) error {
	for _, component := range strings.Split(rel, "/") {
		if windowsInvalidComponent(component) {
			return fmt.Errorf(i18n.T("restore: path %q contains component %q that is invalid on Windows", "restore: caminho %q contém componente %q inválido no Windows"), rel, component)
		}
	}
	return nil
}

// preflightWindowsPaths validates every selected entry before restore writes
// anything: Windows-invalid components, plus full-path and ancestor
// case-insensitive collisions (distinct POSIX paths that would overwrite or
// alias each other on a case-insensitive destination). Conflicting archive
// paths are reported; callers must run this before touching the destination.
func preflightWindowsPaths(entries []archiveEntry) error {
	for _, entry := range entries {
		if err := validateWindowsPortablePath(entry.rel); err != nil {
			return err
		}
	}
	seen := make(map[string]string, len(entries))
	for _, entry := range entries {
		components := strings.Split(entry.rel, "/")
		for i := range components {
			folded := strings.ToLower(strings.Join(components[:i+1], "/"))
			if original, ok := seen[folded]; ok && original != strings.Join(components[:i+1], "/") {
				return fmt.Errorf(i18n.T("restore: paths %q and %q collide on a case-insensitive destination", "restore: caminhos %q e %q colidem em um destino case-insensitive"), original, entry.rel)
			}
			seen[folded] = strings.Join(components[:i+1], "/")
		}
	}
	return nil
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

func restoreDir(root *os.Root, rel string, hdr *tar.Header, force bool, journal *restoreJournal) error {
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
	if err := mkdirAllTracked(root, rel, mode|0o700, journal); err != nil {
		return err
	}
	_ = root.Chmod(dst, mode)
	if !hdr.ModTime.IsZero() {
		_ = root.Chtimes(dst, hdr.ModTime, hdr.ModTime)
	}
	return nil
}

func restoreSymlink(root *os.Root, rel, link string, force bool, journal *restoreJournal) error {
	dst := filepath.FromSlash(rel)
	if parent := path.Dir(rel); parent != "." {
		if err := mkdirAllTracked(root, parent, 0o755, journal); err != nil {
			return err
		}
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
	if journal != nil {
		journal.created = append(journal.created, dst)
	}
	return root.Symlink(filepath.FromSlash(link), dst)
}

func restoreFile(root *os.Root, rel string, hdr *tar.Header, r io.Reader, force bool, journal *restoreJournal) (retErr error) {
	dst := filepath.FromSlash(rel)
	parent := filepath.Dir(dst)
	if parentRel := path.Dir(rel); parentRel != "." {
		if err := mkdirAllTracked(root, parentRel, 0o755, journal); err != nil {
			return err
		}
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
		if journal != nil {
			journal.created = append(journal.created, dst)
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
	if journal != nil {
		journal.created = append(journal.created, dst)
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
