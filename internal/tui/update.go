package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil
	case eventBatchMsg:
		if msg.client != m.client {
			return m, nil
		}
		for _, ev := range msg.events {
			m.handleEvent(ev)
		}
		m.refresh()
		return m, m.waitEvent()
	case eventsClosed:
		if msg.client != m.client {
			return m, nil
		}
		return m, nil
	case sessionMsg:
		return m, m.handleSession(msg)
	case sessionsListMsg:
		return m, m.handleSessionsList(msg)
	case promptDoneMsg:
		m.busy = false
		m.tr.finalize()
		switch {
		case msg.err != nil:
			m.failed = true
			m.tr.error(tr("Turn error: ", "Erro no turno: ") + msg.err.Error())
		case msg.res.StopReason == "cancelled":
			m.tr.info(tr("Turn cancelled.", "Turno cancelado."))
		default:
			m.doneUntil = time.Now().Add(3 * time.Second)
			if msg.res.StopReason != "" && msg.res.StopReason != "end_turn" {
				m.tr.info(tr("Turn ended: ", "Turno encerrado: ") + msg.res.StopReason)
			}
		}
		m.notice = ""
		m.refresh()
		if m.switchAfterPrompt != nil {
			profile := *m.switchAfterPrompt
			m.switchAfterPrompt = nil
			return m, m.startAgent(profile)
		}
		return m, nil
	case agentStartedMsg:
		return m, m.finishAgentSwitch(msg)
	case updateCheckMsg:
		if msg.err != nil {
			m.tr.info(trf("Automatic update check failed: %v", "Falha ao verificar atualizações automaticamente: %v", msg.err))
			m.refresh()
		} else if msg.latest != "" {
			m.flash(trf("Mestrion %s was installed automatically; restart to use it.", "Mestrion %s foi instalado automaticamente; reinicie para usá-lo.", msg.latest))
		}
		return m, nil
	case opErrMsg:
		if msg.err != nil {
			m.tr.error(msg.err.Error())
			m.refresh()
		}
		return m, nil
	case tickMsg:
		m.frame++
		if m.notice != "" && !m.quitArm && time.Now().After(m.noticeEnd) {
			m.notice = ""
		}
		return m, tick()
	case quitResetMsg:
		m.quitArm = false
		m.notice = ""
		return m, nil
	case tea.MouseMsg:
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *Model) handleEvent(ev acp.Event) {
	switch ev := ev.(type) {
	case acp.UpdateEvent:
		if ev.SessionID != "" && m.sessionID != "" && ev.SessionID != m.sessionID {
			return
		}
		m.applyUpdate(ev.Update)
	case acp.PermissionEvent:
		if m.opts.SkipPermissions {
			m.autoApprove(ev)
			break
		}
		if len(m.perms) == 0 {
			m.permissionIndex = defaultPermissionIndex(ev.Params.Options)
		}
		m.perms = append(m.perms, ev)
		m.overlay = overlayPermission
		m.input.Blur()
		m.layout()
	case acp.ExitEvent:
		m.busy = false
		m.failed = true
		text := trf("Agent %s closed the connection.", "O agente %s encerrou a conexão.", m.profile.Name)
		if ev.Err != nil {
			text += " " + ev.Err.Error()
		}
		m.tr.error(text)
	}
}

// autoApprove answers a permission request without asking, used when the user
// started mestrion with --dangerously-skip-permissions.
func (m *Model) autoApprove(ev acp.PermissionEvent) {
	id := ""
	for _, o := range ev.Params.Options {
		if o.Kind == "allow_once" {
			id = o.OptionID
			break
		}
	}
	if id == "" {
		for _, o := range ev.Params.Options {
			if strings.HasPrefix(o.Kind, "allow") {
				id = o.OptionID
				break
			}
		}
	}
	var err error
	if id == "" {
		err = m.client.CancelPermission(ev.ID)
	} else {
		err = m.client.SelectPermission(ev.ID, id)
	}
	if err != nil {
		m.tr.error(tr("Failed to approve permission: ", "Falha ao aprovar permissão: ") + err.Error())
	}
}

func (m *Model) applyUpdate(u acp.SessionUpdate) {
	switch u.Kind {
	case "available_commands_update":
		m.commands = u.AvailableCommands
	case "config_option_update":
		m.applyConfig(u.ConfigOptions)
	case "current_mode_update":
		m.mode = u.CurrentModeID
	case "session_info_update":
		if u.Title != "" {
			m.title = u.Title
		}
	case "usage_update":
		m.used, m.size = u.Used, u.Size
	default:
		m.tr.apply(u)
	}
}

