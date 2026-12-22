package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/reflow/wordwrap"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/skills"
)

type agentPicker struct {
	filter       textinput.Model
	profiles     []agent.Profile
	matches      []int
	cursor       int
	selected     agent.Profile
	setupProfile *agent.Profile
	carryContext bool
	contextText  string
	scroll       int
	setupScroll  int
}

func (m *Model) chooseAgent(profile agent.Profile) {
	p := &m.agents
	p.selected = profile
	p.carryContext = false
	p.contextText = makeContextSummary(m.tr.entries)
	p.scroll = 0
	m.overlay = overlayAgentConfirm
}

func newAgentPicker() agentPicker {
	filter := textinput.New()
	filter.Prompt = "⌕ "
	filter.PromptStyle = styleAccent
	filter.Placeholder = tr("Search agents", "Buscar agentes")
	filter.PlaceholderStyle = styleFaint
	return agentPicker{filter: filter}
}

func (m *Model) openAgentPicker(afterSwitch bool) {
	p := &m.agents
	p.profiles = agent.AllWith(m.opts.CustomProfiles)
	p.cursor = 0
	p.matches = nil
	p.setupProfile = nil
	p.setupScroll = 0
	p.filter.SetValue("")
	p.filter.Focus()
	m.showSessionsAfterSwitch = afterSwitch
	for i := range p.profiles {
		if p.profiles[i].ID == m.profile.ID {
			p.cursor = i
			break
		}
	}
	m.refilterAgents()
	m.input.Blur()
	m.overlay = overlayAgents
}

func (m *Model) refilterAgents() {
	p := &m.agents
	query := strings.TrimSpace(p.filter.Value())
	p.matches = p.matches[:0]
	if query == "" {
		for i := range p.profiles {
			p.matches = append(p.matches, i)
		}
	} else {
		names := make([]string, len(p.profiles))
		for i, profile := range p.profiles {
			names[i] = profile.ID + " " + agentCode(profile.ID) + " " + profile.Name + " " + profile.Bin
		}
		p.matches = fuzzyIdx(query, names)
	}
	if p.cursor >= len(p.profiles) || !containsIndex(p.matches, p.cursor) {
		p.cursor = 0
		if len(p.matches) > 0 {
			p.cursor = p.matches[0]
		}
	}
}

