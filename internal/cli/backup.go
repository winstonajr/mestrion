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
	)
	fs.Usage = func() {
		fmt.Fprint(stderr, i18n.T(
			"Usage: ",
			"Uso: ",
		), commandName(), i18n.T(
			" backup [options]\n\nCreates an archive with the agents' configuration, skills, MCP setup and full session history.\nUse --list <archive> to inspect an existing archive without extracting it.\n\nOptions:\n",
			" backup [opções]\n\nCria um arquivo com configurações, skills, MCPs e todo o histórico de sessões dos agentes.\nUse --list <arquivo> para inspecionar um arquivo existente sem extraí-lo.\n\nOpções:\n",
		))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf(i18n.T("unexpected argument: %q (use -o to choose the output file)", "argumento inesperado: %q (use -o para escolher o arquivo de saída)"), fs.Arg(0))
	}
	if *listFile != "" {
		return listBackup(*listFile, stdout)
	}

	profiles, err := resolveProfiles(*agentsFlag)
	if err != nil {
		return err
	}
	if *includeAuth {
		if *encrypt || *recipient != "" {
			fmt.Fprintln(stderr, i18n.T(
				"WARNING: --include-auth adds login credentials to this encrypted backup. Protect the passphrase or identity carefully.",
				"AVISO: --include-auth adiciona credenciais de login a este backup criptografado. Proteja a senha ou identidade com cuidado.",
			))
		} else {
			fmt.Fprintln(stderr, i18n.T(
				"WARNING: --include-auth adds login credentials to the archive. Keep it private and consider --encrypt.",
				"AVISO: --include-auth adiciona credenciais de login ao arquivo. Mantenha-o privado e considere usar --encrypt.",
			))
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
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
	if !*force {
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
		parsed, err := age.ParseX25519Recipient(*recipient)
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
		Force:         *force,
		Progress:      progress,
	})
	const maxWarnings = 10
	for i, w := range res.Warnings {
		if i == maxWarnings {
			fmt.Fprintln(stderr, i18n.F("warning: ... and %d more warning(s)", "aviso: ... e mais %d aviso(s)", len(res.Warnings)-maxWarnings))
			break
		}
		fmt.Fprintln(stderr, i18n.T("warning:", "aviso:"), w)
	}
	if err != nil {
		return err
	}

	fmt.Fprintln(stdout, i18n.F("Backup created: %s (%s)", "Backup criado: %s (%s)", res.Path, humanBytes(res.Size)))
	if res.Manifest.Encrypted {
		fmt.Fprintln(stdout, i18n.T("Archive encrypted with age.", "Arquivo criptografado com age."))
	}
	for _, a := range res.Manifest.Agents {
		fmt.Fprintln(stdout, fmt.Sprintf("  %-14s %s, %s", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"),
			humanBytes(a.Bytes)))
	}
	fmt.Fprintln(stdout, i18n.F("Summary: %d files, %s of source data, %d warning(s).",
		"Resumo: %d arquivos, %s de dados de origem, %d aviso(s).",
		res.Manifest.Files, humanBytes(res.Manifest.Bytes), len(res.Warnings)))
	if !*includeAuth {
		fmt.Fprintln(stdout, i18n.T(
			"Credentials and tokens were not included; log in again on the destination or use --include-auth.",
			"Credenciais e tokens não foram incluídos; faça login de novo no destino ou use --include-auth.",
		))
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
	fmt.Fprintln(stdout, i18n.F("Archive: %s", "Arquivo: %s", file))
	fmt.Fprintln(stdout, i18n.F("Format: %s; created: %s; authentication: %s",
		"Formato: %s; criado em: %s; autenticação: %s",
		manifest.Format, manifest.CreatedAt.Format(time.RFC3339), auth))
	for _, a := range manifest.Agents {
		fmt.Fprintln(stdout, fmt.Sprintf("  %-12s %s, %s", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"), humanBytes(a.Bytes)))
	}
	fmt.Fprintln(stdout, i18n.T("Entries:", "Entradas:"))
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
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func runRestore(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		dest     = fs.String("dest", "", i18n.T("destination directory (default: user home)", "diretório de destino (padrão: home do usuário)"))
		force    = fs.Bool("force", false, i18n.T("overwrite files that already exist at the destination", "sobrescreve arquivos que já existem no destino"))
		dryRun   = fs.Bool("dry-run", false, i18n.T("only show what would be restored, without writing", "só mostra o que seria restaurado, sem gravar nada"))
		identity = fs.String("identity", "", i18n.T("age identity file for decrypting recipient-encrypted backups", "arquivo de identidade age para descriptografar backups com destinatário"))
	)
	fs.Usage = func() {
		fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(" restore [options] <file.tar.gz[.age]>\n\nRestores configuration, skills and session history from a backup. Encrypted age backups prompt for a passphrase; use --identity for recipient-encrypted backups.\n\nOptions:\n", " restore [opções] <arquivo.tar.gz[.age]>\n\nRestaura configurações, skills e históricos de sessão de um backup. Backups age criptografados pedem uma senha; use --identity para backups criptografados para destinatário.\n\nOpções:\n"))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New(i18n.T("provide the backup file", "informe o arquivo de backup"))
	}
	archive := fs.Arg(0)

	home := *dest
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
		}
	}
	progress, err := terminalProgress(stderr)
	if err != nil {
		return err
	}

	encrypted, err := backup.IsEncrypted(archive)
	if err != nil {
		return err
	}
	var identities []age.Identity
	if encrypted {
		if *identity != "" {
			data, err := os.ReadFile(*identity)
			if err != nil {
				return fmt.Errorf(i18n.T("read age identity: %w", "ler identidade age: %w"), err)
			}
			identities, err = age.ParseIdentities(strings.NewReader(string(data)))
			if err != nil {
				return fmt.Errorf(i18n.T("parse age identity: %w", "interpretar identidade age: %w"), err)
			}
			if len(identities) == 0 {
				return errors.New(i18n.T("age identity file contains no usable identities", "o arquivo de identidade age não contém identidades válidas"))
			}
		} else {
			passphrase, err := readAgePassphrase(stderr, false)
			if err != nil {
				return err
			}
			identity, err := age.NewScryptIdentity(passphrase)
			if err != nil {
				return fmt.Errorf(i18n.T("create age passphrase identity: %w", "criar identidade de senha age: %w"), err)
			}
			identities = append(identities, identity)
		}
	}

	res, err := backup.Restore(backup.RestoreOptions{
		Archive:    archive,
		Home:       home,
		Force:      *force,
		DryRun:     *dryRun,
		Identities: identities,
		Progress:   progress,
	})
	if len(res.Conflicts) > 0 {
		for i, c := range res.Conflicts {
			if i == 8 {
				fmt.Fprintln(stderr, i18n.F("  ... and %d more conflict(s)", "  ... e mais %d conflito(s)", len(res.Conflicts)-i))
				break
			}
			fmt.Fprintln(stderr, i18n.T("  conflict:", "  conflito:"), c)
		}
	}
	if err != nil {
		return err
	}

	if *dryRun {
		fmt.Fprintln(stdout, i18n.F("Dry run: %s would restore %d files and %d symlinks (%s) into %s",
			"Simulação: %s restauraria %d arquivos e %d symlinks (%s) em %s",
			archive, res.Files, res.Symlinks, humanBytes(res.Bytes), home))
	} else {
		fmt.Fprintln(stdout, i18n.F("Backup restored into %s: %d files and %d symlinks (%s)",
			"Backup restaurado em %s: %d arquivos e %d symlinks (%s)",
			home, res.Files, res.Symlinks, humanBytes(res.Bytes)))
	}
	for _, a := range res.Manifest.Agents {
		fmt.Fprintln(stdout, fmt.Sprintf("  %-14s %s, %s", a.ID,
			i18n.N(a.Files, "%d file", "%d files", "%d arquivo", "%d arquivos"),
			humanBytes(a.Bytes)))
	}
	fmt.Fprintln(stdout, i18n.F("Summary: %d files, %d symlinks, %s; %d conflict(s).",
		"Resumo: %d arquivos, %d symlinks, %s; %d conflito(s).",
		res.Files, res.Symlinks, humanBytes(res.Bytes), len(res.Conflicts)))
	if !res.Manifest.IncludeAuth {
		fmt.Fprintln(stdout, i18n.T(
			"This backup did not include credentials; if an agent asks you to log in, authenticate again.",
			"Este backup não tinha credenciais; se algum agente pedir login, autentique-se novamente.",
		))
	}
	return nil
}

