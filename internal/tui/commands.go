package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/winstonajr/mestrion/internal/acp"
)

type action struct {
	slash string
	title string
	keys  string
	run   func(*Model) tea.Cmd
}

func (m *Model) modeLabel(id string) string {
	switch id {
	case "default":
		return tr("Ask", "Perguntar")
	case "accept-edits":
		return tr("Accept edits", "Aceitar edições")
	case "auto":
		return tr("Auto", "Automático")
	case "plan":
		return tr("Plan", "Planejar")
	}
	for _, md := range m.modes {
		if md.ID == id && md.Name != "" {
			return md.Name
		}
	}
	return id
}

func (m *Model) actions() []action {
	acts := []action{
		{"agent", tr("Switch agent", "Trocar agente"), "ctrl+g", func(m *Model) tea.Cmd { m.openAgentPicker(false); return nil }},
		{"model", tr("Switch model", "Trocar modelo"), "ctrl+l", (*Model).openModelPicker},
		{"skills", tr("Attach skills", "Anexar skills"), "ctrl+s", func(m *Model) tea.Cmd { m.openPicker(); return nil }},
		{tr("sessions", "sessoes"), tr("Resume session", "Retomar sessão"), "ctrl+r", (*Model).openSessions},
		{tr("new", "novo"), tr("New session", "Nova sessão"), "ctrl+n", (*Model).resetSession},
	}
	for _, md := range m.modes {
		id := md.ID
		acts = append(acts, action{"", tr("Mode: ", "Modo: ") + m.modeLabel(id), "shift+tab", func(m *Model) tea.Cmd { return m.setMode(id) }})
	}
	return append(acts,
		action{tr("thoughts", "pensamentos"), tr("Show or hide thinking", "Mostrar ou ocultar pensamentos"), "ctrl+t", func(m *Model) tea.Cmd { m.toggleThoughts(); return nil }},
		action{tr("outputs", "saidas"), tr("Show or hide tool outputs", "Mostrar ou ocultar saídas das ferramentas"), "ctrl+o", func(m *Model) tea.Cmd { m.toggleOutput(); return nil }},
		action{"", tr("Quit", "Sair"), "ctrl+d", func(*Model) tea.Cmd { return tea.Quit }},
	)
}

func (m *Model) localCommands() []acp.Command {
	var out []acp.Command
	for _, a := range m.actions() {
		if a.slash != "" {
			out = append(out, acp.Command{Name: a.slash, Description: a.title})
		}
	}
	out = append(out, acp.Command{Name: "modelo", Description: tr("Switch model", "Trocar modelo")})
	out = append(out, acp.Command{Name: "agente", Description: tr("Switch agent", "Trocar agente")})
	return out
}

func (m *Model) isLocal(name string) bool {
	for _, a := range m.actions() {
		if a.slash == name || (a.slash == "model" && name == "modelo") || (a.slash == "agent" && name == "agente") {
			return true
		}
	}
	return false
}

func (m *Model) toggleThoughts() {
	m.tr.showThought = !m.tr.showThought
	m.tr.invalidate()
	m.refresh()
}

func (m *Model) toggleOutput() {
	m.tr.showOutput = !m.tr.showOutput
	m.tr.invalidate()
	m.refresh()
}

func (m *Model) openSessions() tea.Cmd {
	if m.busy {
		m.flash(tr("Wait for the turn to finish before switching sessions.", "Aguarde o turno terminar para trocar de sessão."))
		return nil
	}
	return m.listSessions()
}
