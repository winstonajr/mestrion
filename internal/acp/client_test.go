package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestMain doubles as a fake ACP agent when re-executed with FAKE_AGENT=1.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_AGENT") == "1" {
		fakeAgent()
		return
	}
	os.Exit(m.Run())
}

func fakeAgent() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	out := func(s string) { fmt.Println(s) }
	for in.Scan() {
		var m message
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		id := string(m.ID)
		switch m.Method {
		case "initialize":
			out(`{"jsonrpc":"2.0","id":` + id + `,"result":{"protocolVersion":1}}`)
		case "session/new":
			out(`{"jsonrpc":"2.0","id":` + id + `,"result":{"sessionId":"s1","modes":{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"}]}}}`)
		case "session/prompt":
			out(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ola"}}}}`)
			out(`{"jsonrpc":"2.0","id":900,"method":"session/request_permission","params":{"sessionId":"s1","toolCall":{"toolCallId":"t1","title":"ls","kind":"execute"},"options":[{"optionId":"a","name":"Permitir","kind":"allow_once"}]}}`)
		case "fail":
			out(`{"jsonrpc":"2.0","id":` + id + `,"error":{"code":-32000,"message":"boom"}}`)
		default:
			if m.Method == "" && string(m.ID) == "900" {
				out(`{"jsonrpc":"2.0","id":1000,"result":{"stopReason":"end_turn"}}`)
			}
		}
	}
}

func startFake(t *testing.T) *Client {
	t.Helper()
	t.Setenv("FAKE_AGENT", "1")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c, err := Start(ctx, os.Args[0], nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCallAndError(t *testing.T) {
	c := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := c.Initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	st, err := c.NewSession(ctx, "/tmp")
	if err != nil || st.SessionID != "s1" || st.Modes == nil || st.Modes.CurrentModeID != "default" {
		t.Fatalf("new session = %+v, %v", st, err)
	}
	if err := c.Call(ctx, "fail", nil, nil); err == nil {
		t.Fatal("expected rpc error")
	}
}

func TestUpdatesAndPermissionFlow(t *testing.T) {
	c := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := c.Prompt(ctx, "s1", []ContentBlock{TextBlock("oi")})
		done <- err
	}()

	var gotText, gotPerm bool
	for !(gotText && gotPerm) {
		select {
		case ev := <-c.Events():
			switch ev := ev.(type) {
			case UpdateEvent:
				b, ok := ev.Update.Chunk()
				gotText = ok && b.Text == "ola"
			case PermissionEvent:
				gotPerm = ev.Params.Options[0].OptionID == "a"
				if err := c.SelectPermission(ev.ID, "a"); err != nil {
					t.Fatal(err)
				}
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for events")
		}
	}
	_ = done
}

func TestExitEventAndPendingCallsFail(t *testing.T) {
	c := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()

	for ev := range c.Events() {
		if _, ok := ev.(ExitEvent); ok {
			break
		}
	}
	if err := c.Call(ctx, "initialize", nil, nil); err == nil {
		t.Fatal("call after exit should fail")
	}
}

func TestCloseWaitsForRepeatedAgentProcesses(t *testing.T) {
	for i := 0; i < 5; i++ {
		c := startFake(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := c.Initialize(ctx); err != nil {
			cancel()
			t.Fatal(err)
		}
		cancel()
		if err := c.Close(); err != nil {
			t.Fatalf("close process %d: %v", i, err)
		}
		select {
		case <-c.done:
		default:
			t.Fatalf("process %d has not exited after Close returned", i)
		}
		if c.cmd.ProcessState == nil || !c.cmd.ProcessState.Exited() {
			t.Fatalf("process %d is still running", i)
		}
	}
}

func TestSessionUpdateDecoding(t *testing.T) {
	var u SessionUpdate
	raw := `{"sessionUpdate":"tool_call_update","toolCallId":"x","status":"completed","content":[{"type":"content","content":{"type":"text","text":"saida"}}]}`
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	if u.ToolText() != "saida" {
		t.Errorf("ToolText = %q", u.ToolText())
	}
	if _, ok := u.Chunk(); ok {
		t.Error("array content must not decode as chunk")
	}
}