func containsIndex(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (m *Model) updateAgentPicker(msg tea.KeyMsg) tea.Cmd {
	p := &m.agents
	if p.setupProfile != nil {
		switch msg.String() {
		case "esc", "enter":
			p.setupProfile = nil
			p.setupScroll = 0
		case "up", "ctrl+p", "k":
			p.setupScroll = max(p.setupScroll-1, 0)
		case "down", "ctrl+n", "j":
			p.setupScroll++
		case "pgup":
			p.setupScroll = max(p.setupScroll-max(m.vp.Height-4, 1), 0)
		case "pgdown":
			p.setupScroll += max(m.vp.Height-4, 1)
		}
		return nil
	}
	switch msg.String() {
	case "esc":
		m.closeOverlay()
	case "up", "ctrl+p":
		if len(p.matches) > 0 {
			for i, idx := range p.matches {
				if idx == p.cursor && i > 0 {
					p.cursor = p.matches[i-1]
					break
				}
			}
		}
	case "down", "ctrl+n":
		if len(p.matches) > 0 {
			for i, idx := range p.matches {
				if idx == p.cursor && i+1 < len(p.matches) {
					p.cursor = p.matches[i+1]
					break
				}
			}
		}
	case "enter":
		if len(p.matches) == 0 {
			return nil
		}
		profile := p.profiles[p.cursor]
		if !profile.Installed() {
			p.setupProfile = &profile
			p.setupScroll = 0
			return nil
		}
		if profile.ID == m.profile.ID {
			m.closeOverlay()
			m.flash(tr("That agent is already active.", "Esse agente já está ativo."))
			return nil
		}
		m.chooseAgent(profile)
		return nil
	}
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(msg)
	m.refilterAgents()
	return cmd
}

func (m *Model) updateAgentConfirm(msg tea.KeyMsg) tea.Cmd {
	p := &m.agents
	switch msg.String() {
	case "esc", "n":
		m.closeOverlay()
	case "space":
		p.carryContext = !p.carryContext
		p.scroll = 0
	case "up", "k":
		if p.carryContext && p.scroll > 0 {
			p.scroll--
		}
	case "down", "j":
		if p.carryContext {
			p.scroll++
		}
	case "enter":
		if p.carryContext {
			_, maxScroll := p.contextPage(m.width, m.height)
			if p.scroll < maxScroll {
				m.flash(tr("Review the full context preview before sending it.", "Revise a prévia completa do contexto antes de enviá-lo."))
				return nil
			}
		}
		profile := p.selected
		m.closeOverlay()
		if m.busy || len(m.perms) > 0 {
			m.switchAfterPrompt = &profile
			for _, permission := range m.perms {
				if err := m.client.CancelPermission(permission.ID); err != nil {
					m.tr.error(tr("Failed to dismiss permission request: ", "Falha ao dispensar solicitação de permissão: ") + err.Error())
				}
			}
			m.perms = nil
			if m.busy {
				m.cancelTurn()
				m.flash(tr("Switching after the current turn is cancelled…", "A troca ocorrerá após cancelar o turno atual…"))
				return nil
			}
		}
		return m.startAgent(profile)
	}
	return nil
}

func (m *Model) startAgent(profile agent.Profile) tea.Cmd {
	if m.switching {
		m.flash(tr("An agent change is already in progress.", "Uma troca de agente já está em andamento."))
		return nil
	}
	if m.opts.StartAgent == nil {
		m.flash(tr("Agent switching is unavailable in this run.", "A troca de agente não está disponível nesta execução."))
		return nil
	}
	m.switching = true
	m.flash(trf("Starting %s…", "Iniciando %s…", profile.Name))
	start := m.opts.StartAgent
	cwd := m.opts.Cwd
	carry, contextText := m.agents.carryContext, m.agents.contextText
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		client, err := start(ctx, profile)
		if err != nil {
			return agentStartedMsg{profile: profile, err: err}
		}
		fail := func(err error) tea.Msg {
			_ = client.Close()
			return agentStartedMsg{profile: profile, err: err}
		}
		initCtx, initCancel := context.WithTimeout(ctx, 30*time.Second)
		err = client.Initialize(initCtx)
		initCancel()
		if err != nil {
			return fail(fmt.Errorf("%s: %w", trf("handshake with %s", "handshake com %s", profile.Name), err))
		}
		sessionCtx, sessionCancel := context.WithTimeout(ctx, time.Minute)
		state, err := client.NewSession(sessionCtx, cwd)
		sessionCancel()
		if err != nil {
			return fail(fmt.Errorf("%s: %w", tr("create new session", "criar nova sessão"), err))
		}
		if m.opts.SkipPermissions {
			if err := profile.ApplySkipPermissions(ctx, client, state.SessionID); err != nil {
				return fail(fmt.Errorf("%s: %w", tr("configure session permissions", "configurar permissões da sessão"), err))
			}
		}
		if carry && contextText != "" {
			_, err = client.Prompt(ctx, state.SessionID, []acp.ContentBlock{acp.TextBlock(contextText)})
			if err != nil {
				return fail(fmt.Errorf("%s: %w", tr("send context to the new agent", "enviar contexto ao novo agente"), err))
			}
		}
		sent := ""
		if carry {
			sent = contextText
		}
		return agentStartedMsg{profile: profile, client: client, state: state, contextSent: sent}
	}
}

