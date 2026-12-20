// Package app is the composition root: it wires the ACP client, agent
// profile, skills, presets and TUI together.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/skills"
	"github.com/winstonajr/mestrion/internal/tui"
)

// Config holds the runtime configuration assembled by the CLI layer.
type Config struct {
	Cwd             string
	Home            string
	Profile         agent.Profile
	CustomProfiles  []agent.Profile
	Bin             string
	SkipPermissions bool
	ListSkills      bool
	Stdout          io.Writer
	TUI             tui.Options
}

// Run starts the ACP agent and runs the terminal interface until it exits.
func Run(ctx context.Context, cfg Config) (retErr error) {
	all := skills.Discover(cfg.Profile.SkillRoots(cfg.Cwd, cfg.Home))

	if cfg.ListSkills {
		out := cfg.Stdout
		if out == nil {
			out = os.Stdout
		}
		for _, s := range all {
			if _, err := fmt.Fprintf(out, "%-32s %s\n", s.Name, s.Description); err != nil {
				return fmt.Errorf(i18n.T("write skill list: %w", "gravar lista de skills: %w"), err)
			}
		}
		return nil
	}

	presetsPath, err := skills.PresetsPath()
	if err != nil {
		return err
	}
	presets, err := skills.LoadPresets(presetsPath)
	if err != nil {
		return err
	}
	if cfg.TUI.Preset != "" && presets.Get(cfg.TUI.Preset) == nil {
		return fmt.Errorf(i18n.T("preset %q does not exist (available: %s)", "preset %q não existe (existentes: %s)"), cfg.TUI.Preset, strings.Join(presets.Names(), ", "))
	}

	bin := cfg.Profile.Bin
	if cfg.Bin != "" {
		bin = cfg.Bin
	}
	client, err := acp.Start(ctx, bin, cfg.Profile.LaunchArgs(cfg.SkipPermissions), nil)
	if err != nil {
		return err
	}
	defer func() {
		if err := client.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("close agent connection: %w", "fechar conexão do agente: %w"), err))
		}
	}()

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := client.Initialize(initCtx); err != nil {
		return fmt.Errorf(i18n.T("handshake with %s: %w", "handshake com %s: %w"), cfg.Profile.Name, err)
	}

	opts := cfg.TUI
	opts.Cwd = cfg.Cwd
	opts.CustomProfiles = cfg.CustomProfiles
	opts.Dark = lipgloss.HasDarkBackground()
	opts.SkipPermissions = cfg.SkipPermissions
	if opts.Theme == "" {
		opts.Theme, err = agent.LoadTheme(cfg.Home)
		if err != nil {
			return err
		}
	}
	opts.StartAgent = func(_ context.Context, profile agent.Profile) (*acp.Client, error) {
		bin := profile.Bin
		if cfg.Bin != "" {
			bin = cfg.Bin
		}
		return acp.Start(ctx, bin, profile.LaunchArgs(cfg.SkipPermissions), nil)
	}
	opts.SaveAgent = func(id string) error {
		return agent.SaveLastUsed(cfg.Home, id)
	}
	opts.SaveTheme = func(id string) error {
		return agent.SaveTheme(cfg.Home, id)
	}
	opts.DiscoverSkills = func(profile agent.Profile) []skills.Skill {
		return skills.Discover(profile.SkillRoots(cfg.Cwd, cfg.Home))
	}
	prog := tea.NewProgram(tui.New(cfg.Profile, client, opts, all, presets), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := prog.Run(); err != nil {
		return fmt.Errorf(i18n.T("interface: %w", "interface: %w"), err)
	}
	return nil
}
