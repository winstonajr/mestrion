package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/acp"
)

func update(t *testing.T, raw string) acp.SessionUpdate {
	t.Helper()
	var u acp.SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAgentChunksMergeAndFinalize(t *testing.T) {
	tr := newTranscript(true)
	tr.setWidth(80)
	tr.apply(update(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Ol"}}`))
	tr.apply(update(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"a **mundo**"}}`))
	if len(tr.entries) != 1 || tr.entries[0].text != "Ola **mundo**" {
		t.Fatalf("entries = %+v", tr.entries)
	}
	if out := tr.render(); !strings.Contains(out, "**mundo**") {
		t.Errorf("streaming text should render without parsing incomplete markdown: %q", out)
	}
	tr.finalize()
	if out := tr.render(); !strings.Contains(out, "mundo") || strings.Contains(out, "**") {
		t.Errorf("markdown not rendered: %q", out)
	}
}

func TestToolCallLifecycle(t *testing.T) {
	tr := newTranscript(true)
	tr.setWidth(80)
	tr.apply(update(t, `{"sessionUpdate":"tool_call","toolCallId":"1","title":"ls","kind":"execute","status":"in_progress"}`))
	tr.apply(update(t, `{"sessionUpdate":"tool_call_update","toolCallId":"1","status":"failed","content":[{"type":"content","content":{"type":"text","text":"erro x"}}]}`))
	if len(tr.entries) != 1 {
		t.Fatalf("tool call duplicated: %d entries", len(tr.entries))
	}
	out := tr.render()
	if !strings.Contains(out, "✗") || !strings.Contains(out, "erro x") {
		t.Errorf("failed tool should show error output: %q", out)
	}
}

func TestReplayedUserMessageShowsSkillChips(t *testing.T) {
	tr := newTranscript(true)
	tr.setWidth(80)
	tr.apply(update(t, `{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Ative e siga as instruções das skills anexadas nesta tarefa:\n- golang-testing (arquivos relativos ficam em /x)"}}`))
	tr.apply(update(t, `{"sessionUpdate":"user_message_chunk","content":{"type":"resource_link","uri":"file:///x/golang-testing/SKILL.md","name":"SKILL.md"}}`))
	tr.apply(update(t, `{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"escreva testes"}}`))
	e := tr.entries[0]
	if len(tr.entries) != 1 || len(e.skills) != 1 || e.skills[0] != "golang-testing" || e.text != "escreva testes" {
		t.Fatalf("entry = %+v", e)
	}
}

func TestThoughtCollapsedByDefault(t *testing.T) {
	tr := newTranscript(true)
	tr.setWidth(80)
	tr.apply(update(t, `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"segredo interno"}}`))
	if out := tr.render(); strings.Contains(out, "segredo") {
		t.Errorf("thought leaked while collapsed: %q", out)
	}
	tr.showThought = true
	tr.invalidate()
	if out := tr.render(); !strings.Contains(out, "segredo") {
		t.Errorf("thought hidden when expanded: %q", out)
	}
}

// #111: a long transcript renders fully (scrollback preserved), renders
// incrementally after appends/streaming mutations, and survives resize and
// visibility toggles.
func TestLongTranscriptIncrementalRender(t *testing.T) {
	tr := newTranscript(true)
	tr.setWidth(80)
	const n = 5000
	for i := 0; i < n; i++ {
		tr.info("entry-marker-" + itoa(i))
	}
	out := tr.render()
	if !strings.Contains(out, "entry-marker-0") || !strings.Contains(out, "entry-marker-4999") {
		t.Fatal("long transcript render lost entries")
	}
	if tr.built != n || tr.dirtyFrom != n {
		t.Fatalf("after render built=%d dirtyFrom=%d, want both %d", tr.built, tr.dirtyFrom, n)
	}
	// Re-render with no changes reuses the joined prefix verbatim.
	if again := tr.render(); again != out {
		t.Fatal("unchanged re-render changed output")
	}

	// Streaming into the tail entry only rebuilds from that entry onward.
	tr.appendText(kindAgent, "m1", "streamed-tail-text")
	if tr.dirtyFrom != n {
		t.Fatalf("streaming append dirtyFrom=%d, want tail index %d", tr.dirtyFrom, n)
	}
	tr.appendText(kindAgent, "m1", " more")
	out = tr.render()
	if !strings.Contains(out, "streamed-tail-text more") || !strings.Contains(out, "entry-marker-0") {
		t.Fatal("incremental tail render lost history or new text")
	}

	// Mutating an old entry (tool update path) rebuilds from that entry but
	// keeps everything before it.
	tr.push(&entry{kind: kindTool, id: "t1", title: "run", final: true})
	_ = tr.render()
	tool := tr.entries[n+1]
	tool.status = "failed"
	tool.output = "boom-output"
	tool.cache = ""
	tr.markDirty(tool.index)
	out = tr.render()
	if !strings.Contains(out, "boom-output") || !strings.Contains(out, "entry-marker-4999") {
		t.Fatal("old-entry update lost history")
	}

	// Thought toggle + resize invalidate everything and still render fully.
	tr.apply(update(t, `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"deep thought secret"}}`))
	tr.finalize()
	tr.showThought = true
	tr.invalidate()
	tr.setWidth(40)
	out = tr.render()
	if !strings.Contains(out, "deep thought secret") || !strings.Contains(out, "entry-marker-1234") {
		t.Fatal("toggle/resize render lost content")
	}
	if len(tr.entries) != n+3 {
		t.Fatalf("entries retained = %d, want full scrollback %d", len(tr.entries), n+3)
	}
}

func BenchmarkTranscriptRenderLong(b *testing.B) {
	tr := newTranscript(true)
	tr.setWidth(80)
	for i := 0; i < 20000; i++ {
		tr.info("bench-entry-" + itoa(i))
	}
	_ = tr.render()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.info("bench-tail")
		_ = tr.render() // one appended entry per refresh: suffix-only rebuild
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [12]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}
