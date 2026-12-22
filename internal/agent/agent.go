// Package agent holds the per-agent profiles that tell mestrion how to launch
// each ACP agent, where to find its skills, where its state lives for backup,
// and how to normalize the models, modes and config options it exposes.
package agent

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/i18n"
	"github.com/winstonajr/mestrion/internal/skills"
)

// Profile describes one coding agent that speaks the Agent Client Protocol.
type Profile struct {
	ID     string
	Name   string
	Bin    string
	Args   []string
	Custom bool

	// InstallCommand is the shell command that installs the agent CLI or
	// ACP adapter when Bin is missing from PATH.
	InstallCommand string
	// DocsURL is the official setup documentation for the agent or adapter.
	DocsURL string

	// LoginHint is shown when the agent asks for authentication.
	LoginHint string

	// Skill discovery. WorkspaceSkillDirs are directory names looked up at
	// every ancestor of the working directory up to the repository root; a
	// "skills" folder inside each one is scanned. GlobalSkillDirs are paths
	// relative to the user's home directory.
	WorkspaceSkillDirs []string
	GlobalSkillDirs    []string

	// SkipPermissionsArgs are appended to Args when permissions are skipped.
	SkipPermissionsArgs []string
	// SkipPermissionsConfig are session config options applied right after a
	// session starts when permissions are skipped (for example Copilot's
	// allow_all).
	SkipPermissionsConfig map[string]string

	// ConfigOptions selects models and modes through session/set_config_option
	// instead of session/set_model and session/set_mode. OpenCode and Claude
	// expose model selection only as config options.
	ConfigOptions bool

	// BackupEntries lists the home-relative files and directories that hold
	// the agent's configuration, skills and session history.
	BackupEntries []BackupEntry
	// AuthPaths lists home-relative files with tokens or credentials. They
	// are skipped unless the backup explicitly includes authentication.
	AuthPaths []string
	// MCPConfigPaths lists home-relative MCP configuration files checked
	// by doctor without modifying them.
	MCPConfigPaths []string
}

// BackupEntry is one file or directory to archive, relative to the user's
// home directory.
type BackupEntry struct {
	Path string
	// Skip lists path prefixes relative to Path that are caches, logs or
	// binaries rather than user state.
	Skip []string
	// SQLite snapshots .db files through the sqlite3 CLI when available so
	// the copy is consistent even if the agent is running.
	SQLite bool
}

// SharedBackupEntries are home-relative state shared by several agents.
var SharedBackupEntries = []BackupEntry{
	{Path: ".agents/skills"},
}

// All returns the built-in profiles ordered from most to least used.
func All() []Profile {
	return []Profile{Claude(), Codex(), Gemini(), OpenCode(), Copilot(), Cursor(), Cline()}
}

// AllWith returns built-in profiles followed by the configured custom profiles.
func AllWith(custom []Profile) []Profile {
	all := append([]Profile(nil), All()...)
	return append(all, custom...)
}

// Default returns the first installed profile in preference order, or the
// top-ranked one when none of the binaries are on PATH.
func Default() Profile {
	for _, p := range All() {
		if p.Installed() {
			return p
		}
	}
	return All()[0]
}

// Installed reports whether the agent binary is on PATH.
func (p Profile) Installed() bool {
	bin := p.Bin
	if bin == "" {
		return false
	}
	_, err := exec.LookPath(bin)
	return err == nil
}

// Names lists the canonical profile IDs in ranking order.
func Names() []string {
	all := All()
	names := make([]string, len(all))
	for i, p := range all {
		names[i] = p.ID
	}
	return names
}

// Summary lists the profiles in ranking order, marking the ones whose binary
// is missing from PATH, for use in CLI help and error messages.
func Summary() string {
	return SummaryWith(nil)
}

// SummaryWith lists built-in and custom profiles for CLI guidance.
func SummaryWith(custom []Profile) string {
	all := AllWith(custom)
	parts := make([]string, len(all))
	for i, p := range all {
		parts[i] = p.ID
		if !p.Installed() {
			parts[i] += i18n.T(" (not installed)", " (não instalado)")
		}
	}
	return strings.Join(parts, ", ")
}

// Lookup resolves an agent ID (or an accepted alias) to its profile. An empty
// ID resolves to the default profile.
func Lookup(id string) (Profile, bool) {
	if strings.TrimSpace(id) == "" {
		return Default(), true
	}
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude", "claude-code", "claude-agent-acp", "cc":
		return Claude(), true
	case "codex", "codex-acp", "cx":
		return Codex(), true
	case "gemini", "agy", "antigravity", "gm":
		return Gemini(), true
	case "copilot", "github-copilot", "cp":
		return Copilot(), true
	case "opencode", "oc":
		return OpenCode(), true
	case "cursor", "cursor-cli", "cur":
		return Cursor(), true
	case "cline", "cl":
		return Cline(), true
	}
	return Profile{}, false
}

// LookupWith resolves a built-in agent or a configured custom profile.
func LookupWith(id string, custom []Profile) (Profile, bool) {
	if profile, ok := Lookup(id); ok {
		return profile, true
	}
	id = strings.TrimSpace(id)
	for _, profile := range custom {
		if strings.EqualFold(id, profile.ID) {
			return profile, true
		}
	}
	return Profile{}, false
}

// LaunchArgs builds the argv for the agent, optionally skipping permissions.
func (p Profile) LaunchArgs(skipPermissions bool) []string {
	args := append([]string(nil), p.Args...)
	if skipPermissions {
		args = append(args, p.SkipPermissionsArgs...)
	}
	return args
}

