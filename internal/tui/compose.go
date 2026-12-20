package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/skills"
)

func (m *Model) addPending(names ...string) {
	for _, n := range names {
		if _, ok := m.skillIndex[n]; ok && !contains(m.pending, n) {
			m.pending = append(m.pending, n)
		}
	}
}

func (m *Model) togglePending(name string) {
	for i, n := range m.pending {
		if n == name {
			m.pending = append(m.pending[:i], m.pending[i+1:]...)
			return
		}
	}
	m.pending = append(m.pending, name)
}

// extractSkills removes `/skill` tokens that name a known skill from the
// message, returning the remaining text and the skill names found.
func (m *Model) extractSkills(text string) (string, []string) {
	var found []string
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		words := strings.Fields(line)
		var rest []string
		for _, w := range words {
			if name, ok := strings.CutPrefix(w, "/"); ok {
				if _, isSkill := m.skillIndex[name]; isSkill {
					found = append(found, name)
					continue
				}
			}
			rest = append(rest, w)
		}
		if len(words) == 0 || len(rest) > 0 {
			kept = append(kept, strings.Join(rest, " "))
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n")), found
}

func (m *Model) runLocalCommand(raw string) (tea.Cmd, bool) {
	name, ok := strings.CutPrefix(raw, "/")
	if !ok || strings.ContainsAny(name, " \n") {
		fields := strings.Fields(name)
		if len(fields) == 2 && (fields[0] == "agent" || fields[0] == "agente") {
			m.input.Reset()
			m.sugg = nil
			m.layout()
			profile, found := agent.LookupWith(fields[1], m.opts.CustomProfiles)
			if !found {
				m.flash(trf("Unknown agent code or ID: %s", "Código ou ID de agente desconhecido: %s", fields[1]))
				return nil, true
			}
			if !profile.Installed() {
				m.flash(trf("%s is unavailable; install %s and retry.", "%s está indisponível; instale %s e tente novamente.", profile.Name, profile.Bin))
				return nil, true
			}
			if profile.ID == m.profile.ID {
				m.flash(tr("That agent is already active.", "Esse agente já está ativo."))
				return nil, true
			}
			m.chooseAgent(profile)
			return nil, true
		}
		return nil, false
	}
	for _, a := range m.actions() {
		if a.slash == name || (a.slash == "model" && name == "modelo") ||
			(a.slash == "agent" && name == "agente") || (a.slash == "theme" && name == "tema") {
			m.input.Reset()
			m.sugg = nil
			m.layout()
			return a.run(m), true
		}
	}
	return nil, false
}

func (m *Model) submit() tea.Cmd {
	raw := strings.TrimSpace(m.input.Value())
	if cmd, ok := m.runLocalCommand(raw); ok {
		return cmd
	}
	if raw == "" && len(m.pending) == 0 {
		return nil
	}
	if m.busy {
		m.flash(tr("The agent is still working. Press esc to cancel the turn.", "O agente ainda está trabalhando. Aperte esc para cancelar o turno."))
		return nil
	}
	if m.sessionID == "" {
		m.flash(tr("The session is still opening.", "A sessão ainda está abrindo."))
		return nil
	}
	text, inline := m.extractSkills(raw)
	m.addPending(inline...)

	var attach []skills.Skill
	var names []string
	for _, n := range m.pending {
		names = append(names, n)
		if !m.loaded[n] {
			attach = append(attach, m.skillIndex[n])
		}
	}
	blocks, err := skills.Blocks(attach)
	if err != nil {
		m.tr.error(err.Error())
		m.refresh()
		return nil
	}
	if text == "" {
		text = tr("Skills loaded. Wait for my next instruction.", "Skills carregadas. Aguarde minha próxima instrução.")
	}
	blocks = append(blocks, acp.TextBlock(text))
	for _, s := range attach {
		m.loaded[s.Name] = true
	}

	m.tr.addUser(text, names)
	m.pending = nil
	m.input.Reset()
	m.sugg = nil
	m.busy = true
	m.failed = false
	m.started = time.Now()
	m.notice = ""
	m.layout()
	m.vp.GotoBottom()

	c, sid := m.client, m.sessionID
	return func() tea.Msg {
		res, err := c.Prompt(context.Background(), sid, blocks)
		return promptDoneMsg{res: res, err: err}
	}
}

func (m *Model) updateSuggestions() {
	m.sugg = nil
	val := m.input.Value()
	if val == "" || strings.HasSuffix(val, " ") || strings.HasSuffix(val, "\n") {
		return
	}
	fields := strings.Fields(val)
	tok := fields[len(fields)-1]
	prefix, ok := strings.CutPrefix(tok, "/")
	if !ok {
		return
	}
	var exact bool
	all := append(m.localCommands(), m.commands...)
	for _, c := range all {
		if strings.HasPrefix(c.Name, prefix) {
			m.sugg = append(m.sugg, c)
			exact = exact || c.Name == prefix
		}
	}
	if exact && len(m.sugg) == 1 {
		m.sugg = nil
	}
	if len(m.sugg) > 6 {
		m.sugg = m.sugg[:6]
	}
	if m.suggIdx >= len(m.sugg) {
		m.suggIdx = 0
	}
}

func (m *Model) completeSuggestion() {
	val := m.input.Value()
	i := strings.LastIndex(val, "/")
	if i < 0 || m.suggIdx >= len(m.sugg) {
		return
	}
	m.input.SetValue(val[:i] + "/" + m.sugg[m.suggIdx].Name + " ")
	m.input.CursorEnd()
	m.sugg = nil
	m.layout()
}

func (m *Model) isSkill(name string) bool {
	_, ok := m.skillIndex[name]
	return ok
}
