package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

const installTimeout = 5 * time.Minute

// installAdapter runs an adapter install command. Tests replace it to avoid
// running package managers or remote install scripts.
var installAdapter = runInstallCommand

func runInstallCommand(ctx context.Context, command string, out io.Writer) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Stdout = out
	cmd.Stderr = out
	return cmd.Run()
}

type doctorReport struct {
	ConfigPath string        `json:"config_path,omitempty"`
	SQLite3    bool          `json:"sqlite3_available"`
	Agents     []doctorAgent `json:"agents"`
}

type doctorACPResult struct {
	Status string `json:"status"`
}

type doctorAgent struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Binary             string            `json:"binary"`
	Installed          bool              `json:"installed"`
	Version            string            `json:"version,omitempty"`
	CredentialsPresent bool              `json:"credentials_file_detected"`
	EstimatedBytes     int64             `json:"estimated_backup_bytes"`
	InstallCommand     string            `json:"install_command,omitempty"`
	DocsURL            string            `json:"docs_url,omitempty"`
	Warnings           []string          `json:"warnings,omitempty"`
	MCPConfigs         []doctorMCPConfig `json:"mcp_configs,omitempty"`
	ACPInitialization  *doctorACPResult  `json:"acp_initialization,omitempty"`
}

func runDoctor(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return runDoctorCommand(ctx, "doctor", args, stdin, stdout, stderr)
}

func runSetup(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return runDoctorCommand(ctx, "setup", args, stdin, stdout, stderr)
}

func runDoctorCommand(ctx context.Context, name string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOutput bool
	fix := name == "setup"
	yes := false
	checkACP := false
	acpTimeout := 5 * time.Second
	if name == "doctor" {
		fs.BoolVar(&jsonOutput, "json", false, i18n.T("output JSON", "gera saída JSON"))
		fs.BoolVar(&fix, "fix", false, i18n.T("offer to install missing agent adapters", "oferece instalar adaptadores de agentes ausentes"))
		fs.BoolVar(&checkACP, "acp", false, i18n.T("check ACP initialization for installed agents", "verifica a inicialização ACP dos agentes instalados"))
		fs.DurationVar(&acpTimeout, "acp-timeout", 5*time.Second, i18n.T("ACP initialization timeout (maximum 30s)", "tempo limite da inicialização ACP (máximo de 30s)"))
	}
	fs.BoolVar(&yes, "yes", false, i18n.T("confirm adapter installs without prompting (use with --fix or setup)", "confirma instalações de adaptadores sem perguntar (use com --fix ou setup)"))
	fs.BoolVar(&yes, "y", false, i18n.T("alias for --yes", "atalho para --yes"))
	var usageErr error
	fs.Usage = func() {
		if name == "setup" {
			_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), " setup [--yes]\n")
		} else {
			_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), " doctor [--json] [--acp] [--acp-timeout duration] [--fix] [--yes]\n")
		}
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf(i18n.T("unexpected %s argument: %q", "argumento inesperado para %s: %q"), name, fs.Arg(0))
	}
	if jsonOutput && fix {
		return errors.New(i18n.T("--json cannot be combined with --fix", "--json não pode ser combinado com --fix"))
	}
	acpTimeoutSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "acp-timeout" {
			acpTimeoutSet = true
		}
	})
	if acpTimeoutSet && !checkACP {
		return errors.New(i18n.T("--acp-timeout requires --acp", "--acp-timeout exige --acp"))
	}
	if checkACP && (acpTimeout <= 0 || acpTimeout > 30*time.Second) {
		return errors.New(i18n.T("--acp-timeout must be greater than 0 and no more than 30s", "--acp-timeout deve ser maior que 0 e não pode exceder 30s"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	customProfiles, err := agent.LoadCustomProfiles(home)
	if err != nil {
		return err
	}
	report, err := diagnose(home, customProfiles, checkACP, acpTimeout)
	if err != nil {
		return err
	}
	if jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	if err := printDoctor(stdout, report); err != nil {
		return err
	}
	if !fix {
		return nil
	}
	return fixMissingAdapters(ctx, report, customProfiles, yes, stdin, stderr)
}

func fixMissingAdapters(ctx context.Context, report doctorReport, customProfiles []agent.Profile, assumeYes bool, stdin io.Reader, stderr io.Writer) error {
	reader := bufio.NewReader(stdin)
	var failures []error
	installed := 0
	for _, item := range report.Agents {
		if item.Installed {
			continue
		}
		profile, ok := agent.LookupWith(item.ID, customProfiles)
		if !ok {
			continue
		}
		if item.InstallCommand == "" {
			message := i18n.F("%s has no automatic installer.", "%s não tem instalador automático.", item.Name)
			if item.DocsURL != "" {
				message += " " + i18n.F("See %s.", "Consulte %s.", item.DocsURL)
			}
			if _, err := fmt.Fprintln(stderr, message); err != nil {
				return fmt.Errorf(i18n.T("write setup guidance: %w", "gravar orientação de instalação: %w"), err)
			}
			continue
		}
		if !assumeYes {
			confirmed, err := confirmAdapterInstall(reader, stderr, item.Name, item.InstallCommand)
			if err != nil {
				return err
			}
			if !confirmed {
				if _, err := fmt.Fprintln(stderr, i18n.F("Skipped %s.", "%s ignorado.", item.Name)); err != nil {
					return fmt.Errorf(i18n.T("write skip message: %w", "gravar mensagem de skip: %w"), err)
				}
				continue
			}
		}
		installCtx, cancel := context.WithTimeout(ctx, installTimeout)
		err := installAdapter(installCtx, item.InstallCommand, stderr)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf(i18n.T("install %s: %w", "instalar %s: %w"), item.Name, err))
			if _, writeErr := fmt.Fprintln(stderr, i18n.F("Failed to install %s: %v. See %s", "Falha ao instalar %s: %v. Consulte %s", item.Name, err, item.DocsURL)); writeErr != nil {
				failures = append(failures, fmt.Errorf(i18n.T("write install failure: %w", "gravar falha de instalação: %w"), writeErr))
			}
			continue
		}
		installed++
		if _, err := fmt.Fprintln(stderr, i18n.F("Installed %s.", "%s instalado.", item.Name)); err != nil {
			return fmt.Errorf(i18n.T("write install result: %w", "gravar resultado da instalação: %w"), err)
		}
		if profile.LoginHint != "" {
			if _, err := fmt.Fprintln(stderr, i18n.F("Next: run %s to authenticate.", "Próximo passo: execute %s para autenticar.", profile.LoginHint)); err != nil {
				return fmt.Errorf(i18n.T("write login hint: %w", "gravar dica de login: %w"), err)
			}
		}
	}
	if installed > 0 {
		if _, err := fmt.Fprintln(stderr, i18n.T("Open a new terminal and run `mestrion doctor` again if a newly installed adapter is not found on PATH.", "Abra um novo terminal e execute `mestrion doctor` novamente se um adaptador recém-instalado não for encontrado no PATH.")); err != nil {
			return fmt.Errorf(i18n.T("write PATH guidance: %w", "gravar orientação de PATH: %w"), err)
		}
	}
	return errors.Join(failures...)
}

