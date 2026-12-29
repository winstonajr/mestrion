// Package cli parses command-line flags and hands control to the app layer.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/app"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/tui"
	"github.com/winstonajr/mestrion/internal/version"
)

// Run executes the mestrion CLI with the given arguments.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var err error
	args, language, err := languageArgs(args)
	if err != nil {
		return err
	}
	if language == "" && strings.TrimSpace(os.Getenv("MESTRION_LANG")) == "" {
		if home, homeErr := os.UserHomeDir(); homeErr == nil {
			if cfg, cfgErr := agent.LoadUserConfig(home); cfgErr == nil && strings.TrimSpace(cfg.Language) != "" {
				language = cfg.Language
			}
		}
	}
	if err := i18n.SetOverride(language); err != nil {
		return err
	}
	args = normalizeCommandArgs(args)
	if len(args) > 0 {
		switch args[0] {
		case "run":
			return runNonInteractive(ctx, args[1:], os.Stdin, stdout, stderr)
		case "backup":
			return runBackup(args[1:], stdout, stderr)
		case "restore":
			return runRestore(args[1:], stdout, stderr)
		case "verify":
			return runVerify(args[1:], stdout, stderr)
		case "migrate":
			return runMigrate(ctx, args[1:], os.Stdin, stdout, stderr)
		case "sessions":
			return runSessions(args[1:], stdout, stderr)
		case "doctor":
			return runDoctor(ctx, args[1:], os.Stdin, stdout, stderr)
		case "setup":
			return runSetup(ctx, args[1:], os.Stdin, stdout, stderr)
		case "config":
			return runConfig(args[1:], stdout, stderr)
		case "completion":
			return runCompletion(args[1:], stdout)
		case "update":
			return runUpdate(ctx, args[1:], stdout, stderr)
		case "help":
			args = []string{"-h"}
		}
	}
	name := commandName()
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		_           = fs.String("lang", string(i18n.Current()), i18n.T("interface language (en, pt-BR or es)", "idioma da interface (en, pt-BR ou es)"))
		agentID     = ""
		bin         = fs.String("bin", "", i18n.T("path to the agent binary (profile default)", "caminho do binário do agente (padrão do perfil)"))
		cont        = fs.Bool("c", false, i18n.T("continue the most recent session in this directory", "continua a sessão mais recente deste diretório"))
		resume      = fs.String("r", "", i18n.T("resume the session by ID", "retoma a sessão pelo ID"))
		pick        = fs.Bool("resume", false, i18n.T("choose a session to resume", "escolhe uma sessão para retomar"))
		model       = ""
		mode        = fs.String("mode", "", i18n.T("agent mode (agent-specific)", "modo do agente (específico do agente)"))
		preset      = ""
		listSkills  = fs.Bool("list-skills", false, i18n.T("list discovered skills and exit", "lista as skills encontradas e sai"))
		skipPerms   = fs.Bool("dangerously-skip-permissions", false, i18n.T("auto-approve all permission requests", "aprova todas as permissões automaticamente"))
		showVersion = fs.Bool("version", false, i18n.T("print the version and exit", "mostra a versão e sai"))
	)
	fs.StringVar(&agentID, "agent", "", i18n.T("ACP agent (custom profiles in ~/.config/mestrion/agents.yaml): ", "agente ACP (perfis personalizados em ~/.config/mestrion/agents.yaml): ")+agent.Summary())
	fs.StringVar(&agentID, "a", "", i18n.T("alias for --agent", "atalho para --agent"))
	fs.StringVar(&model, "model", "", i18n.T("model ID (agent-specific)", "ID do modelo (específico do agente)"))
	fs.StringVar(&model, "m", "", i18n.T("alias for --model", "atalho para --model"))
	fs.StringVar(&preset, "preset", "", i18n.T("skill preset to attach to the first message", "preset de skills a anexar na primeira mensagem"))
	fs.StringVar(&preset, "p", "", i18n.T("alias for --preset", "atalho para --preset"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T(
			"Usage: ",
			"Uso: ",
		), name, i18n.T(
			" [options]\nCommands: run, backup (bk), restore (rs), verify, migrate, sessions, doctor, setup, config, update, completion (see --help)\n\nOptions:\n",
			" [opções]\nComandos: run, backup (bk), restore (rs), verify, migrate, sessions, doctor, setup, config, update, completion (veja --help)\n\nOpções:\n",
		))
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if *showVersion {
		return writeOutputLine(stdout, name+" "+version.String())
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	customProfiles, err := agent.LoadCustomProfiles(home)
	if err != nil {
		return err
	}
	lastUsed := ""
	if strings.TrimSpace(agentID) == "" && strings.TrimSpace(os.Getenv("MESTRION_AGENT")) == "" {
		cfg, err := agent.LoadUserConfig(home)
		if err != nil {
			return err
		}
		lastUsed = cfg.EffectiveAgent()
	}
	profile, err := agent.ResolveWith(agentID, os.Getenv("MESTRION_AGENT"), lastUsed, customProfiles)
	if err != nil {
		return err
	}
	if *bin == "" && !profile.Installed() {
		return fmt.Errorf(i18n.T("agent %s is not installed: binary %q not found on PATH", "agente %s não está instalado: binário %q não encontrado no PATH"), profile.Name, profile.Bin)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf(i18n.T("current directory: %w", "diretório atual: %w"), err)
	}

	err = app.Run(ctx, app.Config{
		Cwd:             cwd,
		Home:            home,
		Profile:         profile,
		CustomProfiles:  customProfiles,
		Bin:             *bin,
		SkipPermissions: *skipPerms,
		ListSkills:      *listSkills,
		Stdout:          stdout,
		TUI: tui.Options{
			ResumeID:       *resume,
			Pick:           *pick,
			Continue:       *cont,
			Model:          model,
			Mode:           *mode,
			Preset:         preset,
			CheckForUpdate: automaticUpdateCheck(),
		},
	})
	if err != nil {
		return err
	}
	if !*listSkills {
		if err := agent.SaveLastUsed(home, profile.ID); err != nil {
			return err
		}
	}
	return nil
}

func languageArgs(args []string) ([]string, string, error) {
	filtered := make([]string, 0, len(args))
	language := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--lang":
			if i+1 >= len(args) {
				return nil, "", errors.New(i18n.T("--lang requires a value (en, pt-BR or es)", "--lang exige um valor (en, pt-BR ou es)"))
			}
			i++
			language = args[i]
		case strings.HasPrefix(arg, "--lang="):
			language = strings.TrimPrefix(arg, "--lang=")
		default:
			filtered = append(filtered, arg)
		}
	}
	return filtered, language, nil
}

func normalizeCommandArgs(args []string) []string {
	if len(args) == 0 {
		return args
	}
	shortcuts := map[string]string{
		"cc": "claude", "cx": "codex", "gm": "gemini", "oc": "opencode", "cp": "copilot",
	}
	if id, ok := shortcuts[args[0]]; ok {
		return append([]string{"--agent", id}, args[1:]...)
	}
	switch args[0] {
	case "bk":
		args[0] = "backup"
	case "rs":
		args[0] = "restore"
	}
	return args
}

func commandName() string {
	name := filepath.Base(os.Args[0])
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "mestrion"
	}
	return name
}

func writeOutputLine(out io.Writer, args ...any) error {
	if _, err := fmt.Fprintln(out, args...); err != nil {
		return fmt.Errorf(i18n.T("write command output: %w", "gravar saída do comando: %w"), err)
	}
	return nil
}
