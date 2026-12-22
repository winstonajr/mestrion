package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
)

func TestViewsFitCommonTerminalSizes(t *testing.T) {
	sizes := []struct {
		width  int
		height int
	}{
		{40, 12},
		{64, 18},
		{80, 24},
		{120, 40},
	}

	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m := New(agent.Claude(), nil, Options{Cwd: t.TempDir()}, nil, nil)
			m.sessionID = "session"
			m.modelID = "claude-sonnet"
			m.mode = "code"
			m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})

			assertViewFits(t, m, size.width, size.height)

			m.overlay = overlayThemes
			assertViewFits(t, m, size.width, size.height)

			m.models = testModels
			m.openModelPicker()
			assertViewFits(t, m, size.width, size.height)

			m.openAgentPicker(false)
			assertViewFits(t, m, size.width, size.height)
			setupProfile := agent.Codex()
			m.agents.setupProfile = &setupProfile
			assertViewFits(t, m, size.width, size.height)
			m.agents.setupProfile = nil

			m.overlay = overlayAgentConfirm
			m.agents.selected = agent.Codex()
			assertViewFits(t, m, size.width, size.height)
			m.agents.carryContext = true
			m.agents.contextText = makeContextSummary([]*entry{
				{kind: kindUser, text: "Update `internal/tui/view.go` and keep the compact status visible."},
				{kind: kindAgent, text: strings.Repeat("Context from the current conversation. ", 20)},
			})
			assertViewFits(t, m, size.width, size.height)
			m.agents.carryContext = false

			m.overlay = overlaySkills
			assertViewFits(t, m, size.width, size.height)

			m.overlay = overlaySessions
			assertViewFits(t, m, size.width, size.height)

			m.overlay = overlayPalette
			assertViewFits(t, m, size.width, size.height)

			req := acp.PermissionRequest{}
			req.ToolCall.Title = "Run a command that needs approval"
			req.Options = []acp.PermissionOption{
				{Name: "Allow once"},
				{Name: "Allow for this session"},
				{Name: "Reject"},
				{Name: "Always allow"},
			}
			m.perms = []acp.PermissionEvent{{Params: req}}
			m.overlay = overlayPermission
			assertViewFits(t, m, size.width, size.height)

			m.overlay = overlayNone
			m.tr.appendText(kindUser, "", "A task in the current conversation")
			m.tr.appendText(kindAgent, "", strings.Repeat("A response that wraps across the transcript. ", 20))
			m.refresh()
			assertViewFits(t, m, size.width, size.height)

			m.sugg = make([]acp.Command, 10)
			for i := range m.sugg {
				m.sugg[i] = acp.Command{Name: fmt.Sprintf("command-%d", i), Description: "A command suggestion"}
			}
			m.suggIdx = len(m.sugg) - 1
			m.layout()
			assertViewFits(t, m, size.width, size.height)
		})
	}
}

func TestContentWidthKeepsSideGutters(t *testing.T) {
	tests := []struct {
		name        string
		width       int
		wantContent int
		wantGutter  int
	}{
		{name: "tiny", width: 20, wantContent: 20, wantGutter: 0},
		{name: "narrow", width: 24, wantContent: 22, wantGutter: 1},
		{name: "compact", width: 40, wantContent: 36, wantGutter: 2},
		{name: "medium", width: 80, wantContent: 76, wantGutter: 2},
		{name: "max content", width: 100, wantContent: 96, wantGutter: 2},
		{name: "wide", width: 120, wantContent: 100, wantGutter: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Model{width: tt.width}
			if got := m.contentWidth(); got != tt.wantContent {
				t.Fatalf("contentWidth() = %d, want %d", got, tt.wantContent)
			}
			if got := (tt.width - m.contentWidth()) / 2; got != tt.wantGutter {
				t.Fatalf("side gutter = %d, want %d", got, tt.wantGutter)
			}
		})
	}
}

func TestConversationHasBreathingRoomAboveComposer(t *testing.T) {
	m := New(agent.Claude(), nil, Options{Cwd: t.TempDir()}, nil, nil)
	m.sessionID = "session"
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.tr.appendText(kindAgent, "", strings.Repeat("A long response keeps the transcript full. ", 40))
	m.tr.finalize()
	m.refresh()

	lines := strings.Split(m.View(), "\n")
	for i, line := range lines {
		if strings.Contains(ansi.Strip(line), "❯") {
			if i == 0 || lines[i-1] != "" {
				t.Fatalf("composer should have a blank row above it; line %d is preceded by %q", i, lines[max(i-1, 0)])
			}
			return
		}
	}
	t.Fatal("composer prompt not found in view")
}

func TestComposerGapIsOmittedOnShortTerminals(t *testing.T) {
	m := &Model{height: 11}
	if got := m.composerGapRows(); got != 0 {
		t.Fatalf("composerGapRows() = %d, want 0 on short terminal", got)
	}
}

func assertViewFits(t *testing.T, m *Model, width, height int) {
	t.Helper()
	lines := strings.Split(m.View(), "\n")
	if len(lines) > height {
		panelRows := 0
		panelView := ""
		switch m.overlay {
		case overlayModel:
			panelView = m.viewModelPicker(min(m.contentWidth(), 80), m.vp.Height)
			panelRows = rowCount(panelView)
		case overlayAgentConfirm:
			panelView = m.viewAgentConfirm(m.contentWidth(), m.vp.Height)
			panelRows = rowCount(panelView)
		}
		t.Errorf("overlay %d rendered %d lines in a %d-line terminal (body=%d/%d panel=%d chrome=%d input=%d/%d status=%d)",
			m.overlay, len(lines), height, m.vp.Height, rowCount(m.body()), panelRows, m.chromeHeight(), m.input.Height(), rowCount(m.inputView()), rowCount(m.statusLine()))
		if panelView != "" {
			t.Logf("panel: %q", panelView)
		}
	}

	for i, line := range lines {
		if got := ansi.StringWidth(line); got > width {
			t.Errorf("line %d is %d cells in a %d-column terminal: %q", i+1, got, width, line)
		}
	}
}

func rowCount(s string) int {
	return len(strings.Split(s, "\n"))
}
