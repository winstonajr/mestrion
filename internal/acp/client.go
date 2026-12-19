// Package acp implements a minimal Agent Client Protocol client that drives
// an ACP-speaking agent process over stdio JSON-RPC.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

var ErrClosed = errors.New("acp: connection closed")

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("acp: rpc error %d: %s", e.Code, e.Message) }

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type response struct {
	result json.RawMessage
	err    error
}

type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writeM sync.Mutex

	nextID   atomic.Int64
	pendingM sync.Mutex
	pending  map[int64]chan response
	closed   bool
	done     chan struct{}
	closeMu  sync.Mutex

	events chan Event
}

// Start launches the agent binary and begins reading its output.
func Start(ctx context.Context, bin string, args []string, stderr io.Writer) (*Client, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acp: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("acp: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("acp: start %s: %w", bin, err)
	}
	c := &Client{
		cmd:     cmd,
		stdin:   stdin,
		pending: make(map[int64]chan response),
		done:    make(chan struct{}),
		events:  make(chan Event, 256),
	}
	go c.readLoop(stdout)
	return c, nil
}

// Events is closed after the agent process exits and an ExitEvent was sent.
func (c *Client) Events() <-chan Event { return c.events }

func (c *Client) readLoop(stdout io.Reader) {
	r := bufio.NewReaderSize(stdout, 1<<20)
	var loopErr error
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			c.dispatch(line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				loopErr = fmt.Errorf("acp: read: %w", err)
			}
			break
		}
	}
	if waitErr := c.cmd.Wait(); waitErr != nil && loopErr == nil {
		loopErr = fmt.Errorf("acp: agent exited: %w", waitErr)
	}
	c.pendingM.Lock()
	c.closed = true
	for id, ch := range c.pending {
		ch <- response{err: ErrClosed}
		delete(c.pending, id)
	}
	c.pendingM.Unlock()
	c.events <- ExitEvent{Err: loopErr}
	close(c.events)
	close(c.done)
}

func (c *Client) dispatch(line []byte) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		return
	}
	switch {
	case m.Method == "" && len(m.ID) > 0:
		var id int64
		if err := json.Unmarshal(m.ID, &id); err != nil {
			return
		}
		c.pendingM.Lock()
		ch, ok := c.pending[id]
		delete(c.pending, id)
		c.pendingM.Unlock()
		if !ok {
			return
		}
		if m.Error != nil {
			ch <- response{err: m.Error}
			return
		}
		ch <- response{result: m.Result}
	case m.Method == "session/update":
		var p struct {
			SessionID string        `json:"sessionId"`
			Update    SessionUpdate `json:"update"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return
		}
		c.events <- UpdateEvent{SessionID: p.SessionID, Update: p.Update}
	case m.Method == "session/request_permission" && len(m.ID) > 0:
		var p PermissionRequest
		if err := json.Unmarshal(m.Params, &p); err != nil {
			_ = c.respondError(m.ID, -32602, "invalid params")
			return
		}
		c.events <- PermissionEvent{ID: m.ID, Params: p}
	case len(m.ID) > 0:
		_ = c.respondError(m.ID, -32601, "method not supported by client: "+m.Method)
	}
}

func (c *Client) write(m message) error {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("acp: marshal: %w", err)
	}
	b = append(b, '\n')
	c.writeM.Lock()
	defer c.writeM.Unlock()
	if _, err := c.stdin.Write(b); err != nil {
		return fmt.Errorf("acp: write: %w", err)
	}
	return nil
}

// Call sends a request and waits for its response, decoding it into result
// when result is non-nil.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("acp: marshal %s params: %w", method, err)
	}
	id := c.nextID.Add(1)
	ch := make(chan response, 1)
	c.pendingM.Lock()
	if c.closed {
		c.pendingM.Unlock()
		return ErrClosed
	}
	c.pending[id] = ch
	c.pendingM.Unlock()

	idRaw, _ := json.Marshal(id)
	if err := c.write(message{ID: idRaw, Method: method, Params: raw}); err != nil {
		c.forget(id)
		return err
	}
	select {
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	case resp := <-ch:
		if resp.err != nil {
			return fmt.Errorf("%s: %w", method, resp.err)
		}
		if result == nil || len(resp.result) == 0 {
			return nil
		}
		if err := json.Unmarshal(resp.result, result); err != nil {
			return fmt.Errorf("acp: decode %s result: %w", method, err)
		}
		return nil
	}
}

func (c *Client) forget(id int64) {
	c.pendingM.Lock()
	delete(c.pending, id)
	c.pendingM.Unlock()
}

func (c *Client) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("acp: marshal %s params: %w", method, err)
	}
	return c.write(message{Method: method, Params: raw})
}

// Respond answers a request initiated by the agent.
func (c *Client) Respond(id json.RawMessage, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("acp: marshal response: %w", err)
	}
	return c.write(message{ID: id, Result: raw})
}

func (c *Client) respondError(id json.RawMessage, code int, msg string) error {
	return c.write(message{ID: id, Error: &rpcError{Code: code, Message: msg}})
}

// Close stops the agent; the read loop then drains and closes Events.
func (c *Client) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if err := c.stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("acp: close stdin: %w", err)
	}
	select {
	case <-c.done:
		return nil
	case <-time.After(2 * time.Second):
	}
	if c.cmd.Process != nil {
		if err := c.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("acp: stop agent process: %w", err)
		}
	}
	select {
	case <-c.done:
		return nil
	case <-time.After(2 * time.Second):
		return errors.New("acp: timed out waiting for agent process to exit")
	}
}
