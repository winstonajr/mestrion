package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/winstonajr/mestrion/internal/acp"
)

func (m *Model) updatePermission(msg tea.KeyMsg) tea.Cmd {
	if len(m.perms) == 0 {
		m.closeOverlay()
		return nil
	}
	opts := m.perms[0].Params.Options
	k := msg.String()
	switch k {
	case "esc":
		return m.answerPermission("")
	case "up", "ctrl+p", "k":
		if m.permissionIndex > 0 {
			m.permissionIndex--
		}
		return nil
	case "down", "ctrl+n", "j":
		if m.permissionIndex < len(opts)-1 {
			m.permissionIndex++
		}
		return nil
	}
	if optionID, ok := permissionChoice(opts, m.permissionIndex, k); ok {
		return m.answerPermission(optionID)
	}
	return nil
}

func defaultPermissionIndex(opts []acp.PermissionOption) int {
	for i, option := range opts {
		if option.Kind == "allow_once" {
			return i
		}
	}
	return 0
}

func permissionChoice(opts []acp.PermissionOption, selected int, key string) (string, bool) {
	switch key {
	case "enter":
		if selected >= 0 && selected < len(opts) {
			return opts[selected].OptionID, true
		}
	case "y":
		for _, option := range opts {
			if option.Kind == "allow_once" {
				return option.OptionID, true
			}
		}
	case "n":
		for _, option := range opts {
			if option.Kind == "reject_once" {
				return option.OptionID, true
			}
		}
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			if i := int(key[0] - '1'); i < len(opts) {
				return opts[i].OptionID, true
			}
		}
	}
	return "", false
}

// answerPermission replies to the oldest request; an empty option cancels it.
func (m *Model) answerPermission(optionID string) tea.Cmd {
	if len(m.perms) == 0 {
		m.closeOverlay()
		return nil
	}
	req := m.perms[0]
	m.perms = m.perms[1:]
	m.permissionIndex = 0
	if len(m.perms) > 0 {
		m.permissionIndex = defaultPermissionIndex(m.perms[0].Params.Options)
	}
	var err error
	if optionID == "" {
		err = m.client.CancelPermission(req.ID)
	} else {
		err = m.client.SelectPermission(req.ID, optionID)
	}
	if len(m.perms) == 0 {
		m.closeOverlay()
	}
	if err != nil {
		return func() tea.Msg { return opErrMsg{err} }
	}
	return nil
}

func (m *Model) viewPermission(w, h int) string {
	inner := panelWidth(w)
	req := m.perms[0].Params
	title := strings.ReplaceAll(req.ToolCall.Title, "\n", " ")
	if title == "" {
		title = req.ToolCall.ToolCallID
	}
	head := headerLine("  "+styleWarn.Bold(true).Render(tr("Permission required", "Permissão necessária")), styleMuted.Render(req.ToolCall.Kind), inner)
	lines := []string{head, "  " + ansi.Truncate(title, max(inner-4, 1), "…")}
	opts := req.Options
	visibleRows := max(h-5, 1)
	showMore := len(opts) > visibleRows
	if showMore && visibleRows > 1 {
		visibleRows--
	}
	start := max(m.permissionIndex-visibleRows+1, 0)
	if start+visibleRows > len(opts) {
		start = max(len(opts)-visibleRows, 0)
	}
	end := min(start+visibleRows, len(opts))
	for i := start; i < end; i++ {
		o := opts[i]
		glyph, glyphStyle := "•", styleMuted
		nameStyle := styleBold
		switch {
		case strings.HasPrefix(o.Kind, "allow"):
			glyph, glyphStyle = "✓", styleOK
		case strings.HasPrefix(o.Kind, "reject"):
			glyph, glyphStyle, nameStyle = "✗", styleErr, styleErr
		}
		prefix := "  "
		if i == m.permissionIndex {
			prefix = styleAccent.Render("❯ ")
			if !strings.HasPrefix(o.Kind, "reject") {
				nameStyle = styleSelected
			}
		}
		line := fmt.Sprintf("%s%s %s %s", prefix, styleKey.Render(fmt.Sprintf("%d", i+1)), glyphStyle.Render(glyph), nameStyle.Render(o.Name))
		lines = append(lines, ansi.Truncate("  "+line, max(inner-4, 1), "…"))
	}
	if showMore {
		lines = append(lines, ansi.Truncate(styleFaint.Render(trf("… %d options not visible; use ↑ ↓ to navigate.", "… %d opções não visíveis; use ↑ ↓ para navegar.", len(opts)-visibleRows)), max(inner-2, 1), "…"))
	}
	if h >= 6 {
		help := keyHints("↑ ↓", tr("select", "seleciona"), "enter", tr("confirm", "confirma"), "1-9", tr("choose", "escolhe"), "y", tr("allow once", "permite uma vez"), "n", tr("reject", "rejeita"), "esc", tr("cancel", "cancela"))
		if n := len(m.perms) - 1; n > 0 {
			help += "   " + styleFaint.Render(trf("+%d queued", "+%d na fila", n))
		}
		lines = append(lines, "  "+ansi.Truncate(help, max(inner-4, 1), "…"))
	}
	return stylePanel.BorderForeground(colorSol).Width(inner + 4).Render(strings.Join(lines, "\n"))
}
