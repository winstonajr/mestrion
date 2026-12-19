package tui

import (
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/winstonajr/mestrion/internal/acp"
)

type sessionState struct {
	filter  textinput.Model
	all     []acp.SessionInfo
	matches []int
	cursor  int
}

func newSessionState() sessionState {
	f := textinput.New()
	f.Prompt = "⌕ "
	f.PromptStyle = styleAccent
	f.Placeholder = tr("filter by title or directory", "filtrar por título ou diretório")
	f.PlaceholderStyle = styleFaint
	return sessionState{filter: f}
}

func (s *sessionState) open(list []acp.SessionInfo, cwd string) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].Cwd == cwd, list[j].Cwd == cwd
		if a != b {
			return a
		}
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	s.all = list
	s.cursor = 0
	s.filter.SetValue("")
	s.filter.Focus()
	s.refilter()
}

func (s *sessionState) refilter() {
	q := strings.TrimSpace(s.filter.Value())
	s.matches = s.matches[:0]
	if q == "" {
		for i := range s.all {
			s.matches = append(s.matches, i)
		}
	} else {
		keys := make([]string, len(s.all))
		for i, x := range s.all {
			keys[i] = x.Title + " " + x.Cwd
		}
		s.matches = fuzzyIdx(q, keys)
	}
	if s.cursor >= len(s.matches) {
		s.cursor = max(len(s.matches)-1, 0)
	}
}

func (m *Model) updateSessions(msg tea.KeyMsg) tea.Cmd {
	s := &m.sessions
	switch msg.String() {
	case "ctrl+g":
		m.openAgentPicker(true)
		return nil
	case "esc":
		m.closeOverlay()
		if m.sessionID == "" {
			return m.newSession()
		}
		return nil
	case "enter":
		if len(s.matches) == 0 {
			return nil
		}
		info := s.all[s.matches[s.cursor]]
		m.closeOverlay()
		return m.loadSession(info.SessionID, info.Cwd)
	case "up", "ctrl+p":
		if s.cursor > 0 {
			s.cursor--
		}
		return nil
	case "down", "ctrl+n":
		if s.cursor < len(s.matches)-1 {
			s.cursor++
		}
		return nil
	}
	var cmd tea.Cmd
	s.filter, cmd = s.filter.Update(msg)
	s.refilter()
	return cmd
}

func (m *Model) viewSessions(w, h int) string {
	inner := panelWidth(w)
	rowW := max(inner-2, 12)
	s := &m.sessions
	head := headerLine("  "+styleTitle.Render(tr("Resume session", "Retomar sessão")), styleMuted.Render(trf("%d sessions", "%d sessões", len(s.all))), inner)
	var rows []string
	for _, i := range s.matches {
		x := s.all[i]
		title := x.Title
		if title == "" {
			title = x.SessionID
		}
		metaRaw := relTime(x.UpdatedAt)
		if x.Cwd != m.opts.Cwd {
			metaRaw += " · " + shortPath(x.Cwd)
		}
		maxMeta := max(rowW-14, 8)
		if ansi.StringWidth(metaRaw) > maxMeta {
			metaRaw = ansi.Truncate(metaRaw, maxMeta, "…")
		}
		metaW := ansi.StringWidth(metaRaw)
		titleW := max(rowW-metaW-2, 6)
		title = padRight(ansi.Truncate(title, titleW, "…"), titleW)
		rows = append(rows, title+"  "+styleMuted.Render(metaRaw))
	}
	if len(rows) == 0 {
		rows = append(rows, styleMuted.Render(tr("No sessions found.", "Nenhuma sessão encontrada.")))
	}
	listH := min(max(len(rows), 3), max(h-6, 3))
	body := renderList(rows, s.cursor, listH, len(s.matches) > 0)
	help := "  " + ansi.Truncate(keyHints("enter", tr("resume", "retoma"), tr("arrows", "setas"), tr("navigate", "navegam"), "esc", tr("close", "fecha")), max(inner-2, 10), "…")
	content := strings.Join([]string{head, "  " + s.filter.View(), body, "", help}, "\n")
	return stylePanel.Width(inner + 4).Render(content)
}

func relTime(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ts
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return tr("just now", "agora")
	case d < time.Hour:
		return trf("%d min ago", "há %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return trf("%d h ago", "há %d h", int(d.Hours()))
	case d < 30*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return tr("1 day ago", "há 1 dia")
		}
		return trf("%d days ago", "há %d dias", days)
	}
	return t.Local().Format("02/01/2006")
}
