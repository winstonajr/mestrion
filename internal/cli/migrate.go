package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

var runMigrateSSH = func(ctx context.Context, host, remoteCommand, archivePath string, stdout, stderr io.Writer) error {
	archive, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf(i18n.T("open staging archive: %w", "abrir arquivo temporário: %w"), err)
	}
	defer func() {
		_ = archive.Close()
	}()
	cmd := exec.CommandContext(ctx, "ssh", host, remoteCommand)
	cmd.Stdin = archive
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func runMigrate(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer) (retErr error) {
	fs := flag.NewFlagSet(commandName()+" migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		agentsFlag  = fs.String("agents", strings.Join(agent.Names(), ","), i18n.T("comma-separated agents to include", "agentes a incluir, separados por vírgula"))
		includeAuth = fs.Bool("include-auth", false, i18n.T("include login tokens and credentials (excluded by default)", "inclui tokens e credenciais de login (por padrão ficam de fora)"))
		force       = fs.Bool("force", false, i18n.T("overwrite files that already exist at the remote destination", "sobrescreve arquivos que já existem no destino remoto"))
		yes         = fs.Bool("yes", false, i18n.T("confirm the remote restore without prompting", "confirma a restauração remota sem perguntar"))
		dryRunOnly  = fs.Bool("dry-run", false, i18n.T("only run the remote dry-run check and exit", "apenas executa a verificação remota em simulação e sai"))
		dest        = fs.String("dest", "", i18n.T("destination directory on the remote host (default: remote user home)", "diretório de destino no host remoto (padrão: home do usuário remoto)"))
		remoteBin   = fs.String("remote-bin", "mestrion", i18n.T("mestrion binary on the remote host", "binário mestrion no host remoto"))
	)
	fs.BoolVar(yes, "y", false, i18n.T("alias for --yes", "atalho para --yes"))
	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" migrate [options] <user@host>\n\nCreates a local archive, transfers it over SSH, runs a remote restore --dry-run, asks for confirmation, then restores it on the remote host. Credentials are excluded unless --include-auth is set. The remote host must have SSH access and mestrion on PATH (or use --remote-bin).\n\nOptions:\n",
			" migrate [opções] <usuário@host>\n\nCria um arquivo local, transfere por SSH, executa restore --dry-run no host remoto, pede confirmação e restaura no host remoto. Credenciais ficam de fora a menos que --include-auth seja usado. O host remoto precisa de acesso SSH e do mestrion no PATH (ou use --remote-bin).\n\nOpções:\n",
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
		return errors.Join(errors.New(i18n.T("provide the remote host", "informe o host remoto")), usageErr)
	}
	host := fs.Arg(0)
	if err := validateSSHHost(host); err != nil {
		return err
	}
	if strings.TrimSpace(*remoteBin) == "" {
		return errors.New(i18n.T("remote binary cannot be empty", "o binário remoto não pode ficar vazio"))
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
		if _, err := fmt.Fprintln(stderr, i18n.T(
			"WARNING: --include-auth sends login credentials to the remote host. The SSH connection encrypts the transfer; credentials are still stored on the destination.",
			"AVISO: --include-auth envia credenciais de login para o host remoto. A conexão SSH criptografa a transferência; as credenciais ainda ficam armazenadas no destino.",
		)); err != nil {
			return fmt.Errorf(i18n.T("write migration warning: %w", "gravar aviso da migração: %w"), err)
		}
	}

	tempDir, err := os.MkdirTemp("", "mestrion-migrate-*")
	if err != nil {
		return fmt.Errorf(i18n.T("migrate: temp dir: %w", "migrate: diretório temporário: %w"), err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("migrate: remove temporary directory: %w", "migrate: remover diretório temporário: %w"), err))
		}
	}()
	archivePath := filepath.Join(tempDir, "backup.tar.gz")

	progress, err := terminalProgress(stderr)
	if err != nil {
		return err
	}
	res, err := backup.Create(backup.Options{
		Home:          home,
		Agents:        profiles,
		IncludeShared: true,
		IncludeAuth:   *includeAuth,
		Output:        archivePath,
		Progress:      progress,
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stderr, i18n.F("Staged %d file(s) (%s) for migration to %s.",
		"%d arquivo(s) (%s) preparado(s) para migração para %s.",
		res.Manifest.Files, humanBytes(res.Manifest.Bytes), host)); err != nil {
		return fmt.Errorf(i18n.T("write migration status: %w", "gravar status da migração: %w"), err)
	}

	baseArgs := []string{*remoteBin, "restore"}
	if strings.TrimSpace(*agentsFlag) != "" {
		baseArgs = append(baseArgs, "--agents", *agentsFlag)
	}
	if *dest != "" {
		baseArgs = append(baseArgs, "--dest", *dest)
	}
	if *force {
		baseArgs = append(baseArgs, "--force")
	}
	dryRunArgs := append(append([]string(nil), baseArgs...), "--dry-run", "-")
	if _, err := fmt.Fprintln(stderr, i18n.F("Checking remote destination on %s (dry run)...", "Verificando o destino remoto em %s (simulação)...", host)); err != nil {
		return fmt.Errorf(i18n.T("write migration status: %w", "gravar status da migração: %w"), err)
	}
	if err := runMigrateSSH(ctx, host, quoteRemoteCommand(dryRunArgs), archivePath, stdout, stderr); err != nil {
		return fmt.Errorf(i18n.T("migrate: remote dry-run on %s failed: %w", "migrate: simulação remota em %s falhou: %w"), host, err)
	}
	if *dryRunOnly {
		return writeOutputLine(stdout, i18n.T("Dry run complete; no files were restored.", "Simulação concluída; nenhum arquivo foi restaurado."))
	}
	if !*yes {
		confirmed, err := confirmMigrate(input, stderr, host, res.Manifest.Files, humanBytes(res.Manifest.Bytes))
		if err != nil {
			return err
		}
		if !confirmed {
			return writeOutputLine(stderr, i18n.T("Migration cancelled; nothing was restored.", "Migração cancelada; nada foi restaurado."))
		}
	}

	restoreArgs := append(append([]string(nil), baseArgs...), "-")
	if _, err := fmt.Fprintln(stderr, i18n.F("Transferring archive and restoring on %s...", "Transferindo arquivo e restaurando em %s...", host)); err != nil {
		return fmt.Errorf(i18n.T("write migration status: %w", "gravar status da migração: %w"), err)
	}
	if err := runMigrateSSH(ctx, host, quoteRemoteCommand(restoreArgs), archivePath, stdout, stderr); err != nil {
		return fmt.Errorf(i18n.T("migrate: remote restore on %s failed: %w", "migrate: restauração remota em %s falhou: %w"), host, err)
	}
	return writeOutputLine(stdout, i18n.F("Migration complete: %d file(s) (%s) restored on %s.",
		"Migração concluída: %d arquivo(s) (%s) restaurados em %s.",
		res.Manifest.Files, humanBytes(res.Manifest.Bytes), host))
}

func validateSSHHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\r\n\x00") {
		return fmt.Errorf(i18n.T("invalid SSH host %q", "host SSH inválido %q"), host)
	}
	return nil
}

func quoteRemoteCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'"'"'`) + "'"
	}
	return strings.Join(quoted, " ")
}

func confirmMigrate(input io.Reader, out io.Writer, host string, files int, size string) (bool, error) {
	if _, err := fmt.Fprint(out, i18n.F("Restore %d file(s) (%s) into %s now? [y/N] ", "Restaurar %d arquivo(s) (%s) em %s agora? [s/N] ", files, size, host)); err != nil {
		return false, fmt.Errorf(i18n.T("write migration prompt: %w", "gravar prompt da migração: %w"), err)
	}
	line, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf(i18n.T("read migration confirmation: %w", "ler confirmação da migração: %w"), err)
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes" || answer == "s" || answer == "sim", nil
}
