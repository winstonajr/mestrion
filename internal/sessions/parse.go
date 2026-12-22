package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

type parserResult struct {
	ID           string
	Title        string
	Cwd          string
	Updated      time.Time
	MessageCount int
	Messages     []Message
	// Malformed counts non-empty lines that failed JSON decoding; MalformedLines
	// holds their 1-based line numbers (#117). Payloads are never retained.
	Malformed      int
	MalformedLines []int
}

var codexUUIDPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func fallbackID(s source) string {
	base := pathBase(s.path)
	if s.agent == AgentCodex {
		return codexIDFromBase(base)
	}
	return strings.TrimSuffix(base, ".jsonl")
}

func pathBase(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func codexIDFromBase(base string) string {
	stem := strings.TrimSuffix(base, ".jsonl")
	if match := codexUUIDPattern.FindString(stem); match != "" {
		return match
	}
	if stem == "" {
		return "codex"
	}
	return stem
}

func forEachLine(r io.Reader, fn func(line []byte, lineNo int)) error {
	br := bufio.NewReader(r)
	lineNo := 0
	for {
		line, err := br.ReadBytes('\n')
		lineNo++
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			fn(trimmed, lineNo)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func parseTimestamp(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func collapseSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func makeTitle(text string) string {
	title := collapseSpace(text)
	if title == "" {
		return ""
	}
	const maxRunes = 80
	runes := []rune(title)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return title
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		parts := make([]string, 0, len(blocks))
		for _, block := range blocks {
			switch strings.ToLower(block.Type) {
			case "text", "input_text", "output_text":
				if strings.TrimSpace(block.Text) != "" {
					parts = append(parts, block.Text)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	var object struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &object); err == nil {
		return object.Text
	}
	return ""
}

type claudeLine struct {
	Type      string `json:"type"`
	Summary   string `json:"summary"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
	IsMeta    bool   `json:"isMeta"`
	Message   struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func parseClaude(s source, r io.Reader, keepMessages bool) (parserResult, error) {
	res := parserResult{ID: strings.TrimSuffix(pathBase(s.path), ".jsonl")}
	var latest time.Time
	var summaryTitle, firstUser string
	err := forEachLine(r, func(line []byte, lineNo int) {
		var entry claudeLine
		if json.Unmarshal(line, &entry) != nil {
			res.Malformed++
			res.MalformedLines = append(res.MalformedLines, lineNo)
			return
		}
		if ts := parseTimestamp(entry.Timestamp); ts.After(latest) {
			latest = ts
		}
		if entry.Cwd != "" {
			res.Cwd = entry.Cwd
		}
		if strings.EqualFold(entry.Type, "summary") {
			if summaryTitle == "" && strings.TrimSpace(entry.Summary) != "" {
				summaryTitle = makeTitle(entry.Summary)
			}
			return
		}
		if entry.IsMeta {
			return
		}
		role := strings.ToLower(entry.Type)
		if role != "user" && role != "assistant" {
			return
		}
		if entry.Message.Role != "" {
			if msgRole := strings.ToLower(entry.Message.Role); msgRole == "user" || msgRole == "assistant" {
				role = msgRole
			}
		}
		text := strings.TrimSpace(contentText(entry.Message.Content))
		if text == "" {
			return
		}
		res.MessageCount++
		if keepMessages {
			res.Messages = append(res.Messages, Message{Role: role, Text: text})
		}
		if role == "user" && firstUser == "" {
			firstUser = makeTitle(text)
		}
	})
	if err != nil {
		return parserResult{}, err
	}
	if summaryTitle != "" {
		res.Title = summaryTitle
	} else {
		res.Title = firstUser
	}
	if !latest.IsZero() {
		res.Updated = latest
	}
	return res, nil
}

type codexEnvelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	ID        string          `json:"id"`
	Cwd       string          `json:"cwd"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
}

type codexPayload struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Timestamp string          `json:"timestamp"`
	Cwd       string          `json:"cwd"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Message   string          `json:"message"`
}

func parseCodex(s source, r io.Reader, keepMessages bool) (parserResult, error) {
	res := parserResult{}
	var latest time.Time
	var metaID, firstUser, lastRole, lastText string
	add := func(role, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		role = strings.ToLower(role)
		if role != "user" && role != "assistant" {
			return
		}
		if role == lastRole && text == lastText {
			return
		}
		lastRole, lastText = role, text
		res.MessageCount++
		if keepMessages {
			res.Messages = append(res.Messages, Message{Role: role, Text: text})
		}
		if role == "user" && firstUser == "" {
			firstUser = makeTitle(text)
		}
	}
	noteTime := func(raw string) {
		if ts := parseTimestamp(raw); ts.After(latest) {
			latest = ts
		}
	}

	err := forEachLine(r, func(line []byte, lineNo int) {
		var env codexEnvelope
		if json.Unmarshal(line, &env) != nil {
			res.Malformed++
			res.MalformedLines = append(res.MalformedLines, lineNo)
			return
		}
		noteTime(env.Timestamp)
		if env.Cwd != "" {
			res.Cwd = env.Cwd
		}
		var payload codexPayload
		hasPayload := len(env.Payload) > 0 && json.Unmarshal(env.Payload, &payload) == nil
		if hasPayload {
			noteTime(payload.Timestamp)
			if payload.Cwd != "" {
				res.Cwd = payload.Cwd
			}
		}
		switch strings.ToLower(env.Type) {
		case "session_meta":
			if hasPayload {
				if payload.ID != "" {
					metaID = payload.ID
				}
				if payload.Cwd != "" {
					res.Cwd = payload.Cwd
				}
			} else if env.ID != "" {
				metaID = env.ID
			}
		case "response_item":
			if !hasPayload {
				return
			}
			ptype := strings.ToLower(payload.Type)
			if ptype != "" && ptype != "message" {
				return
			}
			add(payload.Role, contentText(payload.Content))
		case "event_msg":
			if !hasPayload {
				return
			}
			switch strings.ToLower(payload.Type) {
			case "user_message":
				add("user", payload.Message)
			case "agent_message":
				add("assistant", payload.Message)
			}
		default:
			if env.Role != "" {
				add(env.Role, contentText(env.Content))
			} else if hasPayload && payload.Role != "" {
				add(payload.Role, contentText(payload.Content))
			}
		}
	})
	if err != nil {
		return parserResult{}, err
	}
	if metaID != "" {
		res.ID = metaID
	} else {
		res.ID = fallbackID(s)
	}
	res.Title = firstUser
	if !latest.IsZero() {
		res.Updated = latest
	}
	return res, nil
}
