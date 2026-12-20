package agent

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/winstonajr/mestrion/internal/i18n"
)

const (
	customProfilesPath = ".config/mestrion/agents.yaml"
	customProfilesMax  = 1 << 20
	customProfilesMaxN = 50
)

type customProfilesConfig struct {
	Version int                  `yaml:"version"`
	Agents  []customProfileEntry `yaml:"agents"`
}

type customProfileEntry struct {
	ID                 string   `yaml:"id"`
	Name               string   `yaml:"name"`
	Command            string   `yaml:"command"`
	Args               []string `yaml:"args"`
	WorkspaceSkillDirs []string `yaml:"workspace_skill_dirs"`
	GlobalSkillDirs    []string `yaml:"global_skill_dirs"`
	BackupPaths        []string `yaml:"backup_paths"`
	AuthPaths          []string `yaml:"auth_paths"`
}

// LoadCustomProfiles loads versioned user-defined ACP profiles. Custom
// profiles never inherit built-in backup paths.
func LoadCustomProfiles(home string) ([]Profile, error) {
	if home == "" {
		return nil, errors.New(i18n.T("custom agent profiles: home directory not provided", "perfis personalizados: diretório home não informado"))
	}
	file := filepath.Join(home, filepath.FromSlash(customProfilesPath))
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(i18n.T("read custom agent profiles %s: %w", "ler perfis personalizados %s: %w"), file, err)
	}
	if len(data) > customProfilesMax {
		return nil, fmt.Errorf(i18n.T("custom agent profiles %s exceeds %d bytes", "perfis personalizados %s excedem %d bytes"), file, customProfilesMax)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var config customProfilesConfig
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf(i18n.T("decode custom agent profiles %s: %w", "decodificar perfis personalizados %s: %w"), file, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New(i18n.T("multiple YAML documents are not supported", "documentos YAML múltiplos não são suportados"))
		}
		return nil, fmt.Errorf(i18n.T("decode custom agent profiles %s: %w", "decodificar perfis personalizados %s: %w"), file, err)
	}
	if config.Version != 1 {
		return nil, fmt.Errorf(i18n.T("custom agent profiles %s has unsupported version %d (expected 1)", "perfis personalizados %s têm versão %d não suportada (esperado 1)"), file, config.Version)
	}
	if len(config.Agents) > customProfilesMaxN {
		return nil, fmt.Errorf(i18n.T("custom agent profiles %s has more than %d agents", "perfis personalizados %s têm mais de %d agentes"), file, customProfilesMaxN)
	}

	profiles := make([]Profile, 0, len(config.Agents))
	seen := make(map[string]bool, len(config.Agents))
	for i, entry := range config.Agents {
		label := fmt.Sprintf("agents[%d]", i)
		id := strings.TrimSpace(entry.ID)
		if !validCustomProfileID(id) {
			return nil, fmt.Errorf(i18n.T("%s: invalid id %q (use lowercase letters, digits, hyphens, or underscores)", "%s: id %q inválido (use letras minúsculas, números, hífens ou sublinhados)"), label, entry.ID)
		}
		if _, reserved := Lookup(id); reserved || id == "all" || id == "todos" {
			return nil, fmt.Errorf(i18n.T("%s: id %q is reserved for a built-in agent or selector", "%s: id %q é reservado para um agente integrado ou seletor"), label, id)
		}
		if seen[id] {
			return nil, fmt.Errorf(i18n.T("%s: duplicate custom agent id %q", "%s: id personalizado duplicado %q"), label, id)
		}
		seen[id] = true
		name := strings.TrimSpace(entry.Name)
		if name == "" || strings.ContainsRune(name, 0) {
			return nil, fmt.Errorf(i18n.T("%s: name must not be empty", "%s: name não pode estar vazio"), label)
		}
		if strings.TrimSpace(entry.Command) == "" || strings.ContainsRune(entry.Command, 0) {
			return nil, fmt.Errorf(i18n.T("%s: command must not be empty or contain NUL", "%s: command não pode estar vazio nem conter NUL"), label)
		}
		for _, arg := range entry.Args {
			if strings.ContainsRune(arg, 0) {
				return nil, fmt.Errorf(i18n.T("%s: arguments must not contain NUL", "%s: argumentos não podem conter NUL"), label)
			}
		}

		for _, paths := range [][]string{
			entry.WorkspaceSkillDirs,
			entry.GlobalSkillDirs,
			entry.BackupPaths,
			entry.AuthPaths,
		} {
			for _, value := range paths {
				if err := validateCustomPath(value); err != nil {
					return nil, fmt.Errorf(i18n.T("%s: invalid configured path %q: %w", "%s: caminho configurado inválido %q: %w"), label, value, err)
				}
			}
		}

		backupEntries := make([]BackupEntry, 0, len(entry.BackupPaths))
		for _, backupPath := range entry.BackupPaths {
			backupEntries = append(backupEntries, BackupEntry{Path: backupPath})
		}
		profiles = append(profiles, Profile{
			ID:                 id,
			Name:               name,
			Bin:                strings.TrimSpace(entry.Command),
			Args:               append([]string(nil), entry.Args...),
			Custom:             true,
			WorkspaceSkillDirs: append([]string(nil), entry.WorkspaceSkillDirs...),
			GlobalSkillDirs:    append([]string(nil), entry.GlobalSkillDirs...),
			BackupEntries:      backupEntries,
			AuthPaths:          append([]string(nil), entry.AuthPaths...),
		})
	}
	return profiles, nil
}

func validCustomProfileID(id string) bool {
	if id == "" || len(id) > 32 || strings.TrimSpace(id) != id || strings.ToLower(id) != id {
		return false
	}
	for i, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_')) {
			continue
		}
		return false
	}
	return true
}

func validateCustomPath(value string) error {
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsRune(value, 0) ||
		strings.Contains(value, `\`) || strings.HasPrefix(value, "~") || strings.ContainsAny(value, "*?[") ||
		path.IsAbs(value) || filepath.IsAbs(filepath.FromSlash(value)) || hasWindowsVolumePrefix(value) ||
		!filepath.IsLocal(filepath.FromSlash(value)) || path.Clean(value) != value || value == "." {
		return errors.New(i18n.T("paths must be clean, home-relative paths without globs", "os caminhos devem ser relativos ao home, normalizados e sem curingas"))
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New(i18n.T("paths must not contain empty, current, or parent segments", "os caminhos não podem conter segmentos vazios, atuais ou pais"))
		}
	}
	return nil
}

func hasWindowsVolumePrefix(value string) bool {
	return len(value) >= 2 && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) && value[1] == ':'
}
