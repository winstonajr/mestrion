package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

func runBackup(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		output      = fs.String("o", "", i18n.T("output .tar.gz file (default: mestrion-backup-YYYYMMDD-HHMMSS.tar.gz)", "arquivo de saída .tar.gz (padrão: mestrion-backup-AAAAMMDD-HHMMSS.tar.gz)"))
		agentsFlag  = fs.String("agents", strings.Join(agent.Names(), ","), i18n.T("comma-separated agents to include", "agentes a incluir, separados por vírgula"))
		includeAuth = fs.Bool("include-auth", false, i18n.T("include login tokens and credentials (excluded by default)", "inclui tokens e credenciais de login (por padrão ficam de fora)"))
		force       = fs.Bool("force", false, i18n.T("overwrite the output file if it already exists", "sobrescreve o arquivo de saída se já existir"))
	)
	fs.Usage = func() {
		fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(" backup [options]\n\nCreates an archive with the agents' configuration, skills, MCP setup and full session history.\n\nOptions:\n", " backup [opções]\n\nCria um arquivo com configurações, skills, MCPs e todo o histórico de sessões dos agentes.\n\nOpções:\n"))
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

	profiles, err := resolveProfiles(*agentsFlag)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	out := *output
	if out == "" {
		out = "mestrion-backup-" + time.Now().Format("20060102-150405") + ".tar.gz"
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

	res, err := backup.Create(backup.Options{
		Home:          home,
		Agents:        profiles,
		IncludeShared: true,
		IncludeAuth:   *includeAuth,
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

func runRestore(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		dest   = fs.String("dest", "", i18n.T("destination directory (default: user home)", "diretório de destino (padrão: home do usuário)"))
		force  = fs.Bool("force", false, i18n.T("overwrite files that already exist at the destination", "sobrescreve arquivos que já existem no destino"))
		dryRun = fs.Bool("dry-run", false, i18n.T("only show what would be restored, without writing", "só mostra o que seria restaurado, sem gravar nada"))
	)
	fs.Usage = func() {
		fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(" restore [options] <file.tar.gz>\n\nRestores configuration, skills and session history from a backup.\n\nOptions:\n", " restore [opções] <arquivo.tar.gz>\n\nRestaura configurações, skills e históricos de sessão de um backup.\n\nOpções:\n"))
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

	res, err := backup.Restore(backup.RestoreOptions{
		Archive:  archive,
		Home:     home,
		Force:    *force,
		DryRun:   *dryRun,
		Progress: progress,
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
