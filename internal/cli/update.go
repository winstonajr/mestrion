package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/version"
)

const latestReleaseAPI = "https://api.github.com/repos/winstonajr/mestrion/releases/latest"

type githubRelease struct {
	TagName string `json:"tag_name"`
}

func runUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	name := filepath.Base(os.Args[0])
	if name == "" || name == "." {
		name = "mestrion"
	}
	fs := flag.NewFlagSet(name+" update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), name, i18n.T(
			" update\nChecks the latest GitHub release and prints instructions for checksum-verifying installers.\n",
			" update\nVerifica a última release do GitHub e mostra instruções para instaladores que conferem checksums.\n",
		))
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf(i18n.T("unexpected update argument: %q", "argumento inesperado para update: %q"), fs.Arg(0))
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tag, err := fetchLatestRelease(ctx, http.DefaultClient, latestReleaseAPI)
	if err != nil {
		return err
	}

	latest := strings.TrimPrefix(tag, "v")
	current := strings.TrimPrefix(version.Version, "v")
	if latest == current {
		fmt.Fprintln(stdout, i18n.F("Mestrion %s is up to date.", "O Mestrion %s está atualizado.", version.Version))
		return nil
	}

	fmt.Fprintln(stdout, i18n.F("Latest release: %s (current version: %s).",
		"Última release: %s (versão atual: %s).",
		tag, version.Version))
	fmt.Fprintln(stdout, "https://github.com/winstonajr/mestrion/releases/latest")
	fmt.Fprintln(stdout, i18n.T(
		"Install with install.sh on Linux/macOS/WSL or install.ps1 on Windows; both verify SHA-256 checksums.",
		"Instale com install.sh no Linux/macOS/WSL ou install.ps1 no Windows; ambos verificam checksums SHA-256.",
	))
	return nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf(i18n.T("create release request: %w", "criar solicitação da release: %w"), err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mestrion-update-check")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf(i18n.T("check latest release: %w", "verificar última release: %w"), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(i18n.T("GitHub release check returned HTTP %d", "a verificação da release no GitHub retornou HTTP %d"), resp.StatusCode)
	}
	var release githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return "", fmt.Errorf(i18n.T("decode release response: %w", "interpretar resposta da release: %w"), err)
	}
	if strings.TrimSpace(release.TagName) == "" {
		return "", errors.New(i18n.T("GitHub returned an empty release tag", "o GitHub retornou uma tag de release vazia"))
	}
	return release.TagName, nil
}
