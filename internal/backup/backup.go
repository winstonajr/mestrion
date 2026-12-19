// Package backup creates and restores portable archives with the state of
// every supported coding agent: configuration, skills, MCP setup and session
// history.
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
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/version"
)

const (
	// ManifestName is the archive entry holding the backup metadata.
	ManifestName = "mestrion-backup.json"
	// Format identifies the archive layout version.
	Format = "mestrion-backup/v1"

	payloadPrefix = "files/"
)

// Options configures a backup.
type Options struct {
	Home          string
	Agents        []agent.Profile
	IncludeShared bool
	IncludeAuth   bool
	Recipients    []age.Recipient
	Output        string
	Force         bool
	Progress      func(done, total int) error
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
func Create(opts Options) (Result, error) {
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
	defer os.RemoveAll(tmpDir)

	owners, items, warnings, err := buildPlan(home, opts, tmpDir)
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
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: manifest: %w", "backup: manifesto: %w"), err)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if opts.Force {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(opts.Output, flags, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: create %s: %w", "backup: criar %s: %w"), opts.Output, err)
	}
	_ = f.Chmod(0o600)
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(opts.Output)
		}
	}()

	var archiveWriter io.Writer = f
	var encryptedWriter io.WriteCloser
	encryptedClosed := false
	defer func() {
		if encryptedWriter != nil && !encryptedClosed {
			_ = encryptedWriter.Close()
		}
	}()
	if len(opts.Recipients) > 0 {
		encryptedWriter, err = age.Encrypt(f, opts.Recipients...)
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
			src.Close()
			if copyErr != nil {
				return Result{}, fmt.Errorf(i18n.T("backup: read %s (%d/%d bytes): %w", "backup: ler %s (%d/%d bytes): %w"), it.rel, n, it.size, copyErr)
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
		if err := encryptedWriter.Close(); err != nil {
			return Result{}, fmt.Errorf(i18n.T("backup: close age encryption: %w", "backup: fechar criptografia age: %w"), err)
		}
		encryptedClosed = true
	}
	if err := f.Close(); err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: close file: %w", "backup: fechar arquivo: %w"), err)
	}
	ok = true

	st, err := os.Stat(opts.Output)
	if err != nil {
		return Result{}, fmt.Errorf(i18n.T("backup: final file: %w", "backup: arquivo final: %w"), err)
	}
	return Result{Path: opts.Output, Size: st.Size(), Manifest: manifest, Warnings: warnings}, nil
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

				if skipTransient(d.Name()) || hasPrefix(relEntrySlash, skips) || skipCompanion[relSlash] {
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
	if !filepath.IsAbs(absTarget) {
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

func snapshotSQLite(sqliteBin, src, tmpDir string, scrubAuth bool) (string, int64, error) {
	f, err := os.CreateTemp(tmpDir, "snap-*.db")
	if err != nil {
		return "", 0, err
	}
	dst := f.Name()
	f.Close()
	os.Remove(dst)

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
