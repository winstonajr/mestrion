package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m *Model) inputColor() lipgloss.AdaptiveColor {
	switch m.mood() {
	case moodBusy, moodAsk:
		return colorSol
	case moodErr:
		return colorErr
	}
	return colorAccent
}

func (m *Model) contentWidth() int {
	width := max(m.width, 1)
	gutter := 0
	switch {
	case width >= 40:
		gutter = 2
	case width >= 24:
		gutter = 1
	}
	return min(max(width-2*gutter, 1), 100)
}

func (m *Model) compactLayout() bool {
	return m.width < 64 || m.height < 16
}

func (m *Model) wideLayout() bool {
	return m.width >= 92 && m.height >= 22
}

func (m *Model) headerHeight() int {
	if m.wideLayout() {
		return 2
	}
	return 1
}

func (m *Model) showHints() bool {
	return m.width >= 44 && m.height >= 12
}

func (m *Model) suggestionWindow() (start, count int) {
	if len(m.sugg) == 0 {
		return 0, 0
	}
	reserved := m.headerHeight() + m.input.Height() + m.statusHeight() + 1 + m.composerGapRows()
	if m.showHints() && m.overlay == overlayNone {
		reserved++
	}
	if len(m.pending) > 0 {
		reserved++
	}
	count = min(len(m.sugg), max(m.height-reserved, 0))
	if count == 0 {
		return 0, 0
	}
	start = max(m.suggIdx-count+1, 0)
	if start+count > len(m.sugg) {
		start = len(m.sugg) - count
	}
	return start, count
}

func (m *Model) chromeHeight() int {
	h := m.headerHeight() + m.input.Height() + m.statusHeight()
	if m.showHints() && m.overlay == overlayNone {
		h++
	}
	_, suggestions := m.suggestionWindow()
	h += suggestions
	if len(m.pending) > 0 {
		h++
	}
	return h + m.composerGapRows()
}

func (m *Model) composerGapRows() int {
	if m.height < 12 || m.overlay != overlayNone || len(m.sugg) > 0 || len(m.pending) > 0 {
		return 0
	}
	return 1
}

func (m *Model) statusHeight() int {
	if m.contentWidth() < 64 && (m.modelID != "" || m.mode != "") {
		return 2
	}
	return 1
}

func (m *Model) layout() {
	if m.width == 0 {
		return
	}
	inputHeight := 2
	if m.width < 64 || m.height < 18 {
		inputHeight = 1
	}
	m.input.SetHeight(inputHeight)
	m.input.SetWidth(max(m.contentWidth()-2, 1))
	vh := max(m.height-m.chromeHeight(), 1)
	if !m.ready {
		m.vp = viewport.New(m.contentWidth(), vh)
		m.vp.KeyMap = viewport.KeyMap{}
		m.vp.MouseWheelDelta = 3
		m.ready = true
	} else {
		m.vp.Width, m.vp.Height = m.contentWidth(), vh
	}
	m.tr.setWidth(m.contentWidth())
	m.refresh()
}

// refresh re-renders the transcript, following the bottom only when the user
// has not scrolled up.
func (m *Model) refresh() {
	if !m.ready {
		return
	}
	follow := m.vp.AtBottom()
	// Incremental transcripts make render() cheap when nothing changed, and
	// SetContent (which re-splits every line) is skipped entirely (#111).
	if content := m.tr.render(); content != m.lastContent {
		m.lastContent = content
		m.vp.SetContent(content)
	}
	if follow {
		m.vp.GotoBottom()
	}
}

