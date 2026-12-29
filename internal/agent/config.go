package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winstonajr/mestrion/internal/i18n"
)

const configFile = ".config/mestrion/config.json"

// UserConfig represents the user settings stored in ~/.config/mestrion/config.json.
type UserConfig struct {
	DefaultAgent    string            `json:"default_agent,omitempty"`
	LastAgent       string            `json:"last_agent,omitempty"`
	Language        string            `json:"language,omitempty"`
	Theme           string            `json:"theme,omitempty"`
	UpdateChannel   string            `json:"update_channel,omitempty"`
	UpdateCheck     *bool             `json:"update_check,omitempty"`
	BackupExcludes  []string          `json:"backup_excludes,omitempty"`
	RestoreBehavior string            `json:"restore_behavior,omitempty"`
	Keybindings     map[string]string `json:"keybindings,omitempty"`
}

// ConfigPath returns the path to the user config file for the given home directory.
func ConfigPath(home string) string {
	return filepath.Join(home, filepath.FromSlash(configFile))
}

// LoadUserConfig reads and validates the user config file. A missing file returns
// a zero UserConfig without error.
func LoadUserConfig(home string) (UserConfig, error) {
	path := ConfigPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return UserConfig{}, nil
	}
	if err != nil {
		return UserConfig{}, fmt.Errorf(i18n.T("read user config %s: %w", "ler configuração do usuário %s: %w"), path, err)
	}
	var cfg UserConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return UserConfig{}, fmt.Errorf(i18n.T("decode user config %s: %w", "decodificar configuração do usuário %s: %w"), path, err)
	}
	if err := ValidateUserConfig(cfg); err != nil {
		return UserConfig{}, fmt.Errorf(i18n.T("invalid user config %s: %w", "configuração do usuário inválida %s: %w"), path, err)
	}
	return cfg, nil
}

// ValidateUserConfig checks supported values and structure in UserConfig.
func ValidateUserConfig(cfg UserConfig) error {
	if lang := strings.TrimSpace(cfg.Language); lang != "" {
		normalized := strings.ToLower(strings.ReplaceAll(lang, "_", "-"))
		switch normalized {
		case "en", "pt", "pt-br", "es", "es-es":
		default:
			return fmt.Errorf(i18n.T("unsupported language %q (available: en, pt-BR, es)", "idioma %q não suportado (disponíveis: en, pt-BR, es)"), cfg.Language)
		}
	}
	if ch := strings.TrimSpace(cfg.UpdateChannel); ch != "" {
		switch strings.ToLower(ch) {
		case "stable", "beta":
		default:
			return fmt.Errorf(i18n.T("unsupported update_channel %q (available: stable, beta)", "update_channel %q não suportado (disponíveis: stable, beta)"), cfg.UpdateChannel)
		}
	}
	if rb := strings.TrimSpace(cfg.RestoreBehavior); rb != "" {
		switch strings.ToLower(rb) {
		case "merge", "overwrite", "backup-existing":
		default:
			return fmt.Errorf(i18n.T("unsupported restore_behavior %q (available: merge, overwrite, backup-existing)", "restore_behavior %q não suportado (disponíveis: merge, overwrite, backup-existing)"), cfg.RestoreBehavior)
		}
	}
	for i, pattern := range cfg.BackupExcludes {
		if strings.TrimSpace(pattern) == "" {
			return fmt.Errorf(i18n.T("backup_excludes[%d] must not be empty", "backup_excludes[%d] não pode ser vazio"), i)
		}
	}
	for action, key := range cfg.Keybindings {
		if strings.TrimSpace(action) == "" {
			return errors.New(i18n.T("keybindings action name must not be empty", "nome da ação em keybindings não pode ser vazio"))
		}
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf(i18n.T("keybindings[%q] must not be empty", "keybindings[%q] não pode ser vazio"), action)
		}
	}
	return nil
}

// EffectiveAgent returns default_agent when set, falling back to last_agent.
func (c UserConfig) EffectiveAgent() string {
	if id := strings.TrimSpace(c.DefaultAgent); id != "" {
		return id
	}
	return strings.TrimSpace(c.LastAgent)
}

