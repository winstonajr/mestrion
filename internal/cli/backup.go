package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"filippo.io/age"
	"golang.org/x/term"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

func runBackup(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		output      = fs.String("o", "", i18n.T("output .tar.gz or .tar.gz.age file", "arquivo de saída .tar.gz ou .tar.gz.age"))
		agentsFlag  = fs.String("agents", strings.Join(agent.Names(), ","), i18n.T("comma-separated agents to include", "agentes a incluir, separados por vírgula"))
		listFile    = fs.String("list", "", i18n.T("inspect an archive without extracting it", "inspeciona um arquivo sem extraí-lo"))
		includeAuth = fs.Bool("include-auth", false, i18n.T("include login tokens and credentials (excluded by default)", "inclui tokens e credenciais de login (por padrão ficam de fora)"))
		encrypt     = fs.Bool("encrypt", false, i18n.T("encrypt the archive with an age passphrase", "criptografa o arquivo com uma senha age"))
		recipient   = fs.String("recipient", "", i18n.T("encrypt for an age public recipient (implies --encrypt)", "criptografa para um destinatário age público (implica --encrypt)"))
		force       = fs.Bool("force", false, i18n.T("overwrite the output file if it already exists", "sobrescreve o arquivo de saída se já existir"))
		jobs        = fs.Int("jobs", 1, i18n.T("number of concurrent file hash workers", "número de processos simultâneos para calcular hashes"))
		jsonOut     = fs.Bool("json", false, i18n.T("output JSON", "gera saída JSON"))
	)
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T(
			"Usage: ",
			"Uso: ",
		), commandName(), i18n.T(
			" backup [options]\n\nCreates an archive with the agents' configuration, skills, MCP setup and full session history.\nUse --list <archive> to inspect an existing archive without extracting it.\nUse --jobs to set concurrent hashing workers (default: 1).\n\nOptions:\n",
			" backup [opções]\n\nCria um arquivo com configurações, skills, MCPs e todo o histórico de sessões dos agentes.\nUse --list <arquivo> para inspecionar um arquivo existente sem extraí-lo.\nUse --jobs para definir processos simultâneos de cálculo de hash (padrão: 1).\n\nOpções:\n",
		))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf(i18n.T("unexpected argument: %q (use -o to choose the output file)", "argumento inesperado: %q (use -o para escolher o arquivo de saída)"), fs.Arg(0))
	}
	if *jobs < 1 {
		return errors.New(i18n.T("--jobs must be at least 1", "--jobs deve ser pelo menos 1"))
	}
	if *listFile != "" {
		return listBackup(*listFile, stdout)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	customProfiles, err := agent.LoadCustomProfiles(home)
	if err != nil {
		return err
	}
	profiles, err := resolveProfiles(*agentsFlag, customProfiles)
	if err != nil {
		return err
	}
	if *includeAuth {
		if *encrypt || *recipient != "" {
			if _, err := fmt.Fprintln(stderr, i18n.T(
				"WARNING: --include-auth adds login credentials to this encrypted backup. Protect the passphrase or identity carefully.",
				"AVISO: --include-auth adiciona credenciais de login a este backup criptografado. Proteja a senha ou identidade com cuidado.",
			)); err != nil {
				return fmt.Errorf(i18n.T("write authentication warning: %w", "gravar aviso de autenticação: %w"), err)
			}
		} else {
			if _, err := fmt.Fprintln(stderr, i18n.T(
				"WARNING: --include-auth adds login credentials to the archive. Keep it private and consider --encrypt.",
				"AVISO: --include-auth adiciona credenciais de login ao arquivo. Mantenha-o privado e considere usar --encrypt.",
			)); err != nil {
				return fmt.Errorf(i18n.T("write authentication warning: %w", "gravar aviso de autenticação: %w"), err)
			}
		}
	}
	encrypted := *encrypt || *recipient != ""
	out := *output
	if out == "" {
		extension := ".tar.gz"
		if encrypted {
			extension += ".age"
		}
		out = "mestrion-backup-" + time.Now().Format("20060102-150405") + extension
	}
	if out != "-" && !*force {
		if _, err := os.Stat(out); err == nil {
			return fmt.Errorf(i18n.T("file %q already exists (use --force to overwrite)", "arquivo %q já existe (use --force para sobrescrever)"), out)
		}
	}
	progress, err := terminalProgress(stderr)
	if err != nil {
		return err
	}

	var recipients []age.Recipient
	if *recipient != "" {
		parsed, err := parseAgeRecipient(*recipient)
		if err != nil {
			return fmt.Errorf(i18n.T("invalid age recipient: %w", "destinatário age inválido: %w"), err)
		}
		recipients = append(recipients, parsed)
	} else if *encrypt {
		passphrase, err := readAgePassphrase(stderr, true)
		if err != nil {
			return err
		}
		parsed, err := age.NewScryptRecipient(passphrase)
		if err != nil {
			return fmt.Errorf(i18n.T("create age passphrase recipient: %w", "criar destinatário com senha age: %w"), err)
		}
		recipients = append(recipients, parsed)
	}
	res, err := backup.Create(backup.Options{
		Home:          home,
		Agents:        profiles,
		IncludeShared: true,
		IncludeAuth:   *includeAuth,
		Recipients:    recipients,
		Output:        out,
		Writer:        stdout,
		Force:         *force,
		Jobs:          *jobs,
		Progress:      progress,
	})
	const maxWarnings = 10
	var warningErr error
	for i, w := range res.Warnings {
		if i == maxWarnings {
			if _, err := fmt.Fprintln(stderr, i18n.F("warning: ... and %d more warning(s)", "aviso: ... e mais %d aviso(s)", len(res.Warnings)-maxWarnings)); err != nil {
				warningErr = fmt.Errorf(i18n.T("write backup warnings: %w", "gravar avisos do backup: %w"), err)
			}
			break
		}
		if _, err := fmt.Fprintln(stderr, i18n.T("warning:", "aviso:"), w); err != nil {
			warningErr = errors.Join(warningErr, fmt.Errorf(i18n.T("write backup warnings: %w", "gravar avisos do backup: %w"), err))
			break
		}
	}
	if err != nil {
		return errors.Join(err, warningErr)
	}
	if warningErr != nil {
		return warningErr
	}

	summaryOut := stdout
	if out == "-" {
		summaryOut = stderr
	}
	if *jsonOut {
		return writeJSON(summaryOut, map[string]any{
			"path":         res.Path,
			"size":         res.Size,
			"files":        res.Manifest.Files,
			"bytes":        res.Manifest.Bytes,
			"encrypted":    res.Manifest.Encrypted,
			"include_auth": *includeAuth,
			"warnings":     len(res.Warnings),
			"agents":       res.Manifest.Agents,
		})
	}
	if out == "-" {
		if _, err := fmt.Fprintln(summaryOut, i18n.T("Archive streamed to stdout.", "Arquivo transmitido para stdout.")); err != nil {
			return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
		}
	}
	if _, err := fmt.Fprintln(summaryOut, i18n.F("Backup created: %s (%s)", "Backup criado: %s (%s)", res.Path, humanBytes(res.Size))); err != nil {
		return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
	}
	if res.Manifest.Encrypted {
		if _, err := fmt.Fprintln(summaryOut, i18n.T("Archive encrypted with age.", "Arquivo criptografado com age.")); err != nil {
			return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
		}
	}
	for _, a := range res.Manifest.Agents {
		if _, err := fmt.Fprintf(summaryOut, "  %-14s %s, %s\n", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"),
			humanBytes(a.Bytes)); err != nil {
			return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
		}
	}
	if _, err := fmt.Fprintln(summaryOut, i18n.F("Summary: %d files, %s of source data, %d warning(s).",
		"Resumo: %d arquivos, %s de dados de origem, %d aviso(s).",
		res.Manifest.Files, humanBytes(res.Manifest.Bytes), len(res.Warnings))); err != nil {
		return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
	}
	if !*includeAuth {
		if _, err := fmt.Fprintln(summaryOut, i18n.T(
			"Credentials and tokens were not included; log in again on the destination or use --include-auth.",
			"Credenciais e tokens não foram incluídos; faça login de novo no destino ou use --include-auth.",
		)); err != nil {
			return fmt.Errorf(i18n.T("write backup result: %w", "gravar resultado do backup: %w"), err)
		}
	}
	return nil
}

