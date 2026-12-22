// Package sessions lists, searches, and exports local coding-agent session
// transcripts. It is read-only and never sends content anywhere.
package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/backup"
	"github.com/winstonajr/mestrion/internal/i18n"
)

// Agents whose session transcripts can be parsed.
const (
	AgentClaude = "claude"
	AgentCodex  = "codex"
)

// SupportedAgents returns the canonical IDs of agents with session parsers.
func SupportedAgents() []string {
	return []string{AgentClaude, AgentCodex}
}

// Options configures session discovery.
type Options struct {
	Home string
	// Archive reads sessions from a mestrion backup archive instead of Home.
	Archive string
	// Identities decrypt an encrypted Archive.
	Identities []age.Identity
	// Agents filters to canonical agent IDs. A nil slice selects all supported
	// agents; a non-nil empty slice selects none.
	Agents []string
}

// Message is one user or assistant text turn.
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Session describes one transcript file without exposing its contents.
type Session struct {
	ID           string    `json:"id"`
	Agent        string    `json:"agent"`
	Title        string    `json:"title"`
	Cwd          string    `json:"cwd,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	Size         int64     `json:"size"`
	Path         string    `json:"path"`
	Archive      string    `json:"archive,omitempty"`
	MessageCount int       `json:"message_count"`
	// Warnings reports skipped malformed transcript records (#117); omitted
	// when the transcript parsed cleanly.
	Warnings []string `json:"warnings,omitempty"`
}

// Transcript is the full exported conversation for one session.
type Transcript struct {
	ID           string    `json:"id"`
	Agent        string    `json:"agent"`
	Title        string    `json:"title"`
	Cwd          string    `json:"cwd,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	Size         int64     `json:"size"`
	Path         string    `json:"path,omitempty"`
	Archive      string    `json:"archive,omitempty"`
	MessageCount int       `json:"message_count"`
	Messages     []Message `json:"messages"`
	Warnings     []string  `json:"warnings,omitempty"`
}

// Match reports a session matching a search query.
type Match struct {
	Session
	Matches int    `json:"matches"`
	Snippet string `json:"snippet,omitempty"`
}

type source struct {
	agent   string
	path    string
	archive string
	size    int64
	modTime time.Time
}

func (s source) displayPath() string {
	if s.archive != "" {
		return s.archive + ":" + s.path
	}
	return s.path
}

// Session converts the transcript metadata into a list row.
func (t Transcript) Session() Session {
	return Session{
		ID:           t.ID,
		Agent:        t.Agent,
		Title:        t.Title,
		Cwd:          t.Cwd,
		UpdatedAt:    t.UpdatedAt,
		Size:         t.Size,
		Path:         t.Path,
		Archive:      t.Archive,
		MessageCount: t.MessageCount,
		Warnings:     t.Warnings,
	}
}

func agentForRel(rel string) string {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	switch {
	case strings.HasPrefix(rel, ".claude/projects/") && strings.HasSuffix(rel, ".jsonl"):
		return AgentClaude
	case (strings.HasPrefix(rel, ".codex/sessions/") || strings.HasPrefix(rel, ".codex/archived_sessions/")) &&
		strings.HasSuffix(rel, ".jsonl"):
		return AgentCodex
	}
	return ""
}

func agentSelected(filter []string, id string) bool {
	if filter == nil {
		return true
	}
	for _, want := range filter {
		if want == id {
			return true
		}
	}
	return false
}

func discover(opts Options) ([]source, error) {
	home := opts.Home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf(i18n.T("sessions: home directory: %w", "sessions: diretório home: %w"), err)
		}
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("sessions: home directory: %w", "sessions: diretório home: %w"), err)
	}

	var sources []source
	for _, rootRel := range []string{".claude/projects", ".codex/sessions", ".codex/archived_sessions"} {
		root := filepath.Join(home, filepath.FromSlash(rootRel))
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, fs.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(home, path)
			if err != nil {
				return err
			}
			agentID := agentForRel(filepath.ToSlash(rel))
			if agentID == "" || !agentSelected(opts.Agents, agentID) {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			sources = append(sources, source{
				agent:   agentID,
				path:    path,
				size:    info.Size(),
				modTime: info.ModTime(),
			})
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf(i18n.T("sessions: scan %s: %w", "sessions: procurar em %s: %w"), root, err)
		}
	}
	return sources, nil
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.n += int64(n)
	return n, err
}

