// Package fakeagent implements a small ACP server for tests and local demos.
package fakeagent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Cwd       string `json:"cwd"`
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	} `json:"params"`
}

type session struct {
	id, cwd string
}

// Serve responds to the ACP methods used by Mestrion over newline-delimited
// JSON-RPC on r and w.
func Serve(r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var writeMu sync.Mutex
	write := func(value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encode fake ACP response: %w", err)
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprintln(w, string(data)); err != nil {
			return fmt.Errorf("write fake ACP response: %w", err)
		}
		return nil
	}
	sessions := make(map[string]session)
	nextSession := 0
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		if req.Method == "" {
			continue
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1}
		case "session/new":
			nextSession++
			id := fmt.Sprintf("fake-%d", nextSession)
			sessions[id] = session{id: id, cwd: req.Params.Cwd}
			result = map[string]any{
				"sessionId": id,
				"models": map[string]any{
					"currentModelId": "fake-model",
					"availableModels": []any{map[string]string{
						"modelId": "fake-model", "name": "Fake Model",
					}},
				},
				"modes": map[string]any{
					"currentModeId": "default",
					"availableModes": []any{
						map[string]string{"id": "default", "name": "Default"},
						map[string]string{"id": "plan", "name": "Plan"},
					},
				},
			}
		case "session/load":
			id := req.Params.SessionID
			s := sessions[id]
			result = map[string]any{"sessionId": id, "cwd": s.cwd}
		case "session/list":
			var listed []any
			for _, s := range sessions {
				listed = append(listed, map[string]string{
					"sessionId": s.id, "cwd": s.cwd, "title": "Fake session",
				})
			}
			result = map[string]any{"sessions": listed}
		case "session/prompt":
			text := ""
			if len(req.Params.Prompt) > 0 {
				text = req.Params.Prompt[len(req.Params.Prompt)-1].Text
			}
			if err := write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": req.Params.SessionID,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]string{"type": "text", "text": "Fake agent received: " + text},
					},
				},
			}); err != nil {
				return err
			}
			result = map[string]string{"stopReason": "end_turn"}
		case "session/set_model", "session/set_mode", "session/set_config_option":
			result = map[string]any{}
		case "session/cancel":
			continue
		default:
			if len(req.ID) == 0 {
				continue
			}
			if err := write(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": -32601, "message": "unsupported method: " + req.Method},
			}); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 {
			continue
		}
		if err := write(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read fake ACP request: %w", err)
	}
	return nil
}