func listBackup(file string, stdout io.Writer) error {
	manifest, entries, err := backup.Inspect(file)
	if err != nil {
		return err
	}
	auth := i18n.T("excluded", "excluída")
	if manifest.IncludeAuth {
		auth = i18n.T("included", "incluída")
	}
	if _, err := fmt.Fprintln(stdout, i18n.F("Archive: %s", "Arquivo: %s", file)); err != nil {
		return fmt.Errorf(i18n.T("write archive listing: %w", "gravar listagem do arquivo: %w"), err)
	}
	if err := writeOutputLine(stdout, i18n.F("Format: %s; created: %s; authentication: %s",
		"Formato: %s; criado em: %s; autenticação: %s",
		manifest.Format, manifest.CreatedAt.Format(time.RFC3339), auth)); err != nil {
		return err
	}
	for _, a := range manifest.Agents {
		if err := writeOutputLine(stdout, fmt.Sprintf("  %-12s %s, %s", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"), humanBytes(a.Bytes))); err != nil {
			return err
		}
	}
	if err := writeOutputLine(stdout, i18n.T("Entries:", "Entradas:")); err != nil {
		return err
	}
	for _, entry := range entries {
		typeName := entry.Type
		switch entry.Type {
		case "file":
			typeName = i18n.T("file", "arquivo")
		case "directory":
			typeName = i18n.T("directory", "diretório")
		case "symlink":
			typeName = i18n.T("symlink", "symlink")
		}
		line := fmt.Sprintf("  %-10s %s", typeName, entry.Path)
		if entry.Type == "file" {
			line += " " + humanBytes(entry.Size)
		}
		if entry.Type == "symlink" {
			line += " -> " + entry.LinkTarget
		}
		if err := writeOutputLine(stdout, line); err != nil {
			return err
		}
	}
	return nil
}

func parseAgeRecipient(value string) (age.Recipient, error) {
	if strings.HasPrefix(value, "age1pq1") {
		return age.ParseHybridRecipient(value)
	}

	// Preserve existing X25519 recipient keys used by earlier Mestrion versions.
	return age.ParseX25519Recipient(value) //nolint:staticcheck // Required for legacy age key compatibility.
}

func runRestore(args []string, stdout, stderr io.Writer) error {
	return runRestoreWithInput(args, os.Stdin, stdout, stderr)
}

func runRestoreWithInput(args []string, input io.Reader, stdout, stderr io.Writer) (retErr error) {
	fs := flag.NewFlagSet(commandName()+" restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		dest       = fs.String("dest", "", i18n.T("destination directory (default: user home)", "diretório de destino (padrão: home do usuário)"))
		force      = fs.Bool("force", false, i18n.T("overwrite files that already exist at the destination", "sobrescreve arquivos que já existem no destino"))
		merge      = fs.String("merge", "", i18n.T("merge existing paths: keep-existing, keep-newer or prefer-archive", "mescla caminhos existentes: keep-existing, keep-newer ou prefer-archive"))
		backupOld  = fs.Bool("backup-existing", false, i18n.T("move overwritten paths into ~/.mestrion/restore-backups/<timestamp>", "move caminhos sobrescritos para ~/.mestrion/restore-backups/<timestamp>"))
		dryRun     = fs.Bool("dry-run", false, i18n.T("only show what would be restored, without writing", "só mostra o que seria restaurado, sem gravar nada"))
		identity   = fs.String("identity", "", i18n.T("age identity file for decrypting recipient-encrypted backups", "arquivo de identidade age para descriptografar backups com destinatário"))
		agentsFlag = fs.String("agents", "all", i18n.T("comma-separated agents to restore (default: all)", "agentes a restaurar, separados por vírgula (padrão: todos)"))
		jsonOut    = fs.Bool("json", false, i18n.T("output JSON", "gera saída JSON"))
	)
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(" restore [options] <file.tar.gz[.age]>\n\nRestores configuration, skills and session history from a backup. Use --agents to select profiles; shared skills are included with a selection. Existing paths conflict unless --force or --merge is set; --merge chooses keep-existing, keep-newer or prefer-archive. --backup-existing moves overwritten paths into ~/.mestrion/restore-backups/<timestamp>. Encrypted age backups prompt for a passphrase; use --identity for recipient-encrypted backups.\n\nOptions:\n", " restore [opções] <arquivo.tar.gz[.age]>\n\nRestaura configurações, skills e históricos de sessão de um backup. Use --agents para escolher perfis; skills compartilhadas são incluídas junto com a seleção. Caminhos existentes geram conflito a menos que --force ou --merge seja usado; --merge escolhe keep-existing, keep-newer ou prefer-archive. --backup-existing move caminhos sobrescritos para ~/.mestrion/restore-backups/<timestamp>. Backups age criptografados pedem uma senha; use --identity para backups criptografados para destinatário.\n\nOpções:\n"))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.Join(errors.New(i18n.T("provide the backup file", "informe o arquivo de backup")), usageErr)
	}
	archive := fs.Arg(0)
	displayArchive := archive
	if archive == "-" {
		spooled, cleanup, err := spoolArchiveInput(input)
		if err != nil {
			return err
		}
		archive = spooled
		displayArchive = i18n.T("stdin", "stdin")
		defer func() {
			if err := cleanup(); err != nil {
				retErr = errors.Join(retErr, err)
			}
		}()
	}

	profiles, includeShared, err := resolveRestoreSelection(*agentsFlag)
	if err != nil {
		return err
	}

	home := *dest
	if home == "" {
		home, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
		}
	}
	progress, err := terminalProgress(stderr)
	if err != nil {
		return err
	}

	identities, err := loadArchiveIdentities(archive, *identity, stderr)
	if err != nil {
		return err
	}

	res, err := backup.Restore(backup.RestoreOptions{
		Archive:        archive,
		Home:           home,
		Agents:         profiles,
		IncludeShared:  includeShared,
		Force:          *force,
		Merge:          *merge,
		BackupExisting: *backupOld,
		DryRun:         *dryRun,
		Identities:     identities,
		Progress:       progress,
	})
	var conflictOutputErr error
	if len(res.Conflicts) > 0 {
		for i, c := range res.Conflicts {
			if i == 8 {
				if err := writeOutputLine(stderr, i18n.F("  ... and %d more conflict(s)", "  ... e mais %d conflito(s)", len(res.Conflicts)-i)); err != nil {
					conflictOutputErr = err
				}
				break
			}
			if err := writeOutputLine(stderr, i18n.T("  conflict:", "  conflito:"), c); err != nil {
				conflictOutputErr = err
				break
			}
		}
	}
	if err != nil {
		return errors.Join(err, conflictOutputErr)
	}
	if conflictOutputErr != nil {
		return conflictOutputErr
	}
	if *jsonOut {
		return writeJSON(stdout, map[string]any{
			"archive":   displayArchive,
			"dest":      home,
			"dry_run":   *dryRun,
			"files":     res.Files,
			"symlinks":  res.Symlinks,
			"bytes":     res.Bytes,
			"conflicts": len(res.Conflicts),
			"agents":    res.Manifest.Agents,
		})
	}

	if *dryRun {
		if err := writeOutputLine(stdout, i18n.F("Dry run: %s would restore %d files and %d symlinks (%s) into %s",
			"Simulação: %s restauraria %d arquivos e %d symlinks (%s) em %s",
			displayArchive, res.Files, res.Symlinks, humanBytes(res.Bytes), home)); err != nil {
			return err
		}
	} else {
		if err := writeOutputLine(stdout, i18n.F("Backup restored into %s: %d files and %d symlinks (%s)",
			"Backup restaurado em %s: %d arquivos e %d symlinks (%s)",
			home, res.Files, res.Symlinks, humanBytes(res.Bytes))); err != nil {
			return err
		}
	}
	for _, a := range res.Manifest.Agents {
		if err := writeOutputLine(stdout, fmt.Sprintf("  %-14s %s, %s", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"),
			humanBytes(a.Bytes))); err != nil {
			return err
		}
	}
	if err := writeOutputLine(stdout, i18n.F("Summary: %d files, %d symlinks, %s; %d conflict(s).",
		"Resumo: %d arquivos, %d symlinks, %s; %d conflito(s).",
		res.Files, res.Symlinks, humanBytes(res.Bytes), len(res.Conflicts))); err != nil {
		return err
	}
	if err := writeRestorePathGroups(stdout, res, *dryRun); err != nil {
		return err
	}
	if !res.Manifest.IncludeAuth {
		if err := writeOutputLine(stdout, i18n.T(
			"This backup did not include credentials; if an agent asks you to log in, authenticate again.",
			"Este backup não tinha credenciais; se algum agente pedir login, autentique-se novamente.",
		)); err != nil {
			return err
		}
	}
	return nil
}