func confirmAdapterInstall(reader *bufio.Reader, out io.Writer, name, command string) (bool, error) {
	if _, err := fmt.Fprint(out, i18n.F("%s is not installed. Run `%s`? [y/N] ", "%s não está instalado. Executar `%s`? [s/N] ", name, command)); err != nil {
		return false, fmt.Errorf(i18n.T("write install prompt: %w", "gravar prompt de instalação: %w"), err)
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf(i18n.T("read install confirmation: %w", "ler confirmação de instalação: %w"), err)
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes" || answer == "s" || answer == "sim", nil
}

func diagnose(home string, customProfiles []agent.Profile, checkACP bool, acpTimeout time.Duration) (report doctorReport, retErr error) {
	report.ConfigPath = agent.ConfigPath(home)
	_, sqliteErr := exec.LookPath("sqlite3")
	report.SQLite3 = sqliteErr == nil

	tmp, err := os.MkdirTemp("", "mestrion-doctor-*")
	if err != nil {
		return report, fmt.Errorf(i18n.T("create doctor workspace: %w", "criar espaço temporário do doctor: %w"), err)
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("remove doctor workspace: %w", "remover espaço temporário do doctor: %w"), err))
		}
	}()

	for _, profile := range agent.AllWith(customProfiles) {
		installed := profile.Installed()
		item := doctorAgent{
			ID:        profile.ID,
			Name:      profile.Name,
			Binary:    profile.Bin,
			Installed: installed,
			DocsURL:   profile.DocsURL,
		}
		if !installed {
			item.InstallCommand = profile.InstallCommand
		}
		for _, path := range profile.AuthPaths {
			fullPath := filepath.Join(home, filepath.FromSlash(path))
			info, err := os.Stat(fullPath)
			if err == nil {
				item.CredentialsPresent = true
				if info.Mode().Perm()&0o077 != 0 {
					item.Warnings = append(item.Warnings, i18n.F("credential file %s is accessible by group or others", "arquivo de credenciais %s pode ser acessado por grupo ou outros", path))
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				item.Warnings = append(item.Warnings, i18n.F("cannot inspect %s: %v", "não foi possível verificar %s: %v", path, err))
			}
		}
		if item.Installed {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			output, err := exec.CommandContext(ctx, profile.Bin, "--version").Output()
			cancel()
			if err != nil {
				item.Warnings = append(item.Warnings, i18n.F("could not read %s version", "não foi possível ler a versão de %s", profile.Name))
			} else if line := strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0]); line != "" {
				item.Version = truncate(line, 120)
			}
		}
		item.MCPConfigs = analyzeMCP(home, profile)
		if checkACP {
			result := checkACPInitialization(profile, acpTimeout)
			item.ACPInitialization = &result
		}

		archive := filepath.Join(tmp, profile.ID+".tar.gz")
		result, err := backup.Create(backup.Options{
			Home: home, Agents: []agent.Profile{profile}, Output: archive,
		})
		if err != nil {
			item.Warnings = append(item.Warnings, i18n.F("backup estimate failed: %v", "falha ao estimar o backup: %v", err))
		} else {
			item.EstimatedBytes = result.Manifest.Bytes
			item.Warnings = append(item.Warnings, result.Warnings...)
		}
		report.Agents = append(report.Agents, item)
	}
	return report, nil
}

