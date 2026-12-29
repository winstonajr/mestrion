package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
)

type configOutput struct {
	Path   string           `json:"path"`
	Exists bool             `json:"exists"`
	Config agent.UserConfig `json:"config"`
}

func runConfig(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, i18n.T("output JSON", "gera saída JSON"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" config [show|path] [--json]\nShows the active user configuration file path and current values.\n",
			" config [show|path] [--json]\nMostra o caminho do arquivo de configuração do usuário e os valores atuais.\n",
		))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	sub := "show"
	if fs.NArg() > 1 {
		return fmt.Errorf(i18n.T("unexpected config argument: %q", "argumento inesperado para config: %q"), fs.Arg(1))
	}
	if fs.NArg() == 1 {
		sub = fs.Arg(0)
	}
	if sub != "show" && sub != "path" {
		return fmt.Errorf(i18n.T("unknown config subcommand %q (expected show or path)", "subcomando config desconhecido %q (esperado show ou path)"), sub)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	path := agent.ConfigPath(home)
	if sub == "path" {
		if *jsonOut {
			return writeJSON(stdout, map[string]string{"path": path})
		}
		return writeOutputLine(stdout, path)
	}
	_, statErr := os.Stat(path)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf(i18n.T("inspect user config %s: %w", "inspecionar configuração do usuário %s: %w"), path, statErr)
	}
	cfg, err := agent.LoadUserConfig(home)
	if err != nil {
		return err
	}
	if *jsonOut {
		return writeJSON(stdout, configOutput{Path: path, Exists: exists, Config: cfg})
	}
	return printConfig(stdout, path, exists, cfg)
}

func printConfig(out io.Writer, path string, exists bool, cfg agent.UserConfig) error {
	status := i18n.T("not created yet", "ainda não criado")
	if exists {
		status = i18n.T("active", "ativo")
	}
	if err := writeOutputLine(out, i18n.F("Config file: %s (%s)", "Arquivo de configuração: %s (%s)", path, status)); err != nil {
		return err
	}
	updateCheck := "true (default)"
	if cfg.UpdateCheck != nil {
		if *cfg.UpdateCheck {
			updateCheck = "true"
		} else {
			updateCheck = "false"
		}
	}
	lines := []struct {
		key string
		val string
	}{
		{"default_agent", valueOrUnset(cfg.DefaultAgent)},
		{"last_agent", valueOrUnset(cfg.LastAgent)},
		{"language", valueOrUnset(cfg.Language)},
		{"theme", valueOrUnset(cfg.Theme)},
		{"update_channel", valueOrUnset(cfg.UpdateChannel)},
		{"update_check", updateCheck},
		{"restore_behavior", valueOrUnset(cfg.RestoreBehavior)},
	}
	for _, line := range lines {
		if err := writeOutputLine(out, fmt.Sprintf("  %s: %s", line.key, line.val)); err != nil {
			return err
		}
	}
	if len(cfg.BackupExcludes) == 0 {
		if err := writeOutputLine(out, "  backup_excludes: (none)"); err != nil {
			return err
		}
	} else if err := writeOutputLine(out, fmt.Sprintf("  backup_excludes: %s", strings.Join(cfg.BackupExcludes, ", "))); err != nil {
		return err
	}
	if len(cfg.Keybindings) == 0 {
		return writeOutputLine(out, "  keybindings: (default)")
	}
	keys := make([]string, 0, len(cfg.Keybindings))
	for k := range cfg.Keybindings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := writeOutputLine(out, fmt.Sprintf("  keybindings.%s: %s", k, cfg.Keybindings[k])); err != nil {
			return err
		}
	}
	return nil
}

func valueOrUnset(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(unset)"
	}
	return v
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