// LoadLastUsed reads the most recently launched agent ID from the user config.
func LoadLastUsed(home string) (string, error) {
	data, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(configFile)))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf(i18n.T("read agent config: %w", "ler configuração do agente: %w"), err)
	}
	var config struct {
		LastAgent string `json:"last_agent"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return "", fmt.Errorf(i18n.T("decode agent config: %w", "decodificar configuração do agente: %w"), err)
	}
	return config.LastAgent, nil
}

// LoadTheme reads the saved terminal theme ID from the user config.
func LoadTheme(home string) (string, error) {
	data, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(configFile)))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf(i18n.T("read theme config: %w", "ler configuração do tema: %w"), err)
	}
	var config struct {
		Theme string `json:"theme"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return "", fmt.Errorf(i18n.T("decode theme config: %w", "decodificar configuração do tema: %w"), err)
	}
	return config.Theme, nil
}

// SaveLastUsed atomically updates the last_agent key, preserving other settings.
func SaveLastUsed(home, id string) error {
	return saveConfigValue(home, "last_agent", id)
}

// SaveTheme atomically updates the theme key, preserving other settings.
func SaveTheme(home, id string) error {
	return saveConfigValue(home, "theme", id)
}

func saveConfigValue(home, key string, value any) (retErr error) {
	path := filepath.Join(home, filepath.FromSlash(configFile))
	settings := map[string]json.RawMessage{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf(i18n.T("decode agent config: %w", "decodificar configuração do agente: %w"), err)
		}
		if settings == nil {
			settings = map[string]json.RawMessage{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf(i18n.T("read agent config: %w", "ler configuração do agente: %w"), err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf(i18n.T("encode user config value: %w", "codificar valor da configuração: %w"), err)
	}
	settings[key] = encoded
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf(i18n.T("encode agent config: %w", "codificar configuração do agente: %w"), err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf(i18n.T("create agent config directory: %w", "criar diretório de configuração do agente: %w"), err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf(i18n.T("create agent config: %w", "criar configuração do agente: %w"), err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if err := os.Remove(tmpPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("remove temporary agent config: %w", "remover configuração temporária do agente: %w"), err))
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return errors.Join(
			fmt.Errorf(i18n.T("secure agent config: %w", "proteger configuração do agente: %w"), err),
			closeAgentConfig(tmp),
		)
	}
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(
			fmt.Errorf(i18n.T("write agent config: %w", "gravar configuração do agente: %w"), err),
			closeAgentConfig(tmp),
		)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf(i18n.T("close agent config: %w", "fechar configuração do agente: %w"), err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf(i18n.T("save agent config: %w", "salvar configuração do agente: %w"), err)
	}
	return nil
}

func closeAgentConfig(file *os.File) error {
	if err := file.Close(); err != nil {
		return fmt.Errorf(i18n.T("close temporary agent config: %w", "fechar configuração temporária do agente: %w"), err)
	}
	return nil
}

// Resolve selects an agent in CLI, environment, saved, then installed order.
func Resolve(explicit, envAgent, lastUsed string) (Profile, error) {
	return ResolveWith(explicit, envAgent, lastUsed, nil)
}

// ResolveWith includes configured custom profiles while preserving the
// built-in default order when no explicit or saved custom profile is selected.
func ResolveWith(explicit, envAgent, lastUsed string, custom []Profile) (Profile, error) {
	for _, id := range []string{explicit, envAgent} {
		if strings.TrimSpace(id) == "" {
			continue
		}
		profile, ok := LookupWith(id, custom)
		if !ok {
			return Profile{}, fmt.Errorf(i18n.T("unknown agent %q (available: %s)", "agente %q desconhecido (disponíveis: %s)"), id, SummaryWith(custom))
		}
		return profile, nil
	}
	if lastUsed != "" {
		profile, ok := LookupWith(lastUsed, custom)
		if !ok {
			return Profile{}, fmt.Errorf(i18n.T("saved agent %q is unknown; remove last_agent from config.json or define it in agents.yaml", "agente salvo %q é desconhecido; remova last_agent de config.json ou defina-o em agents.yaml"), lastUsed)
		}
		if profile.Installed() {
			return profile, nil
		}
	}
	return Default(), nil
}
