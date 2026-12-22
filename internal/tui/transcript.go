package tui

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/reflow/wordwrap"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/skills"
)

type entryKind int

const (
	kindUser entryKind = iota
	kindAgent
	kindThought
	kindTool
	kindPlan
	kindInfo
	kindError
)

type entry struct {
	kind     entryKind
	index    int // position in transcript.entries, set by push
	id       string
	text     string
	skills   []string
	title    string
	toolKind string
	status   string
	output   string
	plan     []acp.PlanEntry
	final    bool
	cache    string
}

// transcript owns the conversation entries and their cached rendering.
//
// Rendering is incremental (#111): joined holds the rendered string for the
// first built entries, cuts[i] is its byte length for the first i entries, and
// dirtyFrom is the lowest entry index whose cache was invalidated since.
// render() therefore only reformats the appended/changed suffix instead of
// rebuilding (and re-joining) the whole transcript on every refresh, while
// every entry stays retained so scrollback is never discarded.
type transcript struct {
	entries     []*entry
	tools       map[string]*entry
	width       int
	dark        bool
	md          *glamour.TermRenderer
	showThought bool
	showOutput  bool

	joined    string
	cuts      []int
	built     int
	dirtyFrom int
}

func newTranscript(dark bool) *transcript {
	return &transcript{tools: map[string]*entry{}, dark: dark}
}

func (t *transcript) reset() {
	t.entries = nil
	t.tools = map[string]*entry{}
	t.joined = ""
	t.cuts = nil
	t.built = 0
	t.dirtyFrom = 0
}

// markDirty records that the entry at index changed, so the next render only
// rebuilds the suffix starting there.
func (t *transcript) markDirty(index int) {
	if index >= 0 && index < t.dirtyFrom {
		t.dirtyFrom = index
	}
}

func (t *transcript) setWidth(w int) {
	if w == t.width {
		return
	}
	t.width = w
	t.restyle()
}

func (t *transcript) restyle() {
	md, err := glamour.NewTermRenderer(glamour.WithStyles(markdownStyle(t.dark)), glamour.WithWordWrap(max(t.width-8, 20)))
	if err == nil {
		t.md = md
	}
	t.invalidate()
}

func (t *transcript) invalidate() {
	for _, e := range t.entries {
		e.cache = ""
	}
	t.dirtyFrom = 0
}

func (t *transcript) last() *entry {
	if len(t.entries) == 0 {
		return nil
	}
	return t.entries[len(t.entries)-1]
}

func (t *transcript) push(e *entry) *entry {
	t.finalize()
	e.index = len(t.entries)
	t.entries = append(t.entries, e)
	t.markDirty(e.index)
	return e
}

// finalize marks streaming text entries as complete so they get rendered as
// markdown once.
func (t *transcript) finalize() {
	if l := t.last(); l != nil && !l.final && (l.kind == kindAgent || l.kind == kindThought || l.kind == kindUser) {
		l.final = true
		l.cache = ""
		t.markDirty(l.index)
	}
}

func (t *transcript) info(s string)  { t.push(&entry{kind: kindInfo, text: s, final: true}) }
func (t *transcript) error(s string) { t.push(&entry{kind: kindError, text: s, final: true}) }

func (t *transcript) addUser(text string, skillNames []string) {
	t.push(&entry{kind: kindUser, text: text, skills: skillNames})
	t.finalize()
}

func (t *transcript) appendText(kind entryKind, id, text string) {
	if l := t.last(); l != nil && l.kind == kind && !l.final && (id == "" || l.id == "" || l.id == id) {
		l.text += text
		l.cache = ""
		t.markDirty(l.index)
		return
	}
	t.push(&entry{kind: kind, id: id, text: text})
}

// apply folds one session/update into the transcript.
func (t *transcript) apply(u acp.SessionUpdate) {
	switch u.Kind {
	case "agent_message_chunk", "agent_thought_chunk":
		b, ok := u.Chunk()
		if !ok || b.Text == "" {
			return
		}
		kind := kindAgent
		if u.Kind == "agent_thought_chunk" {
			kind = kindThought
		}
		t.appendText(kind, u.MessageID, b.Text)
	case "user_message_chunk":
		t.applyUserChunk(u)
	case "tool_call", "tool_call_update":
		e, ok := t.tools[u.ToolCallID]
		if !ok {
			e = t.push(&entry{kind: kindTool, id: u.ToolCallID, final: true})
			t.tools[u.ToolCallID] = e
		}
		if u.Title != "" {
			e.title = u.Title
		}
		if u.ToolKind != "" {
			e.toolKind = u.ToolKind
		}
		if u.Status != "" {
			e.status = u.Status
		}
		if out := u.ToolText(); out != "" {
			e.output = out
		}
		e.cache = ""
		t.markDirty(e.index)
	case "plan":
		for i := len(t.entries) - 1; i >= 0; i-- {
			if t.entries[i].kind == kindPlan {
				t.entries[i].plan = u.Entries
				t.entries[i].cache = ""
				t.markDirty(i)
				return
			}
		}
		t.push(&entry{kind: kindPlan, plan: u.Entries, final: true})
	}
}