func spoolArchiveInput(input io.Reader) (path string, cleanup func() error, retErr error) {
	file, err := os.CreateTemp("", "mestrion-restore-*")
	if err != nil {
		return "", nil, fmt.Errorf(i18n.T("restore: create temporary archive: %w", "restore: criar arquivo temporário: %w"), err)
	}
	path = file.Name()
	closed := false
	defer func() {
		if retErr != nil {
			if !closed {
				if err := file.Close(); err != nil {
					retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close temporary archive: %w", "restore: fechar arquivo temporário: %w"), err))
				}
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: remove temporary archive: %w", "restore: remover arquivo temporário: %w"), err))
			}
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return "", nil, fmt.Errorf(i18n.T("restore: secure temporary archive: %w", "restore: proteger arquivo temporário: %w"), err)
	}
	if _, err := io.Copy(file, input); err != nil {
		return "", nil, fmt.Errorf(i18n.T("restore: read archive from stdin: %w", "restore: ler arquivo da entrada padrão: %w"), err)
	}
	if err := file.Close(); err != nil {
		closed = true
		return "", nil, fmt.Errorf(i18n.T("restore: close temporary archive: %w", "restore: fechar arquivo temporário: %w"), err)
	}
	closed = true
	return path, func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf(i18n.T("restore: remove temporary archive: %w", "restore: remover arquivo temporário: %w"), err)
		}
		return nil
	}, nil
}

