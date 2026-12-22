package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
)

func TestCollectEventBatchCoalescesUpdates(t *testing.T) {
	ch := make(chan acp.Event, 2)
	first := acp.UpdateEvent{Update: acp.SessionUpdate{Kind: "agent_message_chunk"}}
	ch <- acp.UpdateEvent{Update: acp.SessionUpdate{Kind: "agent_message_chunk"}}
	ch <- acp.UpdateEvent{Update: acp.SessionUpdate{Kind: "agent_message_chunk"}}
	close(ch)

	events := collectEventBatch(ch, first)

	if len(events) != 3 {
		t.Fatalf("batched events = %d, want 3", len(events))
	}
}

func TestCollectEventBatchDoesNotDelayPermissionEvents(t *testing.T) {
	ch := make(chan acp.Event, 2)
	permission := acp.PermissionEvent{}
	ch <- permission
	ch <- acp.UpdateEvent{}

	events := collectEventBatch(ch, acp.UpdateEvent{})

	if len(events) != 2 {
		t.Fatalf("batched events = %d, want updates then permission", len(events))
	}
	if _, ok := events[1].(acp.PermissionEvent); !ok {
		t.Fatalf("last batched event = %T, want permission event", events[1])
	}
	if len(ch) != 1 {
		t.Fatalf("events after permission = %d, want 1 queued update", len(ch))
	}
}

func TestCollectEventBatchReturnsUrgentFirstEventImmediately(t *testing.T) {
	ch := make(chan acp.Event, 1)
	ch <- acp.UpdateEvent{}

	events := collectEventBatch(ch, acp.PermissionEvent{})

	if len(events) != 1 {
		t.Fatalf("batched events = %d, want only the permission event", len(events))
	}
	if len(ch) != 1 {
		t.Fatalf("queued events = %d, want update untouched", len(ch))
	}
}

var testModels = []acp.Model{
	{ModelID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
	{ModelID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)"},
	{ModelID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
	{ModelID: "gemini-pro-orchestrator", Name: "Orchestrator (Carbon)"},
	{ModelID: "claude-opus-5-5-medium", Name: "Claude Opus 5.5 (Medium)"},
}

func TestBuildFamiliesGroupsAndSortsLevels(t *testing.T) {
	fams := buildFamilies(testModels)
	if len(fams) != 3 {
		t.Fatalf("families = %+v", fams)
	}
	neon := fams[0]
	var labels []string
	for _, l := range neon.levels {
		labels = append(labels, l.label)
	}
	if neon.name != "Gemini 4 Neon" || len(labels) != 3 || labels[0] != "Low" || labels[1] != "High" || labels[2] != "Extra" {
		t.Errorf("neon = %s %v", neon.name, labels)
	}
}

func TestApplyConfigResolvesModelID(t *testing.T) {
	m := &Model{models: testModels}
	m.applyConfig([]acp.ConfigOption{
		{ID: "model", CurrentValue: "gemini-4-neon"},
		{ID: "thought_level", CurrentValue: "xhigh"},
		{ID: "mode", CurrentValue: "plan"},
	})
	if m.modelID != "gemini-4-neon-xhigh" || m.mode != "plan" {
		t.Errorf("modelID=%q mode=%q", m.modelID, m.mode)
	}

	m.applyConfig([]acp.ConfigOption{
		{ID: "model", CurrentValue: "gemini-pro-orchestrator"},
		{ID: "thought_level", CurrentValue: "high"},
	})
	if m.modelID != "gemini-pro-orchestrator" {
		t.Errorf("orchestrator without level: modelID=%q", m.modelID)
	}
}

func TestModelNameFallsBackToID(t *testing.T) {
	m := &Model{models: testModels, modelID: "gemini-4-neon-low"}
	if f, l := m.modelName(); f != "Gemini 4 Neon" || l != "Low" {
		t.Errorf("modelName = %q %q", f, l)
	}
	m.modelID = "desconhecido"
	if f, l := m.modelName(); f != "desconhecido" || l != "" {
		t.Errorf("fallback = %q %q", f, l)
	}
}

func TestModelSlashCommandAliases(t *testing.T) {
	m := &Model{}
	if !m.isLocal("model") || !m.isLocal("modelo") {
		t.Fatal("model command alias is not recognized as local")
	}
}

func TestSuggestionsUseLocalizedNamesAndDeduplicateAgentCommands(t *testing.T) {
	tests := []struct {
		name     string
		locale   string
		wantName string
	}{
		{name: "English", locale: "en", wantName: "model"},
		{name: "Brazilian Portuguese", locale: "pt-BR", wantName: "modelo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTUILanguage(t, tt.locale)
			m := New(agent.Claude(), nil, Options{}, nil, nil)
			m.commands = []acp.Command{
				{Name: "model", Description: "Agent duplicate"},
				{Name: "modelo", Description: "Agent alias"},
				{Name: "model", Description: "Repeated agent command"},
			}
			m.input.SetValue("/mod")

			m.updateSuggestions()

			var got []string
			for _, command := range m.sugg {
				got = append(got, command.Name)
			}
			if !reflect.DeepEqual(got, []string{tt.wantName}) {
				t.Fatalf("suggestions = %v, want only %q", got, tt.wantName)
			}
		})
	}
}

func setTUILanguage(t *testing.T, language string) {
	t.Helper()
	if err := i18n.SetOverride(language); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.SetOverride(""); err != nil {
			t.Error(err)
		}
	})
}

