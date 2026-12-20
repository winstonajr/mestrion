package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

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
	Warnings           []string `json:"warnings,omitempty"`
}

func runDoctor(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOutput := fs.Bool("json", false, i18n.T("output JSON", "gera saída JSON"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), " doctor [--json]\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf(i18n.T("unexpected doctor argument: %q", "argumento inesperado para doctor: %q"), fs.Arg(0))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	customProfiles, err := agent.LoadCustomProfiles(home)
	if err != nil {
		return err
	}
	report, err := diagnose(home, customProfiles)
	if err != nil {
		return err
	}
	if *jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	return printDoctor(stdout, report)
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
		item := doctorAgent{
			ID:        profile.ID,
			Name:      profile.Name,
			Binary:    profile.Bin,
			Installed: profile.Installed(),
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
