package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/sessions"
)

type sessionsCommon struct {
	agent    string
	archive  string
	identity string
	jsonOut  bool
}

func (c *sessionsCommon) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.agent, "agent", "all", i18n.T("agent sessions to read: claude, codex, or all (comma-separated)", "sessões de agente a ler: claude, codex ou all (separados por vírgula)"))
	fs.StringVar(&c.archive, "archive", "", i18n.T("read sessions from a mestrion backup archive", "lê sessões de um arquivo de backup do mestrion"))
	fs.StringVar(&c.identity, "identity", "", i18n.T("age identity file for an encrypted archive", "arquivo de identidade age para um backup criptografado"))
	fs.BoolVar(&c.jsonOut, "json", false, i18n.T("emit machine-readable JSON", "emite JSON legível por máquina"))
}

func (c *sessionsCommon) options(stderr io.Writer) (sessions.Options, error) {
	filter, err := sessionAgentFilter(c.agent, stderr)
	if err != nil {
		return sessions.Options{}, err
	}
	if c.identity != "" && c.archive == "" {
		return sessions.Options{}, errors.New(i18n.T("--identity requires --archive", "--identity exige --archive"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return sessions.Options{}, fmt.Errorf(i18n.T("sessions: home directory: %w", "sessions: diretório home: %w"), err)
	}
	opts := sessions.Options{Home: home, Archive: c.archive, Agents: filter}
	if c.archive != "" {
		identities, err := loadArchiveIdentities(c.archive, c.identity, stderr)
		if err != nil {
			return sessions.Options{}, err
		}
		opts.Identities = identities
	}
	return opts, nil
}

func sessionAgentFilter(value string, stderr io.Writer) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "all") || strings.EqualFold(value, "todos") {
		return nil, nil
	}
	selected := make([]string, 0, 2)
	seen := map[string]bool{}
	for _, raw := range strings.Split(value, ",") {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "all") || strings.EqualFold(id, "todos") {
			return nil, nil
		}
		profile, ok := agent.Lookup(id)
		if !ok {
			return nil, fmt.Errorf(i18n.T("sessions: unknown agent %q (supported: claude, codex, all)", "sessions: agente %q desconhecido (suportados: claude, codex, all)"), id)
		}
		switch profile.ID {
		case sessions.AgentClaude, sessions.AgentCodex:
			if !seen[profile.ID] {
				seen[profile.ID] = true
				selected = append(selected, profile.ID)
			}
		default:
			if _, err := fmt.Fprintln(stderr, i18n.F("warning: session parsing is not supported for agent %q; skipping", "aviso: leitura de sessões não é suportada para o agente %q; ignorando", profile.ID)); err != nil {
				return nil, fmt.Errorf(i18n.T("sessions: write warning: %w", "sessions: gravar aviso: %w"), err)
			}
		}
	}
	return selected, nil
}

func sessionsUsage(out io.Writer) error {
	_, err := fmt.Fprint(out, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
		" sessions <command> [options]\n\nList, search, and export local agent session transcripts (read-only).\nCommands:\n  list                 list sessions (agent, date, size, path, title)\n  search <query>       search titles, directories, and visible message text\n  export <id>          export one session as Markdown or JSON\n\nCommon options:\n  --agent <name>       claude, codex, or all (default all)\n  --archive <file>     read sessions from a mestrion backup archive\n  --identity <file>    age identity for an encrypted archive\n  --json               emit JSON (list/search; alias for --format json on export)\n  -h, --help           show this help\n",
		" sessions <comando> [opções]\n\nLista, busca e exporta transcrições de sessões locais dos agentes (somente leitura).\nComandos:\n  list                 lista sessões (agente, data, tamanho, caminho, título)\n  search <termo>       busca em títulos, diretórios e texto visível das mensagens\n  export <id>          exporta uma sessão em Markdown ou JSON\n\nOpções comuns:\n  --agent <nome>       claude, codex ou all (padrão all)\n  --archive <arquivo>  lê sessões de um arquivo de backup do mestrion\n  --identity <arquivo> identidade age para arquivo criptografado\n  --json               emite JSON (list/search; sinônimo de --format json no export)\n  -h, --help           mostra esta ajuda\n"))
	return err
}

func runSessions(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(i18n.T("sessions: command required (available: list, search, export)", "sessions: comando obrigatório (disponíveis: list, search, export)"))
	}
	switch args[0] {
	case "list":
		return runSessionsList(args[1:], stdout, stderr)
	case "search":
		return runSessionsSearch(args[1:], stdout, stderr)
	case "export":
		return runSessionsExport(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		return sessionsUsage(stdout)
	default:
		return fmt.Errorf(i18n.T("unknown sessions command %q (available: list, search, export)", "comando de sessions desconhecido %q (disponíveis: list, search, export)"), args[0])
	}
}

// parseInterspersed allows session flags before or after positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	flagArgs := make([]string, 0, len(args))
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flagArgs = append(flagArgs, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			fv := fs.Lookup(name)
			if fv == nil {
				continue
			}
			if bf, ok := fv.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return positional, nil
}

