// Package backup creates and restores portable archives with the state of
// every supported coding agent: configuration, skills, MCP setup and session
// history.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/version"
)

const (
	// ManifestName is the archive entry holding the backup metadata.
	ManifestName = "mestrion-backup.json"
	// Format identifies the current archive layout version.
	Format = "mestrion-backup/v2"
	// FormatV1 identifies archives created before per-file hashes were added.
	FormatV1 = "mestrion-backup/v1"

	payloadPrefix = "files/"
)

// FileHash records the SHA-256 digest of one archived regular file.
type FileHash struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Options configures a backup.
type Options struct {
	Home          string
	Agents        []agent.Profile
	IncludeShared bool
	IncludeAuth   bool
	Recipients    []age.Recipient
	Output        string
	// Writer receives the archive when Output is "-" (stdout).
	Writer io.Writer
	Force  bool
	// Jobs bounds how many regular files are staged and hashed concurrently.
	// Zero or one keeps the default single-worker behavior.
	Jobs     int
	Progress func(done, total int) error
}

// AgentSummary is the per-agent section of the manifest.
type AgentSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Manifest describes what an archive contains.
type Manifest struct {
	Format      string         `json:"format"`
	Version     string         `json:"mestrion_version,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	Hostname    string         `json:"hostname,omitempty"`
	IncludeAuth bool           `json:"include_auth"`
	Encrypted   bool           `json:"encrypted,omitempty"`
	Agents      []AgentSummary `json:"agents"`
	Files       int            `json:"files"`
	Bytes       int64          `json:"bytes"`
	Hashes      []FileHash     `json:"hashes,omitempty"`
}

// Result reports a finished backup.
type Result struct {
	Path     string
	Size     int64
	Manifest Manifest
	Warnings []string
}

type owner struct {
	id, name string
	entries  []agent.BackupEntry
	auth     map[string]bool
	files    int
	bytes    int64
}

type planItem struct {
	owner *owner
	rel   string // home-relative slash path
	name  string // archive entry name
	typ   byte   // tar.TypeReg, tar.TypeDir or tar.TypeSymlink
	mode  fs.FileMode
	mod   time.Time
	size  int64
	link  string
	src   string // absolute source path (or staged snapshot)
}

// Create writes a tar.gz archive with the selected agents' state.
func Create(opts Options) (result Result, retErr error) {
	if opts.Home == "" {
		return Result{}, errors.New(i18n.T("backup: home not provided", "backup: home não informado"))
	}
	if opts.Output == "" {
		return Result{}, errors.New(i18n.T("backup: output file not provided", "backup: arquivo de saída não informado"))
	}
	if len(opts.Agents) == 0 {
		return Result{}, errors.New(i18n.T("backup: no agents selected", "backup: nenhum agente selecionado"))
	}
	home, err := filepath.Abs(opts.Home)
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: home: %w", "backup: home: %w"), err)
	}

	tmpDir, err := os.MkdirTemp("", "mestrion-backup-*")
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: temp dir: %w", "backup: temporário: %w"), err)
	}
	defer func() {
		if err := os.RemoveAll(tmpDir); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("backup: remove temporary directory: %w", "backup: remover diretório temporário: %w"), err))
		}
	}()

	owners, items, warnings, err := buildPlan(home, opts, tmpDir)
	if err != nil {
		return Result{}, err
	}

	if opts.Jobs < 0 {
		return Result{}, errors.New(i18n.T("backup: jobs must not be negative", "backup: jobs não pode ser negativo"))
	}
	// Stage every regular file and hash the staged bytes in the same pass, so
	// the manifest hashes always describe the exact bytes later written to the
	// archive, even if a source changes after planning (#115). --jobs bounds
	// how many files are staged concurrently while keeping plan order (#67).
	manifestHashes, err := stagePlan(items, tmpDir, opts.Jobs)
	if err != nil {
		return Result{}, err
	}

	now := time.Now().UTC()
	manifest := Manifest{
		Format:      Format,
		Version:     version.String(),
		CreatedAt:   now,
		IncludeAuth: opts.IncludeAuth,
		Encrypted:   len(opts.Recipients) > 0,
	}
	if host, err := os.Hostname(); err == nil {
		manifest.Hostname = host
	}
	for _, o := range owners {
		manifest.Agents = append(manifest.Agents, AgentSummary{
			ID: o.id, Name: o.name, Files: o.files, Bytes: o.bytes,
		})
		manifest.Files += o.files
		manifest.Bytes += o.bytes
	}
	manifest.Hashes = manifestHashes
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: manifest: %w", "backup: manifesto: %w"), err)
	}

	streaming := opts.Output == "-"
	var f *os.File
	counter := &countingWriter{}
	var output io.Writer
	if streaming {
		counter.w = opts.Writer
		if counter.w == nil {
			counter.w = os.Stdout
		}
		output = counter
	} else {
		flags := os.O_CREATE | os.O_WRONLY
		if opts.Force {
			flags |= os.O_TRUNC
		} else {
			flags |= os.O_EXCL
		}
		f, err = os.OpenFile(opts.Output, flags, 0o600)
		if err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: create %s: %w", "backup: criar %s: %w"), opts.Output, err)
		}
		if err := f.Chmod(0o600); err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: secure output file: %w", "backup: proteger arquivo de saída: %w"), err)
		}
		output = f
	}
	ok := false
	fileClosed := false
	defer func() {
		if !ok && !streaming {
			if !fileClosed {
				if err := f.Close(); err != nil {
					retErr = errors.Join(retErr, fmt.Errorf(i18n.T("backup: close incomplete output: %w", "backup: fechar arquivo de saída incompleto: %w"), err))
				}
			}
			if err := os.Remove(opts.Output); err != nil && !errors.Is(err, os.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("backup: remove incomplete output: %w", "backup: remover arquivo de saída incompleto: %w"), err))
			}
		}
	}()

	archiveWriter := output
	var encryptedWriter io.WriteCloser
	encryptedClosed := false
	defer func() {
		if encryptedWriter != nil && !encryptedClosed {
			if err := encryptedWriter.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("backup: close age encryption: %w", "backup: fechar criptografia age: %w"), err))
			}
		}
	}()
	if len(opts.Recipients) > 0 {
		encryptedWriter, err = age.Encrypt(output, opts.Recipients...)
		if err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: age encryption: %w", "backup: criptografia age: %w"), err)
		}
		archiveWriter = encryptedWriter
	}
	gz, err := gzip.NewWriterLevel(archiveWriter, gzip.BestSpeed)
	if err != nil {
		return Result{}, fmt.Errorf("backup: gzip: %w", err)
	}
	tw := tar.NewWriter(gz)

	hdr := &tar.Header{
		Name:     ManifestName,
		Mode:     0o600,
		Size:     int64(len(manifestBytes)),
		ModTime:  now,
		Typeflag: tar.TypeReg,
		Format:   tar.FormatPAX,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: manifest: %w", "backup: manifesto: %w"), err)
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: manifest: %w", "backup: manifesto: %w"), err)
	}

	for i, it := range items {
		hdr := &tar.Header{
			Name:    it.name,
			Mode:    int64(it.mode.Perm()),
			ModTime: it.mod,
			Format:  tar.FormatPAX,
		}
		switch it.typ {
		case tar.TypeDir:
			hdr.Name += "/"
			hdr.Typeflag = tar.TypeDir
			if err := tw.WriteHeader(hdr); err != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: %s: %w", "backup: %s: %w"), it.rel, err)
			}
		case tar.TypeSymlink:
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = it.link
			if err := tw.WriteHeader(hdr); err != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: %s: %w", "backup: %s: %w"), it.rel, err)
			}
		case tar.TypeReg:
			hdr.Typeflag = tar.TypeReg
			hdr.Size = it.size
			if err := tw.WriteHeader(hdr); err != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: %s: %w", "backup: %s: %w"), it.rel, err)
			}
			src, err := os.Open(it.src)
			if err != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: open %s: %w", "backup: abrir %s: %w"), it.rel, err)
			}
			n, copyErr := io.CopyN(tw, src, it.size)
			closeErr := src.Close()
			if copyErr != nil {
				return Result{}, errors.Join(
					fmt.Errorf(i18n.T("backup: read %s (%d/%d bytes): %w", "backup: ler %s (%d/%d bytes): %w"), it.rel, n, it.size, copyErr),
					wrapBackupCloseError(it.rel, closeErr),
				)
			}
			if closeErr != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: close %s: %w", "backup: fechar %s: %w"), it.rel, closeErr)
			}
		}
		if opts.Progress != nil {
			if err := opts.Progress(i+1, len(items)); err != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: progress: %w", "backup: progresso: %w"), err)
			}
		}
	}

	if err := tw.Close(); err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: close tar: %w", "backup: fechar tar: %w"), err)
	}
	if err := gz.Close(); err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: close gzip: %w", "backup: fechar gzip: %w"), err)
	}
	if encryptedWriter != nil {
		err := encryptedWriter.Close()
		encryptedClosed = true
		if err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: close age encryption: %w", "backup: fechar criptografia age: %w"), err)
		}
	}
	if f != nil {
		err = f.Close()
		fileClosed = true
		if err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: close file: %w", "backup: fechar arquivo: %w"), err)
		}
	}
	ok = true

	size := counter.n
	if !streaming {
		st, err := os.Stat(opts.Output)
		if err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: final file: %w", "backup: arquivo final: %w"), err)
		}
		size = st.Size()
	}
	return Result{Path: opts.Output, Size: size, Manifest: manifest, Warnings: warnings}, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// stagePlan copies each regular-file source into a stable snapshot inside
// tmpDir while hashing those exact bytes. It rewrites items in place: src
// points at the snapshot, size is the staged length, and owner byte totals are
// adjusted to match. The archive loop then reads only snapshots, so a source
// changed after planning can never make the manifest disagree with the
// archived payload.
func stagePlan(items []planItem, tmpDir string, jobs int) ([]FileHash, error) {
	var regular []int
	for i := range items {
		if items[i].typ == tar.TypeReg {
			regular = append(regular, i)
		}
	}
	hashes := make([]FileHash, 0, len(regular))
	if len(regular) == 0 {
		return hashes, nil
	}
	if jobs <= 0 {
		jobs = 1
	}
	if jobs > len(regular) {
		jobs = len(regular)
	}
	type stageResult struct {
		hash   FileHash
		staged string
		size   int64
		err    error
	}
	results := make([]stageResult, len(regular))
	work := make(chan int)
	var wg sync.WaitGroup
	wg.Add(jobs)
	for range jobs {
		go func() {
			defer wg.Done()
			for k := range work {
				hash, staged, size, err := stageOne(items[regular[k]], tmpDir)
				results[k] = stageResult{hash: hash, staged: staged, size: size, err: err}
			}
		}()
	}
	for k := range regular {
		work <- k
	}
	close(work)
	wg.Wait()

	// Apply results in plan order so hashes, sizes, owner totals, and the
	// manifest remain deterministic regardless of worker scheduling.
	for k, index := range regular {
		r := results[k]
		if r.err != nil {
			return nil, r.err
		}
		it := &items[index]
		if it.owner != nil {
			it.owner.bytes += r.size - it.size
		}
		it.src = r.staged
		it.size = r.size
		hashes = append(hashes, r.hash)
	}
	return hashes, nil
}

// stageOne snapshots one regular file into tmpDir while hashing the exact
// bytes written to the snapshot.
func stageOne(it planItem, tmpDir string) (FileHash, string, int64, error) {
	src, err := os.Open(it.src)
	if err != nil {
		return FileHash{}, "", 0, fmt.Errorf(i18n.T("backup: read %s to stage snapshot: %w", "backup: ler %s para snapshot: %w"), it.rel, err)
	}
	stage, err := os.CreateTemp(tmpDir, "stage-*")
	if err != nil {
		_ = src.Close()
		return FileHash{}, "", 0, fmt.Errorf(i18n.T("backup: stage %s: %w", "backup: preparar snapshot de %s: %w"), it.rel, err)
	}
	sum := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(stage, sum), src)
	closeSrcErr := src.Close()
	closeStageErr := stage.Close()
	if copyErr != nil {
		return FileHash{}, "", 0, errors.Join(
			fmt.Errorf(i18n.T("backup: stage %s (%d bytes read): %w", "backup: preparar snapshot de %s (%d bytes lidos): %w"), it.rel, n, copyErr),
			wrapBackupCloseError(it.rel, closeSrcErr),
			wrapBackupCloseError(it.rel, closeStageErr),
		)
	}
	if closeSrcErr != nil {
		return FileHash{}, "", 0, wrapBackupCloseError(it.rel, closeSrcErr)
	}
	if closeStageErr != nil {
		return FileHash{}, "", 0, wrapBackupCloseError(it.rel, closeStageErr)
	}
	// Keep the snapshot's permissions aligned with the planned mode so the
	// tar header (already derived from it.mode) and the staged file agree.
	if err := os.Chmod(stage.Name(), it.mode.Perm()); err != nil {
		return FileHash{}, "", 0, fmt.Errorf(i18n.T("backup: stage %s: %w", "backup: preparar snapshot de %s: %w"), it.rel, err)
	}
	return FileHash{Path: it.rel, SHA256: hex.EncodeToString(sum.Sum(nil))}, stage.Name(), n, nil
}

func wrapBackupCloseError(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf(i18n.T("backup: close %s: %w", "backup: fechar %s: %w"), path, err)
}

func buildPlan(home string, opts Options, tmpDir string) ([]*owner, []planItem, []string, error) {
	var owners []*owner
	for _, p := range opts.Agents {
		o := &owner{id: p.ID, name: p.Name, auth: map[string]bool{}}
		o.entries = append(o.entries, p.BackupEntries...)
		for _, a := range p.AuthPaths {
			a = cleanHomeRel(a)
			if a == "" {
				continue
			}
			o.auth[a] = true
			o.entries = append(o.entries, agent.BackupEntry{Path: a})
		}
		owners = append(owners, o)
	}
	if opts.IncludeShared {
		owners = append(owners, &owner{
			id:      "shared",
			name:    i18n.T("Shared", "Compartilhado"),
			entries: agent.SharedBackupEntries,
			auth:    map[string]bool{},
		})
	}

	sqliteBin, _ := exec.LookPath("sqlite3")
	seen := map[string]bool{}
	skipCompanion := map[string]bool{}
	var items []planItem
	var warnings []string

	add := func(o *owner, it planItem, count bool) {
		items = append(items, it)
		if count {
			o.files++
			o.bytes += it.size
		}
	}

	for _, o := range owners {
		for _, entry := range o.entries {
			entryPath := cleanHomeRel(entry.Path)
			if entryPath == "" {
				continue
			}
			rootAbs := filepath.Join(home, filepath.FromSlash(entryPath))
			if _, err := os.Lstat(rootAbs); errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %v", entryPath, err))
				continue
			}
			var skips []string
			for _, s := range entry.Skip {
				if s = cleanHomeRel(s); s != "" {
					skips = append(skips, s)
				}
			}

			err := filepath.WalkDir(rootAbs, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					warnings = append(warnings, fmt.Sprintf("%s: %v", p, walkErr))
					if d != nil && d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				relHome, err := filepath.Rel(home, p)
				if err != nil {
					return nil
				}
				relSlash := filepath.ToSlash(relHome)
				relEntry, _ := filepath.Rel(rootAbs, p)
				relEntrySlash := filepath.ToSlash(relEntry)
				if relEntrySlash == "." {
					relEntrySlash = ""
				}

				if skipTransient(d.Name()) || (entry.SQLite && isSQLiteCompanion(d.Name())) || hasPrefix(relEntrySlash, skips) || skipCompanion[relSlash] {
					if d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if !opts.IncludeAuth && o.auth[relSlash] {
					if d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if seen[relSlash] {
					return nil
				}

				info, err := d.Info()
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("%s: %v", relSlash, err))
					return nil
				}
				base := planItem{
					owner: o,
					rel:   relSlash,
					name:  payloadPrefix + relSlash,
					mode:  info.Mode(),
					mod:   info.ModTime(),
				}

				switch {
				case d.IsDir():
					seen[relSlash] = true
					base.typ = tar.TypeDir
					add(o, base, false)
				case info.Mode()&os.ModeSymlink != 0:
					link, ok, warn := normalizeLink(home, p)
					if warn != "" {
						warnings = append(warnings, warn)
					}
					if !ok {
						return nil
					}
					seen[relSlash] = true
					base.typ = tar.TypeSymlink
					base.link = link
					add(o, base, true)
				case info.Mode().IsRegular():
					if entry.SQLite && isSQLiteFile(d.Name()) && sqliteBin != "" {
						snap, size, snapErr := snapshotSQLite(sqliteBin, p, tmpDir, relSlash == ".local/share/opencode/opencode.db" && !opts.IncludeAuth)
						if snapErr == nil {
							seen[relSlash] = true
							skipCompanion[relSlash+"-shm"] = true
							skipCompanion[relSlash+"-wal"] = true
							skipCompanion[relSlash+"-journal"] = true
							base.typ = tar.TypeReg
							base.src = snap
							base.size = size
							add(o, base, true)
							return nil
						}
						warnings = append(warnings, i18n.F("%s: sqlite snapshot failed (%v); copying raw bytes", "%s: snapshot sqlite falhou (%v); copiando bytes brutos", relSlash, snapErr))
					}
					seen[relSlash] = true
					base.typ = tar.TypeReg
					base.src = p
					base.size = info.Size()
					add(o, base, true)
				}
				return nil
			})
			if err != nil {
				return nil, nil, warnings, fmt.Errorf(i18n.T("backup: walk %s: %w", "backup: percorrer %s: %w"), entryPath, err)
			}
		}
	}
	return owners, items, warnings, nil
}

func cleanHomeRel(p string) string {
	p = strings.TrimSpace(filepath.ToSlash(p))
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "." {
		return ""
	}
	return p
}

func isSQLiteFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

func isSQLiteCompanion(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if strings.HasSuffix(lower, suffix) {
			return isSQLiteFile(strings.TrimSuffix(lower, suffix))
		}
	}
	return false
}

func skipTransient(name string) bool {
	return name == ".DS_Store" || strings.HasSuffix(name, ".lock") || strings.HasPrefix(name, "inuse.")
}

func hasPrefix(rel string, prefixes []string) bool {
	for _, pre := range prefixes {
		if rel == pre || strings.HasPrefix(rel, pre+"/") {
			return true
		}
	}
	return false
}

func normalizeLink(home, absLink string) (link string, ok bool, warning string) {
	target, err := os.Readlink(absLink)
	if err != nil {
		return "", false, i18n.F("%s: read symlink: %v", "%s: ler symlink: %v", absLink, err)
	}
	absTarget := target
	if !rootedLinkTarget(target) {
		absTarget = filepath.Join(filepath.Dir(absLink), target)
	}
	absTarget = filepath.Clean(absTarget)
	relHome, err := filepath.Rel(home, absTarget)
	if err != nil || relHome == ".." || strings.HasPrefix(relHome, ".."+string(os.PathSeparator)) || filepath.IsAbs(relHome) {
		rel, _ := filepath.Rel(home, absLink)
		return "", false, i18n.F("symlink skipped (points outside home): %s -> %s", "symlink ignorado (aponta para fora do home): %s -> %s", filepath.ToSlash(rel), target)
	}
	relTarget, err := filepath.Rel(filepath.Dir(absLink), absTarget)
	if err != nil {
		return "", false, i18n.F("%s: symlink: %v", "%s: symlink: %v", absLink, err)
	}
	return filepath.ToSlash(relTarget), true, ""
}

func rootedLinkTarget(target string) bool {
	if target == "" {
		return false
	}
	if os.IsPathSeparator(target[0]) || filepath.IsAbs(target) {
		return true
	}
	return os.PathSeparator == '\\' && hasWindowsVolumePrefix(target)
}

func snapshotSQLite(sqliteBin, src, tmpDir string, scrubAuth bool) (string, int64, error) {
	f, err := os.CreateTemp(tmpDir, "snap-*.db")
	if err != nil {
		return "", 0, err
	}
	dst := f.Name()
	if err := f.Close(); err != nil {
		return "", 0, fmt.Errorf(i18n.T("close sqlite snapshot placeholder: %w", "fechar arquivo temporário do snapshot SQLite: %w"), err)
	}
	if err := os.Remove(dst); err != nil {
		return "", 0, fmt.Errorf(i18n.T("remove sqlite snapshot placeholder: %w", "remover arquivo temporário do snapshot SQLite: %w"), err)
	}

	cmd := exec.Command(sqliteBin, src)
	cmd.Stdin = strings.NewReader(".timeout 5000\n.backup '" + strings.ReplaceAll(dst, "'", "''") + "'\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", 0, fmt.Errorf(".backup: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if scrubAuth {
		for _, table := range []string{"credential", "account", "env_secret"} {
			cmd := exec.Command(sqliteBin, dst, "DELETE FROM "+table+";")
			if out, err := cmd.CombinedOutput(); err != nil && !strings.Contains(string(out), "no such table") {
				return "", 0, errors.New(i18n.F("remove %s: %v: %s", "remover %s: %v: %s", table, err, strings.TrimSpace(string(out))))
			}
		}
		cmd := exec.Command(sqliteBin, dst, "VACUUM;")
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", 0, fmt.Errorf("vacuum: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	st, err := os.Stat(dst)
	if err != nil {
		return "", 0, err
	}
	return dst, st.Size(), nil
}