func (m *Model) View() string {
	if !m.ready {
		return "\n  " + trf("Connecting to %s…", "Conectando ao %s…", m.profile.Name)
	}
	var b strings.Builder
	b.WriteString(m.centerContent(m.header()))
	b.WriteString("\n")
	b.WriteString(m.body())
	b.WriteString("\n")

	start, count := m.suggestionWindow()
	for i := start; i < start+count; i++ {
		s := m.sugg[i]
		prefix := "    "
		name := "/" + s.Name
		if i == m.suggIdx {
			prefix = "  " + styleAccent.Render("❯") + " "
			name = styleSelected.Render(name)
		}
		tag := ""
		switch {
		case m.isLocal(s.Name):
			tag = "  " + styleFaint.Render("mestrion")
		case m.isSkill(s.Name):
			tag = "  " + styleSecondary.Render("skill")
		}
		width := m.contentWidth()
		avail := width - 4 - ansi.StringWidth("/"+s.Name) - lipgloss.Width(tag) - 2
		desc := ansi.Truncate(s.Description, max(avail, 0), "…")
		line := prefix + name + tag + "  " + styleMuted.Render(desc)
		b.WriteString(m.centerContent(ansi.Truncate(line, width, "…")) + "\n")
	}
	if len(m.pending) > 0 {
		names := make([]string, len(m.pending))
		for i, n := range m.pending {
			names[i] = styleAccent.Render(n)
		}
		line := "  " + styleSecondary.Render("◇") + " " + styleMuted.Render("skills") + "  " + strings.Join(names, "  ")
		b.WriteString(m.centerContent(ansi.Truncate(line, m.contentWidth(), "…")) + "\n")
	}
	if m.composerGapRows() > 0 {
		b.WriteString("\n")
	}
	b.WriteString(m.centerContent(m.inputView()))
	b.WriteString("\n")
	b.WriteString(m.centerContent(m.statusLine()))
	if hints := m.hintLine(); hints != "" {
		b.WriteString("\n")
		b.WriteString(m.centerContent(hints))
	}
	return b.String()
}

func (m *Model) inputView() string {
	input := m.input
	prompt := lipgloss.NewStyle().Foreground(m.inputColor()).Bold(true)
	input.FocusedStyle.Prompt = prompt
	input.BlurredStyle.Prompt = prompt
	return input.View()
}

func (m *Model) centerContent(content string) string {
	margin := max((m.width-m.contentWidth())/2, 0)
	if margin == 0 {
		return content
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = strings.Repeat(" ", margin) + line
	}
	return strings.Join(lines, "\n")
}

func (m *Model) body() string {
	h := m.vp.Height
	w := m.contentWidth()
	var content string
	switch m.overlay {
	case overlaySkills:
		content = m.viewPicker(w, h)
	case overlaySessions:
		content = m.viewSessions(w, h)
	case overlayPermission:
		if len(m.perms) > 0 {
			content = m.viewPermission(w, h)
		} else {
			content = m.vp.View()
		}
	case overlayPalette:
		content = m.viewPalette(min(w, 72), h)
	case overlayModel:
		content = m.viewModelPicker(min(w, 80), h)
	case overlayAgents:
		content = m.viewAgentPicker(min(w, 80), h)
	case overlayAgentConfirm:
		content = m.viewAgentConfirm(w, h)
	case overlayThemes:
		content = m.viewThemePicker(w, h)
	case overlayShortcuts:
		content = m.viewShortcuts(w, h)
	default:
		if len(m.tr.entries) == 0 {
			content = lipgloss.Place(w, h, lipgloss.Left, lipgloss.Center, m.welcome(h))
		} else {
			content = m.vp.View()
		}
	}
	return m.centerContent(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content))
}