func runSessionsList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" sessions list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var common sessionsCommon
	common.bind(fs)
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" sessions list [options]\n\nLists sessions from local agent directories or a backup archive.\n\nOptions:\n",
			" sessions list [opções]\n\nLista sessões dos diretórios locais dos agentes ou de um arquivo de backup.\n\nOpções:\n"))
		fs.PrintDefaults()
	}
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if len(positional) > 0 {
		return fmt.Errorf(i18n.T("unexpected argument: %q", "argumento inesperado: %q"), positional[0])
	}
	opts, err := common.options(stderr)
	if err != nil {
		return err
	}
	list, err := sessions.List(opts)
	if err != nil {
		return err
	}
	if common.jsonOut {
		return writeSessionsJSON(stdout, list)
	}
	for _, s := range list {
		if err := writeSessionWarnings(stderr, s.Warnings); err != nil {
			return err
		}
	}
	if len(list) == 0 {
		return writeOutputLine(stdout, i18n.T("No sessions found.", "Nenhuma sessão encontrada."))
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, i18n.T("AGENT\tUPDATED\tSIZE\tID\tTITLE\tPATH", "AGENTE\tATUALIZADO\tTAMANHO\tID\tTÍTULO\tCAMINHO")); err != nil {
		return fmt.Errorf(i18n.T("sessions: write output: %w", "sessions: gravar saída: %w"), err)
	}
	for _, s := range list {
		title := s.Title
		if title == "" {
			title = "-"
		}
		path := s.Path
		if s.Archive != "" {
			path = s.Archive + ":" + s.Path
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			s.Agent, s.UpdatedAt.UTC().Format(time.RFC3339), humanBytes(s.Size), s.ID, title, path); err != nil {
			return fmt.Errorf(i18n.T("sessions: write output: %w", "sessions: gravar saída: %w"), err)
		}
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf(i18n.T("sessions: write output: %w", "sessions: gravar saída: %w"), err)
	}
	return nil
}

func runSessionsSearch(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" sessions search", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var common sessionsCommon
	common.bind(fs)
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" sessions search <query> [options]\n\nSearches session titles, directories, and visible message text.\n\nOptions:\n",
			" sessions search <termo> [opções]\n\nBusca em títulos, diretórios e texto visível das mensagens das sessões.\n\nOpções:\n"))
		fs.PrintDefaults()
	}
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if len(positional) == 0 {
		return errors.New(i18n.T("sessions search requires a query", "sessions search exige um termo de busca"))
	}
	query := strings.Join(positional, " ")
	opts, err := common.options(stderr)
	if err != nil {
		return err
	}
	matches, err := sessions.Search(opts, query)
	if err != nil {
		return err
	}
	if common.jsonOut {
		return writeSessionsJSON(stdout, matches)
	}
	for _, m := range matches {
		if err := writeSessionWarnings(stderr, m.Warnings); err != nil {
			return err
		}
	}
	if len(matches) == 0 {
		return writeOutputLine(stdout, i18n.T("No matching sessions.", "Nenhuma sessão correspondente."))
	}
	for _, m := range matches {
		title := m.Title
		if title == "" {
			title = "-"
		}
		if err := writeOutputLine(stdout, fmt.Sprintf("%s  %s  %s  %s",
			m.Agent, m.UpdatedAt.UTC().Format(time.RFC3339), m.ID, title)); err != nil {
			return err
		}
		if m.Snippet != "" {
			if err := writeOutputLine(stdout, "  "+m.Snippet); err != nil {
				return err
			}
		}
	}
	return nil
}

func runSessionsExport(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" sessions export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var common sessionsCommon
	common.bind(fs)
	formatFlag := fs.String("format", "", i18n.T("export format: md or json (default md)", "formato de exportação: md ou json (padrão md)"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" sessions export <id> [--format md|json] [options]\n\nExports one session transcript to stdout without modifying it.\n\nOptions:\n",
			" sessions export <id> [--format md|json] [opções]\n\nExporta a transcrição de uma sessão para stdout sem modificá-la.\n\nOpções:\n"))
		fs.PrintDefaults()
	}
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if len(positional) != 1 {
		return errors.New(i18n.T("sessions export requires exactly one session ID", "sessions export exige exatamente um ID de sessão"))
	}
	format := strings.ToLower(strings.TrimSpace(*formatFlag))
	if format == "" {
		if common.jsonOut {
			format = "json"
		} else {
			format = "md"
		}
	} else if common.jsonOut && format != "json" {
		return fmt.Errorf(i18n.T("--json conflicts with --format %s", "--json entra em conflito com --format %s"), *formatFlag)
	}
	switch format {
	case "md", "markdown":
		format = "md"
	case "json":
	default:
		return fmt.Errorf(i18n.T("unsupported export format %q (choose md or json)", "formato de exportação não suportado %q (escolha md ou json)"), format)
	}
	opts, err := common.options(stderr)
	if err != nil {
		return err
	}
	tr, err := sessions.Load(opts, positional[0])
	if err != nil {
		return err
	}
	if format != "json" {
		if err := writeSessionWarnings(stderr, tr.Warnings); err != nil {
			return err
		}
	}
	if format == "json" {
		data, err := sessions.ExportJSON(tr)
		if err != nil {
			return err
		}
		if _, err := stdout.Write(data); err != nil {
			return fmt.Errorf(i18n.T("sessions: write output: %w", "sessions: gravar saída: %w"), err)
		}
		return nil
	}
	if _, err := io.WriteString(stdout, sessions.ExportMarkdown(tr)); err != nil {
		return fmt.Errorf(i18n.T("sessions: write output: %w", "sessions: gravar saída: %w"), err)
	}
	return nil
}

// writeSessionWarnings surfaces skipped-malformed-record diagnostics (#117)
// on stderr so stdout stays parseable. Warnings identify the session and line
// numbers only; the sessions package never includes transcript payloads.
func writeSessionWarnings(stderr io.Writer, warnings []string) error {
	for _, w := range warnings {
		if _, err := fmt.Fprintf(stderr, "%s: %s\n", i18n.T("warning", "aviso"), w); err != nil {
			return fmt.Errorf(i18n.T("sessions: write warning: %w", "sessions: gravar aviso: %w"), err)
		}
	}
	return nil
}

func writeSessionsJSON(out io.Writer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return fmt.Errorf(i18n.T("sessions: encode JSON: %w", "sessions: codificar JSON: %w"), err)
	}
	return nil
}