// walkArchive parses each matching entry before WalkFiles advances its
// callback-scoped reader, retaining only the transcript result needed by fn.
func walkArchive(opts Options, keepMessages bool, fn func(Transcript) error) error {
	err := backup.WalkFiles(opts.Archive, opts.Identities, func(rel string, modTime time.Time, reader io.Reader) error {
		agentID := agentForRel(rel)
		if agentID == "" || !agentSelected(opts.Agents, agentID) {
			return nil
		}
		src := source{agent: agentID, path: rel, archive: opts.Archive, modTime: modTime}
		counted := &countingReader{reader: reader}
		transcript, err := parseSourceReader(src, counted, keepMessages)
		if err != nil {
			return err
		}
		transcript.Size = counted.n
		return fn(transcript)
	})
	if err != nil {
		return fmt.Errorf(i18n.T("sessions: read archive %s: %w", "sessions: ler arquivo %s: %w"), opts.Archive, err)
	}
	return nil
}

func parseSource(s source, keepMessages bool) (tr Transcript, retErr error) {
	rc, err := os.Open(s.path)
	if err != nil {
		return Transcript{}, fmt.Errorf(i18n.T("sessions: open %s: %w", "sessions: abrir %s: %w"), s.displayPath(), err)
	}
	defer func() {
		if err := rc.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("sessions: close %s: %w", "sessions: fechar %s: %w"), s.displayPath(), err))
		}
	}()

	return parseSourceReader(s, rc, keepMessages)
}

func parseSourceReader(s source, reader io.Reader, keepMessages bool) (Transcript, error) {
	var parsed parserResult
	switch s.agent {
	case AgentClaude:
		var err error
		parsed, err = parseClaude(s, reader, keepMessages)
		if err != nil {
			return Transcript{}, fmt.Errorf(i18n.T("sessions: read %s: %w", "sessions: ler %s: %w"), s.displayPath(), err)
		}
	case AgentCodex:
		var err error
		parsed, err = parseCodex(s, reader, keepMessages)
		if err != nil {
			return Transcript{}, fmt.Errorf(i18n.T("sessions: read %s: %w", "sessions: ler %s: %w"), s.displayPath(), err)
		}
	default:
		return Transcript{}, fmt.Errorf(i18n.T("sessions: unsupported agent %q", "sessions: agente não suportado %q"), s.agent)
	}

	updated := parsed.Updated
	if updated.IsZero() {
		updated = s.modTime
	}
	id := parsed.ID
	if id == "" {
		id = fallbackID(s)
	}
	title := parsed.Title
	messages := parsed.Messages
	if !keepMessages {
		messages = nil
	}
	return Transcript{
		ID:           id,
		Agent:        s.agent,
		Title:        title,
		Cwd:          parsed.Cwd,
		UpdatedAt:    updated,
		Size:         s.size,
		Path:         s.path,
		Archive:      s.archive,
		MessageCount: parsed.MessageCount,
		Messages:     messages,
		Warnings:     malformedWarnings(s, parsed),
	}, nil
}

// malformedWarnings builds the #117 diagnostic for skipped records: it names
// the session source and the affected line numbers/count, never the payload.
func malformedWarnings(s source, parsed parserResult) []string {
	if parsed.Malformed == 0 {
		return nil
	}
	shown := parsed.MalformedLines
	suffix := ""
	if len(shown) > 5 {
		shown = shown[:5]
		suffix = ", …"
	}
	lines := make([]string, len(shown))
	for i, n := range shown {
		lines[i] = fmt.Sprint(n)
	}
	return []string{i18n.F("%s: %d malformed record(s) skipped (lines %s%s); transcript was partially read",
		"%s: %d registro(s) malformado(s) ignorado(s) (linhas %s%s); transcrição lida parcialmente",
		s.displayPath(), parsed.Malformed, strings.Join(lines, ", "), suffix)}
}