func writeRestorePathGroups(stdout io.Writer, res backup.RestoreResult, dryRun bool) error {
	groups := []struct {
		paths []string
		label string
	}{
		{res.Kept, i18n.T("kept", "mantido")},
		{res.Replaced, i18n.T("replaced", "substituído")},
		{res.BackedUp, i18n.T("backed up", "salvo em backup")},
	}
	if dryRun {
		for i := range groups {
			groups[i].label = i18n.T("would keep", "manteria")
		}
		groups[1].label = i18n.T("would replace", "substituiria")
		groups[2].label = i18n.T("would back up", "salvaria em backup")
	}
	const maxPaths = 8
	for _, group := range groups {
		for i, item := range group.paths {
			if i == maxPaths {
				if err := writeOutputLine(stdout, i18n.F("  ... and %d more %s path(s)", "  ... e mais %d caminho(s) %s", len(group.paths)-i, group.label)); err != nil {
					return err
				}
				break
			}
			if err := writeOutputLine(stdout, fmt.Sprintf("  %s: %s", group.label, item)); err != nil {
				return err
			}
		}
	}
	if res.BackupDir != "" {
		if err := writeOutputLine(stdout, i18n.F("Existing paths backed up to %s", "Caminhos existentes salvos em backup em %s", res.BackupDir)); err != nil {
			return err
		}
	}
	if len(res.Kept)+len(res.Replaced)+len(res.BackedUp) > 0 {
		if err := writeOutputLine(stdout, i18n.F("Merge summary: %d kept, %d replaced, %d backed up.",
			"Resumo da mesclagem: %d mantido(s), %d substituído(s), %d salvo(s) em backup.",
			len(res.Kept), len(res.Replaced), len(res.BackedUp))); err != nil {
			return err
		}
	}
	return nil
}