func (m *Model) finishAgentSwitch(msg agentStartedMsg) tea.Cmd {
	m.switching = false
	if msg.err != nil {
		text := trf("Could not start %s; the previous agent is still active: %v", "Não foi possível iniciar %s; o agente anterior continua ativo: %v", msg.profile.Name, msg.err)
		if msg.profile.LoginHint != "" && isAuthError(msg.err) {
			text += tr(" — log in with: ", " — faça login com: ") + msg.profile.LoginHint
		}
		m.tr.error(text)
		m.flash(tr("Choose another installed agent or check its login, then retry.", "Escolha outro agente instalado ou verifique o login e tente novamente."))
		m.refresh()
		return nil
	}

	oldClient := m.client
	oldSkills := append([]string(nil), m.pending...)
	for name := range m.loaded {
		oldSkills = append(oldSkills, name)
	}
	m.client = msg.client
	m.profile = msg.profile
	m.sessionID = msg.state.SessionID
	m.title = ""
	m.commands = nil
	state := m.profile.Normalize(msg.state)
	m.modelID, m.models = state.CurrentModel, state.Models
	m.mode, m.modes = state.CurrentMode, state.Modes
	m.used, m.size = 0, 0
	m.perms = nil
	m.loaded = map[string]bool{}
	m.tr.reset()
	m.tr.info(trf("Started a new %s session.", "Nova sessão %s iniciada.", m.profile.Name))
	if msg.contextSent != "" {
		m.tr.info(tr("The reviewed context summary was sent to the new agent.", "O resumo de contexto revisado foi enviado ao novo agente."))
	}

	if m.opts.DiscoverSkills != nil {
		m.allSkills = m.opts.DiscoverSkills(m.profile)
		m.skillIndex = make(map[string]skills.Skill, len(m.allSkills))
		for _, skill := range m.allSkills {
			m.skillIndex[skill.Name] = skill
		}
	}
	m.pending = nil
	var missing []string
	for _, name := range oldSkills {
		if _, ok := m.skillIndex[name]; ok {
			m.addPending(name)
		} else {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		m.tr.info(tr("Not reapplied (unsupported skills): ", "Não reaplicadas (skills não suportadas): ") + strings.Join(uniqueStrings(missing), ", "))
	}
	m.failed = false
	m.busy = false
	m.overlay = overlayNone
	m.input.Focus()
	if m.opts.SaveAgent != nil {
		if err := m.opts.SaveAgent(m.profile.ID); err != nil {
			m.tr.error(tr("Agent changed, but could not save the preference: ", "Agente alterado, mas não foi possível salvar a preferência: ") + err.Error())
		}
	}
	m.layout()
	closePrevious := func() tea.Msg {
		if err := oldClient.Close(); err != nil {
			return opErrMsg{err: fmt.Errorf("%s: %w", tr("previous agent shutdown", "encerramento do agente anterior"), err)}
		}
		return nil
	}
	cmds := []tea.Cmd{m.waitEvent(), closePrevious, m.applySkipPermissions()}
	if m.showSessionsAfterSwitch {
		m.showSessionsAfterSwitch = false
		cmds = append(cmds, m.listSessions())
	}
	return tea.Batch(cmds...)
}

func (m *Model) viewAgentPicker(w, h int) string {
	p := &m.agents
	if p.setupProfile != nil {
		return m.viewAgentSetup(w, h, *p.setupProfile)
	}
	inner := panelWidth(w)
	p.filter.Width = max(inner-4, 1)
	rows := make([]string, 0, len(p.matches))
	cursor := 0
	for _, i := range p.matches {
		profile := p.profiles[i]
		name := profile.Name + "  " + agentCode(profile.ID)
		if profile.ID == m.profile.ID {
			name += "  " + tr("active", "ativo")
		}
		if !profile.Installed() {
			name += "  " + trf("unavailable · install %s", "indisponível · instale %s", profile.Bin)
		}
		if i == p.cursor {
			name = styleSelected.Render("❯ " + name)
			cursor = len(rows)
		} else {
			name = "  " + styleBold.Render(name)
		}
		rows = append(rows, ansi.Truncate(name, max(inner-2, 1), "…"))
	}
	if len(rows) == 0 {
		rows = append(rows, styleMuted.Render(tr("No matching agents.", "Nenhum agente encontrado.")))
	}
	head := "  " + styleTitle.Render(tr("Switch agent", "Trocar agente"))
	help := "  " + keyHints("enter", tr("select", "seleciona"), "esc", tr("close", "fecha"))
	showFilter := h >= 6
	showHelp := h >= 7
	reserved := 1 + 2
	if showFilter {
		reserved++
	}
	if showHelp {
		reserved++
	}
	content := []string{head}
	if showFilter {
		content = append(content, "  "+p.filter.View())
	}
	content = append(content, renderList(rows, cursor, min(len(rows), max(h-reserved, 1)), len(p.matches) > 0))
	if showHelp {
		content = append(content, help)
	}
	return stylePanel.Width(inner + 4).Render(strings.Join(content, "\n"))
}

func (m *Model) viewAgentSetup(w, h int, profile agent.Profile) string {
	inner := panelWidth(w)
	width := max(inner-4, 1)
	details := []string{}
	if profile.InstallCommand != "" {
		details = append(details, ansi.Truncate("  "+styleMuted.Render(tr("Install command (manual; not run by Mestrion):", "Comando de instalação (manual; não executado pelo Mestrion):")), width, "…"))
		details = appendSetupText(details, profile.InstallCommand, max(width-2, 1))
	}
	if profile.DocsURL != "" {
		details = append(details, ansi.Truncate("  "+styleMuted.Render(tr("Documentation:", "Documentação:")), width, "…"))
		details = appendSetupText(details, profile.DocsURL, max(width-2, 1))
	}
	if profile.LoginHint != "" {
		details = append(details, ansi.Truncate("  "+styleMuted.Render(tr("Login:", "Login:"))+" "+profile.LoginHint, width, "…"))
	}
	if profile.InstallCommand == "" && profile.DocsURL == "" {
		details = appendSetupText(details, tr("Check the agent documentation and verify its executable is on PATH.", "Consulte a documentação do agente e verifique se o executável está no PATH."), max(width-2, 1))
	}
	visible := max(h-4, 1)
	maxScroll := max(len(details)-visible, 0)
	p := &m.agents
	p.setupScroll = min(p.setupScroll, maxScroll)
	end := min(p.setupScroll+visible, len(details))
	content := []string{
		ansi.Truncate("  "+styleTitle.Render(trf("Set up %s", "Configurar %s", profile.Name)), width, "…"),
	}
	content = append(content, details[p.setupScroll:end]...)
	content = append(content, ansi.Truncate("  "+keyHints("↑/↓", tr("scroll", "rolar"), "enter/esc", tr("return to agent list", "voltar à lista de agentes")), width, "…"))
	if h < 3 {
		return strings.Join(content[:1], "\n")
	}
	return stylePanel.Width(inner + 4).Render(strings.Join(content, "\n"))
}

func appendSetupText(lines []string, text string, width int) []string {
	for _, line := range wrapSetupText(text, width) {
		lines = append(lines, "  "+line)
	}
	return lines
}

func wrapSetupText(text string, width int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(text) {
		for len([]rune(word)) > width {
			runes := []rune(word)
			chunk := string(runes[:width])
			if line != "" {
				out = append(out, line)
				line = ""
			}
			out = append(out, chunk)
			word = string(runes[width:])
		}
		if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > width {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

func agentCode(id string) string {
	switch id {
	case "claude":
		return "cc"
	case "codex":
		return "cx"
	case "gemini":
		return "gm"
	case "opencode":
		return "oc"
	case "copilot":
		return "cp"
	default:
		return id
	}
}

func (p *agentPicker) contextPage(w, h int) (string, int) {
	inner := max(panelWidth(w)-8, 1)
	lines := strings.Split(wordwrap.String(p.contextText, inner), "\n")
	visible := max(h-9, 1)
	maxScroll := max(len(lines)-visible, 0)
	if p.scroll > maxScroll {
		p.scroll = maxScroll
	}
	end := min(p.scroll+visible, len(lines))
	return strings.Join(lines[p.scroll:end], "\n"), maxScroll
}

func (m *Model) viewAgentConfirm(w, h int) string {
	p := &m.agents
	inner := panelWidth(w)
	status := tr("This starts a new session; the current conversation stays local.", "Isto inicia uma nova sessão; a conversa atual permanece local.")
	if m.busy || len(m.perms) > 0 {
		status = tr("An active turn or pending permission will be cancelled first.", "Um turno ativo ou permissão pendente será cancelado primeiro.")
	}
	carry := tr("[ ] Carry context to the new provider (off by default)", "[ ] Levar contexto ao novo provedor (desativado por padrão)")
	if p.carryContext {
		carry = tr("[x] Carry context to the new provider", "[x] Levar contexto ao novo provedor")
	}
	lines := []string{
		ansi.Truncate("  "+styleTitle.Render(trf("Switch to %s?", "Trocar para %s?", p.selected.Name)), max(inner-4, 1), "…"),
		ansi.Truncate("  "+styleMuted.Render(status), max(inner-4, 1), "…"),
		ansi.Truncate("  "+carry+"  "+styleFaint.Render(tr("press space to toggle", "espaço alterna")), max(inner-4, 1), "…"),
	}
	if p.carryContext {
		preview, maxScroll := p.contextPage(w, h)
		lines = append(lines, ansi.Truncate("  "+styleSecondary.Render(tr("Context preview (sent only after confirmation):", "Prévia do contexto (enviada somente após confirmação):")), max(inner-4, 1), "…"))
		if preview != "" {
			lines = append(lines, preview)
		}
		if maxScroll > 0 && h >= 9 {
			lines = append(lines, ansi.Truncate("  "+styleFaint.Render(trf("scroll %d/%d with ↑/↓", "rolagem %d/%d com ↑/↓", p.scroll+1, maxScroll+1)), max(inner-4, 1), "…"))
		}
	}
	lines = append(lines, ansi.Truncate("  "+keyHints("enter", tr("confirm", "confirma"), "esc", tr("cancel", "cancela")), max(inner-4, 1), "…"))
	return stylePanel.Width(inner + 4).Render(strings.Join(lines, "\n"))
}

var fileToken = regexp.MustCompile("`([^`]+)`")

func makeContextSummary(entries []*entry) string {
	var turns []string
	for _, e := range entries {
		if (e.kind == kindUser || e.kind == kindAgent) && strings.TrimSpace(e.text) != "" {
			role := "Agent"
			if e.kind == kindUser {
				role = "User"
			}
			turns = append(turns, role+": "+strings.TrimSpace(e.text))
		}
	}
	if len(turns) > 8 {
		turns = turns[len(turns)-8:]
	}
	var files []string
	seen := map[string]bool{}
	for _, turn := range turns {
		for _, match := range fileToken.FindAllStringSubmatch(turn, -1) {
			if !seen[match[1]] {
				seen[match[1]] = true
				files = append(files, match[1])
			}
		}
	}
	currentTask := tr("No user task was found in the visible conversation.", "Nenhuma tarefa do usuário foi encontrada na conversa visível.")
	for i := len(turns) - 1; i >= 0; i-- {
		if strings.HasPrefix(turns[i], "User: ") {
			currentTask = strings.TrimPrefix(turns[i], "User: ")
			break
		}
	}
	var b strings.Builder
	b.WriteString(tr("Structured context summary\nCurrent task: ", "Resumo estruturado do contexto\nTarefa atual: "))
	b.WriteString(currentTask)
	b.WriteString("\n\n")
	b.WriteString(tr("Recent conversation:\n", "Conversa recente:\n"))
	b.WriteString(strings.Join(turns, "\n"))
	b.WriteString("\n\n")
	b.WriteString(tr("Files mentioned: ", "Arquivos mencionados: "))
	if len(files) == 0 {
		b.WriteString(tr("none found", "nenhum identificado"))
	} else {
		b.WriteString(strings.Join(files, ", "))
	}
	runes := []rune(b.String())
	if len(runes) > 3000 {
		runes = append(runes[:2997], []rune("...")...)
	}
	return string(runes)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
