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
	SQLite3 bool          `json:"sqlite3_available"`
	Agents  []doctorAgent `json:"agents"`
}

type doctorAgent struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Binary             string   `json:"binary"`
	Installed          bool     `json:"installed"`
	Version            string   `json:"version,omitempty"`
	CredentialsPresent bool     `json:"credentials_file_detected"`
	EstimatedBytes     int64    `json:"estimated_backup_bytes"`
	InstallCommand     string   `json:"install_command,omitempty"`
	DocsURL            string   `json:"docs_url,omitempty"`
	Warnings           []string `json:"warnings,omitempty"`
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
	if name == "doctor" {
		fs.BoolVar(&jsonOutput, "json", false, i18n.T("output JSON", "gera saída JSON"))
		fs.BoolVar(&fix, "fix", false, i18n.T("offer to install missing agent adapters", "oferece instalar adaptadores de agentes ausentes"))
	}
	fs.BoolVar(&yes, "yes", false, i18n.T("confirm adapter installs without prompting (use with --fix or setup)", "confirma instalações de adaptadores sem perguntar (use com --fix ou setup)"))
	fs.BoolVar(&yes, "y", false, i18n.T("alias for --yes", "atalho para --yes"))
	var usageErr error
	fs.Usage = func() {
		if name == "setup" {
			_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), " setup [--yes]\n")
		} else {
			_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), " doctor [--json] [--fix] [--yes]\n")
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
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	var customProfiles []agent.Profile
	if name == "doctor" {
		customProfiles, err = agent.LoadCustomProfiles(home)
		if err != nil {
			return err
		}
	}
	report, err := diagnose(home, customProfiles)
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
		if profile.Custom {
			if _, err := fmt.Fprint(stderr, i18n.F("%s is a custom profile using %q; install that command manually if needed.\n", "%s é um perfil personalizado que usa %q; instale esse comando manualmente se necessário.\n", profile.Name, profile.Bin)); err != nil {
				return fmt.Errorf(i18n.T("write custom profile guidance: %w", "gravar orientação do perfil personalizado: %w"), err)
			}
			continue
		}
		if item.InstallCommand == "" {
			if _, err := fmt.Fprintln(stderr, i18n.F("%s has no automatic installer; see %s", "%s não tem instalador automático; consulte %s", item.Name, item.DocsURL)); err != nil {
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

func diagnose(home string, customProfiles []agent.Profile) (report doctorReport, retErr error) {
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

func printDoctor(out io.Writer, report doctorReport) error {
	if err := writeOutputLine(out, i18n.T("Mestrion readiness report", "Relatório de diagnóstico do Mestrion")); err != nil {
		return err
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
		for _, warning := range item.Warnings {
			if err := writeOutputLine(out, "  "+i18n.T("warning: ", "aviso: ")+warning); err != nil {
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

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