func runVerify(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	identity := fs.String("identity", "", i18n.T("age identity file for decrypting recipient-encrypted backups", "arquivo de identidade age para descriptografar backups com destinatário"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" verify [options] <file.tar.gz[.age]>\n\nChecks archive structure, per-file SHA-256 hashes and manifest totals without extracting.\n\nOptions:\n",
			" verify [opções] <arquivo.tar.gz[.age]>\n\nVerifica a estrutura do arquivo, os hashes SHA-256 por arquivo e os totais do manifesto sem extrair.\n\nOpções:\n",
		))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.Join(errors.New(i18n.T("provide the backup file", "informe o arquivo de backup")), usageErr)
	}
	archive := fs.Arg(0)
	identities, err := loadArchiveIdentities(archive, *identity, stderr)
	if err != nil {
		return err
	}
	res, err := backup.Verify(archive, identities)
	if err != nil {
		return err
	}
	return writeOutputLine(stdout, i18n.F(
		"OK: %s verified: %d files, %d symlinks, %d directories (%s)",
		"OK: %s verificado: %d arquivos, %d symlinks, %d diretórios (%s)",
		archive, res.Files, res.Symlinks, res.Dirs, humanBytes(res.Bytes)))
}

func loadArchiveIdentities(archive, identityFile string, stderr io.Writer) ([]age.Identity, error) {
	encrypted, err := backup.IsEncrypted(archive)
	if err != nil {
		return nil, err
	}
	if !encrypted {
		return nil, nil
	}
	if identityFile != "" {
		data, err := os.ReadFile(identityFile)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("read age identity: %w", "ler identidade age: %w"), err)
		}
		identities, err := age.ParseIdentities(strings.NewReader(string(data)))
		if err != nil {
			return nil, fmt.Errorf(i18n.T("parse age identity: %w", "interpretar identidade age: %w"), err)
		}
		if len(identities) == 0 {
			return nil, errors.New(i18n.T("age identity file contains no usable identities", "o arquivo de identidade age não contém identidades válidas"))
		}
		return identities, nil
	}
	passphrase, err := readAgePassphrase(stderr, false)
	if err != nil {
		return nil, err
	}
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("create age passphrase identity: %w", "criar identidade de senha age: %w"), err)
	}
	return []age.Identity{identity}, nil
}

