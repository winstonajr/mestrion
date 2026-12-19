package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/skills"
)

type overlay int

const (
	overlayNone overlay = iota
	overlaySkills
	overlaySessions
	overlayPermission
	overlayPalette
	overlayModel
	overlayAgents
	overlayAgentConfirm
)

type Options struct {
	Cwd             string
	ResumeID        string
	Pick            bool
	Continue        bool
	Model           string
	Mode            string
	Preset          string
	SkipPermissions bool
	Dark            bool
	StartAgent      func(context.Context, agent.Profile) (*acp.Client, error)
	SaveAgent       func(string) error
	DiscoverSkills  func(agent.Profile) []skills.Skill
}

type Model struct {
	profile agent.Profile
	client  *acp.Client
	opts    Options
	presets *skills.Presets

	sessionID string
	title     string
	modelID   string
	models    []acp.Model
	mode      string
	modes     []acp.Mode
	used      int64
	size      int64

	commands   []acp.Command
	allSkills  []skills.Skill
	skillIndex map[string]skills.Skill
	pending    []string
	loaded     map[string]bool

	tr                      *transcript
	vp                      viewport.Model
	input                   textarea.Model
	ready                   bool
	width                   int
	height                  int
	busy                    bool
	failed                  bool
	started                 time.Time
	doneUntil               time.Time
	frame                   int
	quitArm                 bool
	notice                  string
	noticeEnd               time.Time
	sugg                    []acp.Command
	suggIdx                 int
	overlay                 overlay
	pk                      pickerState
	sessions                sessionState
	pal                     paletteState
	mp                      modelPicker
	agents                  agentPicker
	perms                   []acp.PermissionEvent
	switching               bool
	switchAfterPrompt       *agent.Profile
	showSessionsAfterSwitch bool
}

func New(profile agent.Profile, client *acp.Client, opts Options, all []skills.Skill, presets *skills.Presets) *Model {
	ta := textarea.New()
	ta.Placeholder = tr("Describe the task or type / for commands and skills.", "Descreva a tarefa ou digite / para comandos e skills.")
	ta.ShowLineNumbers = false
	ta.SetPromptFunc(2, func(lineIdx int) string {
		if lineIdx == 0 {
			return "❯ "
		}
		return "  "
	})
	ta.CharLimit = 0
	ta.SetHeight(2)
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	ta.FocusedStyle.CursorLine = ta.FocusedStyle.CursorLine.UnsetBackground()
	ta.FocusedStyle.Prompt = styleAccent
	ta.BlurredStyle.Prompt = styleAccent
	ta.FocusedStyle.Placeholder = styleFaint
	ta.BlurredStyle.Placeholder = styleFaint
	ta.Focus()

	idx := make(map[string]skills.Skill, len(all))
	for _, s := range all {
		idx[s.Name] = s
	}
	m := &Model{
		profile:    profile,
		client:     client,
		opts:       opts,
		presets:    presets,
		allSkills:  all,
		skillIndex: idx,
		loaded:     map[string]bool{},
		tr:         newTranscript(opts.Dark),
		input:      ta,
		pk:         newPickerState(),
		sessions:   newSessionState(),
		pal:        newPaletteState(),
		agents:     newAgentPicker(),
	}
	if opts.Preset != "" {
		m.addPending(presets.Get(opts.Preset)...)
	}
	return m
}

type (
	eventMsg struct {
		client *acp.Client
		ev     acp.Event
	}
	eventsClosed struct{ client *acp.Client }
	sessionMsg   struct {
		state  acp.SessionState
		loaded bool
		err    error
	}
	sessionsListMsg struct {
		list []acp.SessionInfo
		err  error
	}
	promptDoneMsg struct {
		res acp.PromptResult
		err error
	}
	opErrMsg        struct{ err error }
	agentStartedMsg struct {
		profile     agent.Profile
		client      *acp.Client
		state       acp.SessionState
		contextSent string
		err         error
	}
	tickMsg      struct{}
	quitResetMsg struct{}
)

func (m *Model) waitEvent() tea.Cmd {
	client := m.client
	ch := client.Events()
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return eventsClosed{client: client}
		}
		return eventMsg{client: client, ev: ev}
	}
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.waitEvent(), textarea.Blink, tick()}
	switch {
	case m.opts.ResumeID != "":
		cmds = append(cmds, m.loadSession(m.opts.ResumeID, m.opts.Cwd))
	case m.opts.Continue || m.opts.Pick:
		cmds = append(cmds, m.listSessions())
	default:
		cmds = append(cmds, m.newSession())
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}
