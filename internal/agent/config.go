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

// SaveLastUsed atomically updates the last_agent key, preserving other settings.
func SaveLastUsed(home, id string) error {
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
	value, err := json.Marshal(id)
	if err != nil {
		return fmt.Errorf(i18n.T("encode last agent: %w", "codificar último agente: %w"), err)
	}
	settings["last_agent"] = value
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
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf(i18n.T("secure agent config: %w", "proteger configuração do agente: %w"), err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf(i18n.T("write agent config: %w", "gravar configuração do agente: %w"), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf(i18n.T("close agent config: %w", "fechar configuração do agente: %w"), err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf(i18n.T("save agent config: %w", "salvar configuração do agente: %w"), err)
	}
	return nil
}

// Resolve selects an agent in CLI, environment, saved, then installed order.
func Resolve(explicit, envAgent, lastUsed string) (Profile, error) {
	for _, id := range []string{explicit, envAgent} {
		if strings.TrimSpace(id) == "" {
			continue
		}
		profile, ok := Lookup(id)
		if !ok {
			return Profile{}, fmt.Errorf(i18n.T("unknown agent %q (available: %s)", "agente %q desconhecido (disponíveis: %s)"), id, Summary())
		}
		return profile, nil
	}
	if lastUsed != "" {
		profile, ok := Lookup(lastUsed)
		if !ok {
			return Profile{}, fmt.Errorf(i18n.T("saved agent %q is unknown; remove last_agent from config.json", "agente salvo %q é desconhecido; remova last_agent do config.json"), lastUsed)
		}
		if profile.Installed() {
			return profile, nil
		}
	}
	return Default(), nil
}