func readAgePassphrase(stderr io.Writer, confirm bool) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New(i18n.T(
			"age passphrase prompt requires a terminal; use --recipient when creating the backup or --identity when restoring.",
			"o prompt de senha age exige um terminal; use --recipient ao criar o backup ou --identity ao restaurar.",
		))
	}
	if _, err := fmt.Fprint(stderr, i18n.T("Age passphrase: ", "Senha age: ")); err != nil {
		return "", fmt.Errorf(i18n.T("write passphrase prompt: %w", "gravar prompt da senha: %w"), err)
	}
	first, readErr := term.ReadPassword(int(os.Stdin.Fd()))
	_, newlineErr := fmt.Fprintln(stderr)
	if readErr != nil {
		readErr = fmt.Errorf(i18n.T("read age passphrase: %w", "ler senha age: %w"), readErr)
	}
	if newlineErr != nil {
		newlineErr = fmt.Errorf(i18n.T("write passphrase prompt: %w", "gravar prompt da senha: %w"), newlineErr)
	}
	if err := errors.Join(readErr, newlineErr); err != nil {
		return "", err
	}
	defer clear(first)
	if len(first) == 0 {
		return "", errors.New(i18n.T("age passphrase cannot be empty", "a senha age não pode ficar vazia"))
	}
	if !confirm {
		return string(first), nil
	}
	if _, err := fmt.Fprint(stderr, i18n.T("Confirm age passphrase: ", "Confirme a senha age: ")); err != nil {
		return "", fmt.Errorf(i18n.T("write passphrase confirmation prompt: %w", "gravar prompt de confirmação da senha: %w"), err)
	}
	second, readErr := term.ReadPassword(int(os.Stdin.Fd()))
	_, newlineErr = fmt.Fprintln(stderr)
	if readErr != nil {
		readErr = fmt.Errorf(i18n.T("read age passphrase confirmation: %w", "ler confirmação da senha age: %w"), readErr)
	}
	if newlineErr != nil {
		newlineErr = fmt.Errorf(i18n.T("write passphrase confirmation prompt: %w", "gravar prompt de confirmação da senha: %w"), newlineErr)
	}
	if err := errors.Join(readErr, newlineErr); err != nil {
		return "", err
	}
	defer clear(second)
	if string(first) != string(second) {
		return "", errors.New(i18n.T("age passphrases do not match", "as senhas age não correspondem"))
	}
	return string(first), nil
}