func readAgePassphrase(stderr io.Writer, confirm bool) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New(i18n.T(
			"age passphrase prompt requires a terminal; use --recipient when creating the backup or --identity when restoring.",
			"o prompt de senha age exige um terminal; use --recipient ao criar o backup ou --identity ao restaurar.",
		))
	}
	fmt.Fprint(stderr, i18n.T("Age passphrase: ", "Senha age: "))
	first, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf(i18n.T("read age passphrase: %w", "ler senha age: %w"), err)
	}
	defer clear(first)
	if len(first) == 0 {
		return "", errors.New(i18n.T("age passphrase cannot be empty", "a senha age não pode ficar vazia"))
	}
	if !confirm {
		return string(first), nil
	}
	fmt.Fprint(stderr, i18n.T("Confirm age passphrase: ", "Confirme a senha age: "))
	second, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf(i18n.T("read age passphrase confirmation: %w", "ler confirmação da senha age: %w"), err)
	}
	defer clear(second)
	if string(first) != string(second) {
		return "", errors.New(i18n.T("age passphrases do not match", "as senhas age não correspondem"))
	}
	return string(first), nil
}

func resolveProfiles(csv string) ([]agent.Profile, error) {
	var out []agent.Profile
	seen := map[string]bool{}
	for _, raw := range strings.Split(csv, ",") {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "all") || strings.EqualFold(id, "todos") {
			for _, p := range agent.All() {
				if !seen[p.ID] {
					seen[p.ID] = true
					out = append(out, p)
				}
			}
			continue
		}
		p, ok := agent.Lookup(id)
		if !ok {
			return nil, fmt.Errorf(i18n.T("unknown agent %q (available: %s)", "agente %q desconhecido (disponíveis: %s)"), id, agent.Summary())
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
	return func(done, total int) error {
		if total <= 0 {
			return nil
		}
		const width = 24
		filled := done * width / total
		bar := strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
		if _, err := fmt.Fprintf(file, "\r%s [%s] %d/%d",
			i18n.T("Progress", "Progresso"), bar, done, total); err != nil {
			return err
		}
		if done == total {
			_, err := fmt.Fprintln(file)
			return err
		}
		return nil
	}, nil
}