// List returns sessions discovered locally or inside a backup archive,
// ordered from newest to oldest.
func List(opts Options) ([]Session, error) {
	if opts.Archive != "" {
		out := make([]Session, 0)
		err := walkArchive(opts, false, func(tr Transcript) error {
			out = append(out, tr.Session())
			return nil
		})
		if err != nil {
			return nil, err
		}
		sortSessions(out)
		return out, nil
	}
	sources, err := discover(opts)
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(sources))
	for _, s := range sources {
		tr, err := parseSource(s, false)
		if err != nil {
			return nil, err
		}
		out = append(out, tr.Session())
	}
	sortSessions(out)
	return out, nil
}

func sortSessions(list []Session) {
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].UpdatedAt.After(list[j].UpdatedAt)
		}
		if list[i].ID != list[j].ID {
			return list[i].ID < list[j].ID
		}
		return list[i].Agent < list[j].Agent
	})
}

// Search looks for every whitespace-separated term in each session's title,
// directory, and visible messages. Matching is case-insensitive.
func Search(opts Options, query string) ([]Match, error) {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(terms) == 0 {
		return nil, errors.New(i18n.T("sessions: search query cannot be empty", "sessions: a consulta de busca não pode ficar vazia"))
	}
	if opts.Archive != "" {
		matches := make([]Match, 0)
		err := walkArchive(opts, true, func(tr Transcript) error {
			if match, ok := matchTranscript(tr, terms); ok {
				matches = append(matches, match)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sortMatches(matches)
		return matches, nil
	}
	sources, err := discover(opts)
	if err != nil {
		return nil, err
	}
	matches := make([]Match, 0)
	for _, s := range sources {
		tr, err := parseSource(s, true)
		if err != nil {
			return nil, err
		}
		if match, ok := matchTranscript(tr, terms); ok {
			matches = append(matches, match)
		}
	}
	sortMatches(matches)
	return matches, nil
}

func sortMatches(matches []Match) {
	sort.SliceStable(matches, func(i, j int) bool {
		if !matches[i].UpdatedAt.Equal(matches[j].UpdatedAt) {
			return matches[i].UpdatedAt.After(matches[j].UpdatedAt)
		}
		if matches[i].ID != matches[j].ID {
			return matches[i].ID < matches[j].ID
		}
		return matches[i].Agent < matches[j].Agent
	})
}

func matchTranscript(tr Transcript, terms []string) (Match, bool) {
	parts := []string{tr.Title, tr.Cwd}
	for _, msg := range tr.Messages {
		parts = append(parts, msg.Text)
	}
	haystack := strings.ToLower(strings.Join(parts, "\n"))
	count := 0
	for _, term := range terms {
		n := strings.Count(haystack, term)
		if n == 0 {
			return Match{}, false
		}
		count += n
	}
	snippet := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		low := strings.ToLower(part)
		for _, term := range terms {
			if strings.Contains(low, term) {
				snippet = snippetAround(part, term, 120)
				break
			}
		}
		if snippet != "" {
			break
		}
	}
	return Match{Session: tr.Session(), Matches: count, Snippet: snippet}, true
}

func snippetAround(text, term string, width int) string {
	text = collapseSpace(text)
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	lower := []rune(strings.ToLower(text))
	termRunes := []rune(strings.ToLower(term))
	idx := -1
	for i := 0; i+len(termRunes) <= len(lower); i++ {
		if string(lower[i:i+len(termRunes)]) == string(termRunes) {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = 0
	}
	start := idx - width/2
	if start < 0 {
		start = 0
	}
	end := start + width
	if end > len(runes) {
		end = len(runes)
		start = max(0, end-width)
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

// Load returns the full transcript for a session ID.
func Load(opts Options, id string) (Transcript, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Transcript{}, errors.New(i18n.T("sessions: session ID not provided", "sessions: ID da sessão não informado"))
	}
	if opts.Archive != "" {
		var found Transcript
		var foundCount int
		var foundAgents []string
		err := walkArchive(opts, true, func(tr Transcript) error {
			if tr.ID != id {
				return nil
			}
			foundCount++
			foundAgents = append(foundAgents, tr.Agent)
			if foundCount == 1 {
				found = tr
			} else {
				found.Messages = nil
			}
			return nil
		})
		if err != nil {
			return Transcript{}, err
		}
		switch foundCount {
		case 0:
			return Transcript{}, fmt.Errorf(i18n.T("sessions: session %q not found", "sessions: sessão %q não encontrada"), id)
		case 1:
			return found, nil
		default:
			return Transcript{}, fmt.Errorf(i18n.T("sessions: session ID %q is ambiguous across %s; use --agent or --archive to narrow it",
				"sessions: o ID de sessão %q é ambíguo entre %s; use --agent ou --archive para restringir"),
				id, strings.Join(foundAgents, ", "))
		}
	}
	sources, err := discover(opts)
	if err != nil {
		return Transcript{}, err
	}
	var found []source
	var foundAgents []string
	for _, s := range sources {
		tr, err := parseSource(s, false)
		if err != nil {
			return Transcript{}, err
		}
		if tr.ID == id {
			found = append(found, s)
			foundAgents = append(foundAgents, s.agent)
		}
	}
	switch len(found) {
	case 0:
		return Transcript{}, fmt.Errorf(i18n.T("sessions: session %q not found", "sessions: sessão %q não encontrada"), id)
	case 1:
		return parseSource(found[0], true)
	default:
		return Transcript{}, fmt.Errorf(i18n.T("sessions: session ID %q is ambiguous across %s; use --agent or --archive to narrow it",
			"sessions: o ID de sessão %q é ambíguo entre %s; use --agent ou --archive para restringir"),
			id, strings.Join(foundAgents, ", "))
	}
}

// ExportJSON renders a transcript as indented JSON.
func ExportJSON(t Transcript) ([]byte, error) {
	if t.Messages == nil {
		t.Messages = []Message{}
	}
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return nil, fmt.Errorf(i18n.T("sessions: encode JSON: %w", "sessions: codificar JSON: %w"), err)
	}
	return append(b, '\n'), nil
}

// ExportMarkdown renders a transcript as a readable Markdown document.
func ExportMarkdown(t Transcript) string {
	title := t.Title
	if title == "" {
		title = t.ID
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- Agent: %s\n", agentDisplayName(t.Agent))
	fmt.Fprintf(&b, "- Session: %s\n", t.ID)
	if t.Cwd != "" {
		fmt.Fprintf(&b, "- Directory: %s\n", t.Cwd)
	}
	if !t.UpdatedAt.IsZero() {
		fmt.Fprintf(&b, "- Updated: %s\n", t.UpdatedAt.UTC().Format(time.RFC3339))
	}
	b.WriteString("\n")
	if len(t.Messages) == 0 {
		b.WriteString(i18n.T("_No messages found._", "_Nenhuma mensagem encontrada._"))
		b.WriteString("\n")
		return b.String()
	}
	for _, msg := range t.Messages {
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", roleDisplayName(msg.Role), strings.TrimSpace(msg.Text))
	}
	return b.String()
}

func agentDisplayName(id string) string {
	switch id {
	case AgentClaude:
		return "Claude Code"
	case AgentCodex:
		return "Codex"
	default:
		return id
	}
}

func roleDisplayName(role string) string {
	switch strings.ToLower(role) {
	case "user":
		return "User"
	case "assistant":
		return "Assistant"
	case "system":
		return "System"
	default:
		return role
	}
}