func resolveProfiles(csv string, custom []agent.Profile) ([]agent.Profile, error) {
	var out []agent.Profile
	seen := map[string]bool{}
	for _, raw := range strings.Split(csv, ",") {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "all") || strings.EqualFold(id, "todos") {
			for _, p := range agent.AllWith(custom) {
				if p.Custom && len(p.BackupEntries) == 0 && len(p.AuthPaths) == 0 {
					continue
				}
				if !seen[p.ID] {
					seen[p.ID] = true
					out = append(out, p)
				}
			}
			continue
		}
		p, ok := agent.LookupWith(id, custom)
		if !ok {
			return nil, fmt.Errorf(i18n.T("unknown agent %q (available: %s)", "agente %q desconhecido (disponíveis: %s)"), id, agent.SummaryWith(custom))
		}
		if p.Custom && len(p.BackupEntries) == 0 && len(p.AuthPaths) == 0 {
			return nil, fmt.Errorf(i18n.T("custom agent %q has no backup paths configured in agents.yaml", "agente personalizado %q não tem caminhos de backup configurados em agents.yaml"), p.ID)
		}
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New(i18n.T("no agents selected", "nenhum agente selecionado"))
	}
	return out, nil
}

func resolveRestoreSelection(csv string) ([]agent.Profile, bool, error) {
	parts := strings.Split(csv, ",")
	if len(parts) == 1 && (strings.EqualFold(strings.TrimSpace(parts[0]), "all") || strings.EqualFold(strings.TrimSpace(parts[0]), "todos")) {
		return nil, false, nil
	}

	var profiles []agent.Profile
	seen := map[string]bool{}
	for _, raw := range parts {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "all") || strings.EqualFold(id, "todos") {
			return nil, false, errors.New(i18n.T(
				"restore: 'all' cannot be combined with individual agents",
				"restore: 'todos' não pode ser combinado com agentes individuais",
			))
		}
		profile, ok := agent.Lookup(id)
		if !ok {
			return nil, false, fmt.Errorf(i18n.T(
				"unknown agent %q (available: %s)",
				"agente %q desconhecido (disponíveis: %s)",
			), id, agent.Summary())
		}
		if !seen[profile.ID] {
			seen[profile.ID] = true
			profiles = append(profiles, profile)
		}
	}
	if len(profiles) == 0 {
		return nil, false, errors.New(i18n.T("no agents selected", "nenhum agente selecionado"))
	}
	return profiles, true, nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func terminalProgress(out io.Writer) (func(done, total int) error, error) {
	file, ok := out.(*os.File)
	if !ok {
		return nil, nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("inspect progress output: %w", "verificar saída de progresso: %w"), err)
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return nil, nil
	}
	started := time.Now()
	return func(done, total int) error {
		if total <= 0 {
			return nil
		}
		const width = 24
		filled := done * width / total
		bar := strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
		suffix := ""
		if elapsed := time.Since(started); elapsed > 0 {
			rate := float64(done) / elapsed.Seconds()
			remaining := time.Duration(float64(total-done) / rate * float64(time.Second))
			suffix = fmt.Sprintf(" %.1f %s ETA %s", rate, i18n.T("files/s", "arquivos/s"), remaining.Round(time.Second))
		}
		if _, err := fmt.Fprintf(file, "\r%s [%s] %d/%d%s",
			i18n.T("Progress", "Progresso"), bar, done, total, suffix); err != nil {
			return err
		}
		if done == total {
			_, err := fmt.Fprintln(file)
			return err
		}
		return nil
	}, nil
}