func (m *Model) applyConfig(opts []acp.ConfigOption) {
	st := m.profile.ApplyConfig(agent.State{
		Models:       m.models,
		CurrentModel: m.modelID,
		Modes:        m.modes,
		CurrentMode:  m.mode,
	}, opts)
	m.models, m.modelID = st.Models, st.CurrentModel
	m.modes, m.mode = st.Modes, st.CurrentMode
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.handleCtrlC()
	}
	if m.overlay != overlayNone {
		var cmd tea.Cmd
		switch m.overlay {
		case overlaySkills:
			cmd = m.updatePicker(msg)
		case overlaySessions:
			cmd = m.updateSessions(msg)
		case overlayPermission:
			cmd = m.updatePermission(msg)
		case overlayPalette:
			cmd = m.updatePalette(msg)
		case overlayModel:
			cmd = m.updateModelPicker(msg)
		case overlayAgents:
			cmd = m.updateAgentPicker(msg)
		case overlayAgentConfirm:
			cmd = m.updateAgentConfirm(msg)
		case overlayThemes:
			m.updateThemePicker(msg)
		case overlayShortcuts:
			m.updateShortcuts(msg)
		}
		m.layout()
		return m, cmd
	}

	switch msg.String() {
	case "ctrl+d":
		if strings.TrimSpace(m.input.Value()) == "" {
			return m, tea.Quit
		}
	case "esc":
		if len(m.sugg) > 0 {
			m.sugg = nil
			m.layout()
			return m, nil
		}
		if m.busy {
			m.cancelTurn()
		}
		return m, nil
	case "ctrl+k":
		m.openPalette()
		return m, nil
	case "ctrl+g":
		m.openAgentPicker(false)
		return m, nil
	case "ctrl+l":
		return m, m.openModelPicker()
	case "ctrl+s":
		m.openPicker()
		return m, nil
	case "ctrl+r":
		return m, m.openSessions()
	case "ctrl+n":
		return m, m.resetSession()
	case "ctrl+t":
		m.toggleThoughts()
		return m, nil
	case "ctrl+o":
		m.toggleOutput()
		return m, nil
	case "shift+tab":
		return m, m.cycleMode()
	case "pgup":
		m.vp.HalfPageUp()
		return m, nil
	case "pgdown":
		m.vp.HalfPageDown()
		return m, nil
	case "tab":
		if len(m.sugg) > 0 {
			m.completeSuggestion()
		}
		return m, nil
	case "up", "down":
		if len(m.sugg) > 0 {
			if msg.String() == "up" {
				m.suggIdx = (m.suggIdx - 1 + len(m.sugg)) % len(m.sugg)
			} else {
				m.suggIdx = (m.suggIdx + 1) % len(m.sugg)
			}
			return m, nil
		}
	case "enter":
		if len(m.sugg) > 0 {
			m.completeSuggestion()
			return m, nil
		}
		return m, m.submit()
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.updateSuggestions()
	m.layout()
	return m, cmd
}

func (m *Model) handleCtrlC() (tea.Model, tea.Cmd) {
	if m.overlay == overlayPermission {
		return m, m.answerPermission("")
	}
	if m.overlay != overlayNone {
		m.closeOverlay()
		return m, nil
	}
	if m.busy {
		m.cancelTurn()
		return m, nil
	}
	if m.input.Value() != "" {
		m.input.Reset()
		m.updateSuggestions()
		m.layout()
		return m, nil
	}
	if m.quitArm {
		return m, tea.Quit
	}
	m.quitArm = true
	m.notice = tr("Press ctrl+c again to quit.", "Pressione ctrl+c de novo para sair.")
	return m, tea.Tick(2*time.Second, func(time.Time) tea.Msg { return quitResetMsg{} })
}

func (m *Model) flash(s string) {
	m.notice = s
	m.noticeEnd = time.Now().Add(4 * time.Second)
}

func (m *Model) cancelTurn() {
	if m.sessionID == "" {
		return
	}
	if err := m.client.Cancel(m.sessionID); err != nil {
		m.tr.error(tr("Failed to cancel: ", "Falha ao cancelar: ") + err.Error())
	}
	m.notice = tr("Cancelling…", "Cancelando…")
}

func (m *Model) cycleMode() tea.Cmd {
	if len(m.modes) == 0 {
		return nil
	}
	next := m.modes[0].ID
	for i, md := range m.modes {
		if md.ID == m.mode {
			next = m.modes[(i+1)%len(m.modes)].ID
		}
	}
	m.flash(tr("Mode: ", "Modo: ") + m.modeLabel(next))
	return m.setMode(next)
}

func (m *Model) closeOverlay() {
	m.overlay = overlayNone
	m.input.Focus()
	m.layout()
}