func checkACPInitialization(profile agent.Profile, timeout time.Duration) doctorACPResult {
	if !profile.Installed() {
		return doctorACPResult{Status: "not_installed"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client, err := acp.Start(ctx, profile.Bin, profile.LaunchArgs(false), io.Discard)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return doctorACPResult{Status: "timeout"}
		}
		return doctorACPResult{Status: "failed"}
	}
	initErr := client.Initialize(ctx)
	closeErr := client.Close()
	if errors.Is(initErr, context.DeadlineExceeded) {
		return doctorACPResult{Status: "timeout"}
	}
	if initErr != nil || closeErr != nil {
		return doctorACPResult{Status: "failed"}
	}
	return doctorACPResult{Status: "initialized"}
}

func printDoctor(out io.Writer, report doctorReport) error {
	if err := writeOutputLine(out, i18n.T("Mestrion readiness report", "Relatório de diagnóstico do Mestrion")); err != nil {
		return err
	}
	if report.ConfigPath != "" {
		if err := writeOutputLine(out, i18n.F("Config file: %s", "Arquivo de configuração: %s", report.ConfigPath)); err != nil {
			return err
		}
	}
	for _, item := range report.Agents {
		status := i18n.T("not installed", "não instalado")
		version := i18n.T("unknown", "desconhecida")
		if item.Installed {
			status = i18n.T("installed", "instalado")
		}
		if item.Version != "" {
			version = item.Version
		}
		auth := i18n.T("no credentials file detected", "nenhum arquivo de credenciais detectado")
		if item.CredentialsPresent {
			auth = i18n.T("credentials file detected (authentication not verified)", "arquivo de credenciais detectado (autenticação não verificada)")
		}
		if err := writeOutputLine(out, i18n.F("%s (%s): %s; version: %s; estimated backup: %s",
			"%s (%s): %s; versão: %s; backup estimado: %s",
			item.Name, item.ID, status, version, humanBytes(item.EstimatedBytes))); err != nil {
			return err
		}
		if !item.Installed {
			if err := writeOutputLine(out, "  "+i18n.T("binary: ", "binário: ")+item.Binary); err != nil {
				return err
			}
			if item.InstallCommand != "" {
				if err := writeOutputLine(out, "  "+i18n.T("install: ", "instalar: ")+item.InstallCommand); err != nil {
					return err
				}
			}
			if item.DocsURL != "" {
				if err := writeOutputLine(out, "  "+i18n.T("docs: ", "documentação: ")+item.DocsURL); err != nil {
					return err
				}
			}
		}
		if err := writeOutputLine(out, "  "+auth); err != nil {
			return err
		}
		if err := printMCPConfigs(out, item.MCPConfigs); err != nil {
			return err
		}
		for _, warning := range item.Warnings {
			if err := writeOutputLine(out, "  "+i18n.T("warning: ", "aviso: ")+warning); err != nil {
				return err
			}
		}
		if item.ACPInitialization != nil {
			status := item.ACPInitialization.Status
			switch status {
			case "initialized":
				status = i18n.T("initialized", "inicializado")
			case "not_installed":
				status = i18n.T("not installed", "não instalado")
			case "timeout":
				status = i18n.T("timed out", "tempo esgotado")
			default:
				status = i18n.T("failed", "falhou")
			}
			if err := writeOutputLine(out, i18n.F("  ACP initialization: %s", "  Inicialização ACP: %s", status)); err != nil {
				return err
			}
		}
	}
	sqlite := i18n.T("not found", "não encontrado")
	if report.SQLite3 {
		sqlite = i18n.T("available", "disponível")
	}
	return writeOutputLine(out, i18n.F("sqlite3: %s", "sqlite3: %s", sqlite))
}

func printMCPConfigs(out io.Writer, configs []doctorMCPConfig) error {
	for _, config := range configs {
		state := i18n.T("OK", "OK")
		if len(config.Issues) > 0 {
			state = i18n.N(len(config.Issues), "%d issue", "%d issues", "%d problema", "%d problemas")
		}
		servers := i18n.N(config.Servers, "%d server", "%d servers", "%d servidor", "%d servidores")
		if err := writeOutputLine(out, "  "+i18n.F(
			"MCP config %s: %s, %s",
			"Config MCP %s: %s, %s",
			config.Path, servers, state)); err != nil {
			return err
		}
		for _, issue := range config.Issues {
			prefix := i18n.T("MCP issue", "Problema MCP")
			if err := writeOutputLine(out, fmt.Sprintf("    %s [%s]: %s", prefix, issue.Code, issue.Message)); err != nil {
				return err
			}
			if issue.Hint != "" {
				if err := writeOutputLine(out, "      "+i18n.T("fix: ", "correção: ")+issue.Hint); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
