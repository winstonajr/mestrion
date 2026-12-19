package fakeagent

import (
	"bytes"
	"strings"
	"testing"
)

func TestServeACPRequests(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/work"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"fake-1","prompt":[{"type":"text","text":"hello"}]}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err := Serve(strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	for _, expected := range []string{
		`"protocolVersion":1`,
		`"sessionId":"fake-1"`,
		`"Fake agent received: hello"`,
		`"stopReason":"end_turn"`,
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("fake ACP output missing %s: %s", expected, got)
		}
	}
}