// SkillRoots lists the skill directories for this agent, highest priority
// first, mirroring the agent's own lookup order.
func (p Profile) SkillRoots(cwd, home string) []string {
	global := make([]string, len(p.GlobalSkillDirs))
	for i, d := range p.GlobalSkillDirs {
		global[i] = filepath.Join(home, filepath.FromSlash(d))
	}
	return skills.Roots(cwd, p.WorkspaceSkillDirs, global)
}

// SetModel switches the model for the session.
func (p Profile) SetModel(ctx context.Context, c *acp.Client, sessionID, modelID string) error {
	if p.ConfigOptions {
		return c.SetConfigOption(ctx, sessionID, "model", modelID)
	}
	return c.SetModel(ctx, sessionID, modelID)
}

// SetMode switches the mode for the session.
func (p Profile) SetMode(ctx context.Context, c *acp.Client, sessionID, modeID string) error {
	if p.ConfigOptions {
		return c.SetConfigOption(ctx, sessionID, "mode", modeID)
	}
	return c.SetMode(ctx, sessionID, modeID)
}

// ApplySkipPermissions sets the profile's permission config options on a
// session started with permissions skipped.
func (p Profile) ApplySkipPermissions(ctx context.Context, c *acp.Client, sessionID string) error {
	for id, value := range p.SkipPermissionsConfig {
		if err := c.SetConfigOption(ctx, sessionID, id, value); err != nil {
			return err
		}
	}
	return nil
}

// State is the normalized model/mode catalog for a session, as shown by the
// UI regardless of which agent exposed it.
type State struct {
	Models       []acp.Model
	CurrentModel string
	Modes        []acp.Mode
	CurrentMode  string
}

// Normalize maps a session/new or session/load result to the UI state.
// Some agents report models and modes at the top level (Gemini, Copilot);
// others only expose them as session config options (OpenCode).
func (p Profile) Normalize(st acp.SessionState) State {
	var out State
	if st.Models != nil {
		out.Models = dedupeModels(st.Models.AvailableModels)
		out.CurrentModel = st.Models.CurrentModelID
	}
	if st.Modes != nil {
		out.Modes = st.Modes.AvailableModes
		out.CurrentMode = st.Modes.CurrentModeID
	}
	for _, o := range st.ConfigOptions {
		switch optionCategory(o) {
		case "model":
			if len(out.Models) == 0 {
				out.Models = modelsFromOption(o)
				out.CurrentModel = o.CurrentValue
			}
		case "mode":
			if len(out.Modes) == 0 {
				out.Modes = modesFromOption(o)
				out.CurrentMode = o.CurrentValue
			}
		}
	}
	return out
}

// ApplyConfig folds a config_option_update into the current UI state.
func (p Profile) ApplyConfig(cur State, opts []acp.ConfigOption) State {
	var modelOpt, modeOpt *acp.ConfigOption
	var level string
	for i := range opts {
		o := &opts[i]
		switch optionCategory(*o) {
		case "model":
			modelOpt = o
		case "thought_level":
			level = o.CurrentValue
		case "mode":
			modeOpt = o
		}
	}
	if modelOpt != nil {
		if p.ConfigOptions {
			if len(modelOpt.Options) > 0 {
				cur.Models = modelsFromOption(*modelOpt)
			}
			cur.CurrentModel = modelOpt.CurrentValue
		} else {
			// Gemini reports the model family ("gemini-4-neon") in the config
			// option and the reasoning level ("high") separately, while the
			// real model IDs are "gemini-4-neon-high". Codex uses variant IDs
			// such as "gpt-6-luna[high]".
			id := modelOpt.CurrentValue
			if !hasModel(cur.Models, id) && level != "" {
				for _, candidate := range []string{id + "-" + level, id + "[" + strings.ToLower(level) + "]"} {
					if hasModel(cur.Models, candidate) {
						id = candidate
						break
					}
				}
			}
			if hasModel(cur.Models, id) || len(cur.Models) == 0 {
				cur.CurrentModel = id
			}
		}
	}
	if modeOpt != nil {
		if p.ConfigOptions && len(modeOpt.Options) > 0 {
			cur.Modes = modesFromOption(*modeOpt)
		}
		cur.CurrentMode = modeOpt.CurrentValue
	}
	return cur
}

func optionCategory(o acp.ConfigOption) string {
	if o.Category != "" {
		return o.Category
	}
	switch o.ID {
	case "model", "mode", "thought_level":
		return o.ID
	}
	return ""
}

func dedupeModels(models []acp.Model) []acp.Model {
	seen := make(map[string]bool, len(models))
	out := make([]acp.Model, 0, len(models))
	for _, m := range models {
		if m.ModelID == "" || seen[m.ModelID] {
			continue
		}
		seen[m.ModelID] = true
		out = append(out, m)
	}
	return out
}

func modelsFromOption(o acp.ConfigOption) []acp.Model {
	out := make([]acp.Model, 0, len(o.Options))
	seen := map[string]bool{}
	for _, opt := range o.Options {
		if opt.Value == "" || seen[opt.Value] {
			continue
		}
		seen[opt.Value] = true
		name := opt.Name
		if name == "" {
			name = opt.Value
		}
		out = append(out, acp.Model{ModelID: opt.Value, Name: name})
	}
	return out
}

func modesFromOption(o acp.ConfigOption) []acp.Mode {
	out := make([]acp.Mode, 0, len(o.Options))
	for _, opt := range o.Options {
		if opt.Value == "" {
			continue
		}
		name := opt.Name
		if name == "" {
			name = opt.Value
		}
		out = append(out, acp.Mode{ID: opt.Value, Name: name, Description: opt.Description})
	}
	return out
}

func hasModel(models []acp.Model, id string) bool {
	for _, m := range models {
		if m.ModelID == id {
			return true
		}
	}
	return false
}
