package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type shortcut struct {
	keys   string
	action string
}

func shortcutEntries() []shortcut {
	return []shortcut{
		{"Enter", tr("Send the message", "Enviar a mensagem")},
		{"Alt+Enter", tr("Insert a new line", "Inserir uma nova linha")},
		{"Esc", tr("Close overlays; otherwise clear suggestions or cancel the turn", "Fechar sobreposições; caso contrário, limpar sugestões ou cancelar o turno")},
		{"Ctrl+R", tr("Open the session picker", "Abrir o seletor de sessões")},
		{"Ctrl+N", tr("Start a new session", "Iniciar uma nova sessão")},
		{"Ctrl+K", tr("Open the command palette", "Abrir a paleta de comandos")},
		{"Ctrl+G", tr("Open the agent picker", "Abrir o seletor de agentes")},
		{"Ctrl+L", tr("Open the model picker", "Abrir o seletor de modelos")},
		{"Ctrl+S", tr("Open the skills picker", "Abrir o seletor de skills")},
		{"Shift+Tab", tr("Cycle the agent mode, when supported", "Alternar o modo do agente, quando disponível")},
		{"Ctrl+T", tr("Show or hide thinking", "Mostrar ou ocultar pensamentos")},
		{"Ctrl+O", tr("Show or hide tool output", "Mostrar ou ocultar saídas das ferramentas")},
		{"PgUp / PgDn", tr("Scroll the transcript (mouse wheel also works)", "Rolar a transcrição (a roda do mouse também funciona)")},
		{"Ctrl+C", tr("Clear input or cancel; press again to quit", "Limpar a entrada ou cancelar; pressione novamente para sair")},
		{"Ctrl+D", tr("Quit when the input is empty", "Sair quando a entrada estiver vazia")},
	}
}

func (m *Model) updateShortcuts(msg tea.KeyMsg) {
	switch msg.String() {
	case "esc":
		m.closeOverlay()
	case "up", "ctrl+p", "k":
		m.shortcutsOffset = max(m.shortcutsOffset-1, 0)
	case "down", "ctrl+n", "j":
		m.shortcutsOffset = min(m.shortcutsOffset+1, len(shortcutEntries())-1)
	case "pgup":
		m.shortcutsOffset = max(m.shortcutsOffset-max(m.vp.Height-3, 1), 0)
	case "pgdown":
		m.shortcutsOffset = min(m.shortcutsOffset+max(m.vp.Height-3, 1), len(shortcutEntries())-1)
	}
}

func (m *Model) viewShortcuts(w, h int) string {
	inner := panelWidth(w)
	entries := shortcutEntries()
	showPrecedence := h >= 7
	showHelp := h >= 5
	visible := max(h-3-boolInt(showPrecedence)-boolInt(showHelp), 1)
	maxOffset := max(len(entries)-visible, 0)
	m.shortcutsOffset = min(m.shortcutsOffset, maxOffset)

	rows := make([]string, 0, visible)
	for i := m.shortcutsOffset; i < min(m.shortcutsOffset+visible, len(entries)); i++ {
		item := entries[i]
		keyWidth := min(16, max(inner/3, 8))
		key := ansi.Truncate(item.keys, keyWidth, "…")
		gap := max(keyWidth-lipgloss.Width(key)+2, 1)
		line := styleKey.Render(key) + strings.Repeat(" ", gap) + styleMuted.Render(item.action)
		rows = append(rows, ansi.Truncate(line, max(inner-2, 1), "…"))
	}
	if len(rows) == 0 {
		rows = append(rows, "")
	}

	title := headerLine("  "+styleTitle.Render(tr("Keyboard shortcuts", "Atalhos do teclado")),
		styleMuted.Render(fmt.Sprintf("%d/%d", m.shortcutsOffset+1, maxOffset+1)), inner)
	content := []string{title}
	if showPrecedence {
		content = append(content, ansi.Truncate("  "+styleFaint.Render(tr("Overlay-specific hints take precedence.", "As dicas específicas de cada sobreposição têm prioridade.")), max(inner-2, 1), "…"))
	}
	content = append(content, strings.Join(rows, "\n"))
	if showHelp {
		content = append(content, ansi.Truncate("  "+keyHints("up/down", tr("scroll", "rolar"), "esc", tr("close", "fechar")), max(inner-2, 1), "…"))
	}
	rendered := stylePanel.Width(inner + 4).Render(strings.Join(content, "\n"))
	if strings.Count(rendered, "\n")+1 > h {
		lines := strings.Split(rendered, "\n")
		rendered = strings.Join(lines[:h], "\n")
	}
	return rendered
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