func (t *transcript) applyUserChunk(u acp.SessionUpdate) {
	b, ok := u.Chunk()
	if !ok {
		return
	}
	l := t.last()
	if l == nil || l.kind != kindUser || l.final {
		l = t.push(&entry{kind: kindUser})
	}
	switch b.Type {
	case "text":
		if names, ok := skills.ParseHeader(b.Text); ok {
			l.skills = append(l.skills, names...)
		} else {
			l.text += b.Text
		}
	case "resource_link", "resource":
		uri := b.URI
		if b.Resource != nil {
			uri = b.Resource.URI
		}
		if strings.HasSuffix(uri, "/SKILL.md") {
			name := filepath.Base(filepath.Dir(uri))
			if !contains(l.skills, name) {
				l.skills = append(l.skills, name)
			}
		} else {
			l.text += "[" + filepath.Base(uri) + "]"
		}
	}
	l.cache = ""
	t.markDirty(l.index)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// render returns the full transcript. Entries before the earliest dirty
// index reuse the previously joined prefix (cuts), so a refresh after a small
// append or a streaming chunk only re-renders the changed suffix (#111).
// Entries rendering to "" contribute nothing and no separator, matching the
// previous strings.Join over non-empty parts.
func (t *transcript) render() string {
	start := t.built
	if t.dirtyFrom < start {
		start = t.dirtyFrom
	}
	if start == len(t.entries) && t.built == len(t.entries) {
		return t.joined
	}
	if start > len(t.entries) {
		start = len(t.entries)
	}
	if start > 0 && (t.cuts == nil || len(t.cuts) <= start) {
		start = 0 // inconsistent incremental state: fall back to a full rebuild
	}

	var b strings.Builder
	if start > 0 {
		b.WriteString(t.joined[:t.cuts[start]])
	}
	cuts := make([]int, 0, len(t.entries)+1)
	if start > 0 {
		cuts = append(cuts, t.cuts[:start+1]...)
	} else {
		cuts = append(cuts, 0)
	}
	for i := start; i < len(t.entries); i++ {
		e := t.entries[i]
		if e.cache == "" {
			e.cache = t.renderEntry(e)
		}
		if e.cache != "" {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(e.cache)
		}
		cuts = append(cuts, b.Len())
	}
	t.joined = b.String()
	t.cuts = cuts
	t.built = len(t.entries)
	t.dirtyFrom = len(t.entries)
	return t.joined
}

// prefixed wraps text under a gutter made of a first-line and continuation
// prefix, keeping padding within the transcript width.
func (t *transcript) prefixed(text, first, cont string, st lipgloss.Style) string {
	w := max(t.width-ansi.StringWidth(first), 10)
	lines := strings.Split(wordwrap.String(strings.TrimSpace(text), w), "\n")
	out := make([]string, len(lines))
	for i, l := range lines {
		if l == "" {
			out[i] = strings.TrimRight(cont, " ")
			continue
		}
		if i == 0 {
			out[i] = first + st.Render(l)
		} else {
			out[i] = cont + st.Render(l)
		}
	}
	return strings.Join(out, "\n")
}

func (t *transcript) renderEntry(e *entry) string {
	switch e.kind {
	case kindUser:
		return t.renderUser(e)
	case kindAgent:
		return t.renderAgent(e)
	case kindThought:
		return t.renderThought(e)
	case kindTool:
		return t.renderTool(e)
	case kindPlan:
		return t.renderPlan(e)
	case kindInfo:
		return t.prefixed(e.text, styleSecondary.Render("ℹ")+" ", "  ", styleMuted)
	case kindError:
		return t.prefixed(e.text, styleErr.Render("✗")+" ", "  ", styleErr)
	}
	return ""
}

func (t *transcript) renderUser(e *entry) string {
	var lines []string
	if len(e.skills) > 0 {
		names := make([]string, len(e.skills))
		for i, s := range e.skills {
			names[i] = styleAccent.Render(s)
		}
		line := styleSecondary.Render("◇") + " " + strings.Join(names, "  ")
		lines = append(lines, ansi.Truncate(line, max(t.width, 10), "…"))
	}
	bar := styleAccent.Render("▌") + " "
	if txt := strings.TrimSpace(e.text); txt != "" {
		parts := strings.Split(wordwrap.String(txt, max(t.width-2, 10)), "\n")
		for _, l := range parts {
			if l == "" {
				lines = append(lines, strings.TrimRight(bar, " "))
				continue
			}
			lines = append(lines, bar+l)
		}
	}
	return strings.Join(lines, "\n")
}

func (t *transcript) renderAgent(e *entry) string {
	txt := strings.TrimSpace(e.text)
	if txt == "" {
		return ""
	}
	if e.final && t.md != nil {
		if out, err := t.md.Render(txt); err == nil {
			return indentBlock(trimBlock(out), "  ")
		}
	}
	return t.prefixed(txt, styleSecondary.Render("│")+" ", styleSecondary.Render("│")+" ", lipgloss.NewStyle())
}

// indentBlock prefixes every non-empty line with prefix and trims trailing
// whitespace while preserving ANSI sequences.
func indentBlock(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, " \t\r")
		if l == "" {
			lines[i] = ""
			continue
		}
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

func trimBlock(s string) string {
	lines := strings.Split(strings.Trim(s, "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func (t *transcript) renderThought(e *entry) string {
	txt := strings.TrimSpace(e.text)
	if !t.showThought {
		n := strings.Count(txt, "\n") + 1
		return styleSecondary.Render("✳") + " " +
			styleMuted.Render(tr("thinking", "pensamento")) + "  " +
			styleFaint.Render(trf("%d lines · ctrl+t shows", "%d linhas · ctrl+t mostra", n))
	}
	head := styleSecondary.Render("✳") + " " + styleMuted.Render(tr("thinking", "pensamento"))
	body := t.prefixed(txt, styleSecondary.Render("│")+" ", styleSecondary.Render("│")+" ", styleThought)
	return head + "\n" + body
}

func (t *transcript) renderPlan(e *entry) string {
	lines := []string{styleSecondary.Render("◇") + " " + styleMuted.Render(tr("plan", "plano"))}
	for _, p := range e.plan {
		icon, st := "○", styleMuted
		pending := true
		switch p.Status {
		case "completed":
			icon, st, pending = "✓", styleOK, false
		case "in_progress":
			icon, st, pending = "◐", styleSecondary, false
		}
		prefix := st.Render(icon) + " "
		parts := strings.Split(wordwrap.String(strings.TrimSpace(p.Content), max(t.width-2, 10)), "\n")
		for i, part := range parts {
			text := part
			if pending || p.Status == "completed" {
				text = styleMuted.Render(part)
			}
			if i == 0 {
				lines = append(lines, prefix+text)
			} else {
				lines = append(lines, "  "+text)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (t *transcript) renderTool(e *entry) string {
	icon, st := "◐", styleSol
	switch e.status {
	case "completed":
		icon, st = "✓", styleOK
	case "failed":
		icon, st = "✗", styleErr
	case "pending":
		icon, st = "○", styleMuted
	}
	title := e.title
	if title == "" {
		title = e.id
	}
	title = strings.ReplaceAll(title, "\n", " ")
	prefix := st.Render(icon) + " "
	prefixW := 2
	if e.toolKind != "" {
		prefix += styleFaint.Render(e.toolKind) + " "
		prefixW += ansi.StringWidth(e.toolKind) + 1
	}
	title = ansi.Truncate(title, max(t.width-prefixW, 10), "…")
	line := prefix + title

	limit := 0
	switch {
	case t.showOutput:
		limit = 12
	case e.status == "failed":
		limit = 2
	}
	raw := strings.TrimSpace(e.output)
	if limit == 0 || raw == "" {
		return line
	}
	out := strings.Split(raw, "\n")
	extra := ""
	if len(out) > limit {
		extra = trf("… +%d lines", "… +%d linhas", len(out)-limit)
		out = out[:limit]
	}
	bar := styleRule.Render("│") + " "
	cont := "  "
	lines := make([]string, 0, len(out)+1)
	for _, l := range out {
		if l == "" {
			lines = append(lines, strings.TrimRight(bar, " "))
			continue
		}
		wrapped := strings.Split(wordwrap.String(l, max(t.width-2, 10)), "\n")
		for _, wl := range wrapped {
			lines = append(lines, bar+styleFaint.Render(wl))
		}
	}
	if extra != "" {
		lines = append(lines, cont+styleFaint.Render(extra))
	}
	return line + "\n" + strings.Join(lines, "\n")
}