func TestThemeSlashCommandOpensPicker(t *testing.T) {
	m := New(agent.Profile{}, nil, Options{Theme: defaultThemeID}, nil, nil)
	if _, ok := m.runLocalCommand("/theme"); !ok {
		t.Fatal("/theme was not handled locally")
	}
	if m.overlay != overlayThemes {
		t.Fatalf("/theme opened overlay %d, want theme picker", m.overlay)
	}
	m.closeOverlay()
	if _, ok := m.runLocalCommand("/tema"); !ok || m.overlay != overlayThemes {
		t.Fatal("/tema was not handled locally")
	}
}

func TestKeyboardShortcutsAreReachableFromPaletteAndClose(t *testing.T) {
	setTUILanguage(t, "en")
	m := New(agent.Claude(), nil, Options{Theme: defaultThemeID}, nil, nil)
	m.openPalette()
	m.pal.filter.SetValue("keyboard")
	m.refilterPalette()

	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.overlay != overlayShortcuts {
		t.Fatalf("palette selection opened overlay %d, want keyboard shortcuts", m.overlay)
	}
	if got := ansi.Strip(m.viewShortcuts(100, 30)); !strings.Contains(got, "Ctrl+R") || !strings.Contains(got, "Ctrl+D") {
		t.Fatalf("shortcut reference omits global actions:\n%s", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != overlayNone {
		t.Fatalf("Escape left overlay %d open", m.overlay)
	}
}

func TestKeyboardShortcutsLocalizedAndCompact(t *testing.T) {
	tests := []struct {
		locale string
		title  string
	}{
		{locale: "en", title: "Keyboard shortcuts"},
		{locale: "pt-BR", title: "Atalhos do teclado"},
	}
	for _, tt := range tests {
		t.Run(tt.locale, func(t *testing.T) {
			setTUILanguage(t, tt.locale)
			m := New(agent.Claude(), nil, Options{Theme: defaultThemeID}, nil, nil)
			m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
			m.openPalette()
			query := "keyboard"
			if tt.locale == "pt-BR" {
				query = "atal"
			}
			m.pal.filter.SetValue(query)
			m.refilterPalette()
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})

			view := m.View()
			if !strings.Contains(ansi.Strip(view), tt.title) {
				t.Fatalf("shortcut view missing localized title %q:\n%s", tt.title, ansi.Strip(view))
			}
			assertViewFits(t, m, 40, 12)
		})
	}
}