func (m *Model) welcome(height int) string {
	width := max(m.contentWidth()-2, 1)
	lines := []string{ansi.Truncate(styleTitle.Render(tr("Ready for your next task.", "Pronto para sua próxima tarefa.")), width, "…")}
	if height > 1 {
		lines = append(lines, ansi.Truncate(styleMuted.Render(tr("Type a request below, or / for commands and skills.", "Digite uma tarefa abaixo ou / para comandos e skills.")), width, "…"))
	}
	if m.sessionID == "" {
		lines = append(lines, ansi.Truncate(spinner(m.frame)+" "+styleMuted.Render(tr("Opening session…", "Abrindo sessão…")), width, "…"))
	} else if height > 2 {
		if m.contentWidth() < 48 {
			lines = append(lines, ansi.Truncate(keyHints("ctrl+g", tr("switch agent", "trocar agente")), width, "…"))
		} else if m.contentWidth() < 64 {
			lines = append(lines, ansi.Truncate(keyHints("ctrl+k", tr("commands", "comandos"), "ctrl+g", tr("agent", "agente")), width, "…"))
		} else {
			lines = append(lines, ansi.Truncate(keyHints("ctrl+k", tr("commands", "comandos"), "ctrl+g", tr("agent", "agente"), "ctrl+l", tr("model", "modelo")), width, "…"))
		}
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m *Model) header() string {
	left := " " + styleAccent.Render("▌") + " " + styleTitle.Render("mestrion") +
		"   " + styleSecondary.Render("● "+m.profile.Name)
	if m.compactLayout() {
		return ansi.Truncate(left, m.contentWidth(), "…")
	}
	path := styleFaint.Render(shortPath(m.opts.Cwd))
	if !m.wideLayout() {
		gap := m.contentWidth() - lipgloss.Width(left) - lipgloss.Width(path) - 2
		if gap >= 1 {
			return left + strings.Repeat(" ", gap) + path
		}
		return ansi.Truncate(left, m.contentWidth(), "…")
	}
	right := path
	if m.title != "" {
		right = styleMuted.Render(m.title) + "  " + path
	}
	gap := m.contentWidth() - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 1 {
		right = ansi.Truncate(right, max(m.contentWidth()-lipgloss.Width(left)-2, 1), "…")
		gap = 1
	}
	line := left + strings.Repeat(" ", gap) + right
	accentWidth := min(m.contentWidth(), 8)
	rule := styleAccent.Render(strings.Repeat("━", accentWidth)) +
		styleRule.Render(strings.Repeat("─", max(m.contentWidth()-accentWidth, 0)))
	return line + "\n" + rule
}

func (m *Model) stateParts() (glyph, text string) {
	if m.notice != "" {
		return styleSol.Render("◆"), styleSol.Render(m.notice)
	}
	switch m.mood() {
	case moodBusy:
		if m.sessionID == "" {
			return spinner(m.frame), styleMuted.Render(tr("opening session", "abrindo sessão"))
		}
		return spinner(m.frame), styleSol.Render(trf("working %s", "trabalhando %s", elapsed(time.Since(m.started))))
	case moodAsk:
		return styleSol.Render("◆"), styleSol.Render(tr("waiting for your answer", "aguardando sua resposta"))
	case moodErr:
		return styleErr.Render("✗"), styleErr.Render(tr("something failed", "algo falhou"))
	case moodDone:
		return styleOK.Render("✓"), styleOK.Render(tr("done", "concluído"))
	}
	return styleAccent.Render("●"), styleMuted.Render(tr("ready", "pronto"))
}

func (m *Model) statusLine() string {
	glyph, text := m.stateParts()
	left := " " + glyph + " " + text

	var chips []string
	if m.modelID != "" {
		fam, level := m.modelName()
		model := fam
		if level != "" {
			model += styleFaint.Render(" · ") + styleMuted.Render(level)
		}
		chips = append(chips, model)
	}
	if m.mode != "" {
		chips = append(chips, styleMuted.Render(m.modeLabel(m.mode)))
	}
	if m.size > 0 && m.contentWidth() >= 78 {
		chips = append(chips, contextBar(m.used, m.size))
	}

	if m.contentWidth() < 64 && len(chips) > 0 {
		right := "  " + strings.Join(chips, styleRule.Render("  ·  "))
		return ansi.Truncate(left, m.contentWidth(), "…") + "\n" +
			ansi.Truncate(right, m.contentWidth(), "…")
	}
	if m.wideLayout() && len(chips) > 0 {
		right := strings.Join(chips, styleRule.Render("  ·  "))
		if gap := m.contentWidth() - lipgloss.Width(left) - lipgloss.Width(right) - 1; gap >= 2 {
			return left + strings.Repeat(" ", gap) + right
		}
	}
	parts := append([]string{left}, chips...)
	line := strings.Join(parts, styleRule.Render("  ·  "))
	return ansi.Truncate(line, m.contentWidth(), "…")
}

func contextBar(used, size int64) string {
	pct := float64(used) * 100 / float64(size)
	filled := int(pct/100*6 + 0.5)
	filled = min(max(filled, 0), 6)
	return styleAccent.Render(strings.Repeat("▰", filled)) +
		styleFaint.Render(strings.Repeat("▱", 6-filled)) +
		" " + styleMuted.Render(fmt.Sprintf("%.0f%%", pct))
}

func (m *Model) hintLine() string {
	if !m.showHints() {
		return ""
	}
	var hints string
	switch {
	case m.overlay != overlayNone:
		return ""
	case m.busy:
		if m.contentWidth() < 64 {
			hints = keyHints("esc", tr("cancel", "cancela"), "ctrl+g", tr("agent", "agente"))
		} else {
			hints = keyHints("esc", tr("cancels the turn", "cancela o turno"), "ctrl+g", tr("agent", "agente"), "ctrl+t", tr("thinking", "pensamentos"))
		}
	default:
		if m.contentWidth() < 64 {
			hints = keyHints("enter", tr("send", "envia"), "ctrl+g", tr("agent", "agente"))
		} else {
			hints = keyHints("enter", tr("send", "envia"), "alt+enter", tr("new line", "nova linha"), "ctrl+k", tr("commands", "comandos"), "ctrl+g", tr("agent", "agente"))
		}
	}
	return " " + ansi.Truncate(hints, max(m.contentWidth()-1, 1), "…")
}

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func elapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
