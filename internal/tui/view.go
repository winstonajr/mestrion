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

func (m *Model) chromeHeight() int {
	h := 2 + (m.input.Height() + 2) + 1 + 1
	h += len(m.sugg)
	if len(m.pending) > 0 {
		h++
	}
	if m.overlay == overlayPermission && len(m.perms) > 0 {
		h += 2 + lipgloss.Height(m.viewPermission(m.width))
	}
	return h
}

func (m *Model) layout() {
	if m.width == 0 {
		return
	}
	m.input.SetWidth(max(m.width-4, 10))
	vh := max(m.height-m.chromeHeight(), 3)
	if !m.ready {
		m.vp = viewport.New(m.width, vh)
		m.vp.KeyMap = viewport.KeyMap{}
		m.vp.MouseWheelDelta = 3
		m.ready = true
	} else {
		m.vp.Width, m.vp.Height = m.width, vh
	}
	m.tr.setWidth(m.width)
	m.refresh()
}

// refresh re-renders the transcript, following the bottom only when the user
// has not scrolled up.
func (m *Model) refresh() {
	if !m.ready {
		return
	}
	follow := m.vp.AtBottom()
	m.vp.SetContent(m.tr.render())
	if follow {
		m.vp.GotoBottom()
	}
}

func (m *Model) View() string {
	if !m.ready {
		return "\n  " + trf("Connecting to %s…", "Conectando ao %s…", m.profile.Name)
	}
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n")
	b.WriteString(m.body())
	b.WriteString("\n")

	if m.overlay == overlayPermission && len(m.perms) > 0 {
		b.WriteString("\n")
		b.WriteString(m.viewPermission(m.width))
		b.WriteString("\n\n")
	}
	for i, s := range m.sugg {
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
		avail := m.width - 4 - ansi.StringWidth("/"+s.Name) - lipgloss.Width(tag) - 2
		desc := ansi.Truncate(s.Description, max(avail, 0), "…")
		line := prefix + name + tag + "  " + styleMuted.Render(desc)
		b.WriteString(ansi.Truncate(line, m.width, "…") + "\n")
	}
	if len(m.pending) > 0 {
		names := make([]string, len(m.pending))
		for i, n := range m.pending {
			names[i] = styleAccent.Render(n)
		}
		line := "  " + styleSecondary.Render("◇") + " " + styleMuted.Render("skills") + "  " + strings.Join(names, "  ")
		b.WriteString(ansi.Truncate(line, m.width, "…") + "\n")
	}
	b.WriteString(inputBox(m.inputColor(), m.width).Render(m.input.View()))
	b.WriteString("\n")
	b.WriteString(m.statusLine())
	b.WriteString("\n")
	b.WriteString(m.hintLine())
	return b.String()
}

func (m *Model) body() string {
	h := m.vp.Height
	switch m.overlay {
	case overlaySkills:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewPicker(min(m.width, 100), h))
	case overlaySessions:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewSessions(min(m.width, 100), h))
	case overlayPalette:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewPalette(min(m.width, 72)))
	case overlayModel:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewModelPicker(min(m.width, 80), h))
	case overlayAgents:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewAgentPicker(min(m.width, 80)))
	case overlayAgentConfirm:
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.viewAgentConfirm(min(m.width, 100), h))
	}
	if len(m.tr.entries) == 0 {
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.welcome())
	}
	return m.vp.View()
}

func (m *Model) welcome() string {
	lines := []string{
		styleAccent.Render("◍"),
		styleTitle.Render("mestrion"),
		styleMuted.Render(tr("Terminal interface for ", "Interface de terminal para ") + m.profile.Name),
		"",
	}
	if m.sessionID == "" {
		lines = append(lines, spinner(m.frame)+" "+styleMuted.Render(tr("Opening session…", "Abrindo sessão…")))
	} else {
		left := [][2]string{{"ctrl+k", tr("commands", "comandos")}, {"ctrl+s", "skills"}, {"ctrl+n", tr("new session", "nova sessão")}}
		right := [][2]string{{"ctrl+l", tr("model", "modelo")}, {"ctrl+r", tr("sessions", "sessões")}, {"ctrl+g", tr("agent", "agente")}}
		leftW := 0
		for _, h := range left {
			leftW = max(leftW, lipgloss.Width(keyHint(h[0], h[1])))
		}
		for i := range left {
			lc, rc := keyHint(left[i][0], left[i][1]), keyHint(right[i][0], right[i][1])
			pad := strings.Repeat(" ", max(leftW-lipgloss.Width(lc), 0))
			lines = append(lines, lc+pad+"      "+rc)
		}
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

func (m *Model) header() string {
	left := " " + styleAccent.Render("◍") + " " + styleTitle.Render("mestrion") + "  " + styleFaint.Render(m.profile.Name+" · "+shortPath(m.opts.Cwd))
	var line string
	if m.title != "" {
		right := styleMuted.Render(m.title)
		gap := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 2
		if gap >= 2 {
			line = left + strings.Repeat(" ", gap) + right + " "
		} else {
			line = ansi.Truncate(left, m.width, "…")
		}
	} else {
		line = ansi.Truncate(left, m.width, "…")
	}
	rule := styleRule.Render(strings.Repeat("─", max(m.width, 1)))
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
	if m.size > 0 {
		chips = append(chips, contextBar(m.used, m.size))
	}
	sep := styleRule.Render("  │  ")
	for len(chips) > 0 {
		right := strings.Join(chips, sep)
		if gap := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 2; gap >= 2 {
			return left + strings.Repeat(" ", gap) + right + " "
		}
		chips = chips[:len(chips)-1]
	}
	return ansi.Truncate(left, m.width, "…")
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
	var hints string
	switch {
	case m.overlay != overlayNone:
		return ""
	case m.busy:
		hints = keyHints("esc", tr("cancels the turn", "cancela o turno"), "ctrl+g", tr("agent", "agente"), "ctrl+t", tr("thinking", "pensamentos"))
	default:
		hints = keyHints("enter", tr("send", "envia"), "alt+enter", tr("new line", "nova linha"), "ctrl+k", tr("commands", "comandos"), "ctrl+g", tr("agent", "agente"))
	}
	return "  " + ansi.Truncate(hints, max(m.width-2, 0), "…")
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
