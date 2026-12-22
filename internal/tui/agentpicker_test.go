package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/skills"
	"github.com/winstonajr/mestrion/internal/testing/fakeagent"
)

func TestFakeACPAgentProcess(t *testing.T) {
	if os.Getenv("MESTRION_TUI_FAKE_AGENT") != "1" {
		return
	}
	if err := fakeagent.Serve(os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestAgentCommandsExposeAliases(t *testing.T) {
	tests := []struct {
		name       string
		locale     string
		suggestion string
	}{
		{name: "English", locale: "en", suggestion: "agent"},
		{name: "Brazilian Portuguese", locale: "pt-BR", suggestion: "agente"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTUILanguage(t, tt.locale)
			m := &Model{}
			if !m.isLocal("agent") || !m.isLocal("agente") {
				t.Fatal("agent slash command aliases are missing")
			}
			found := map[string]bool{}
			for _, command := range m.localCommands() {
				found[command.Name] = true
			}
			if !found[tt.suggestion] {
				t.Fatalf("localized slash commands = %v; missing %q", found, tt.suggestion)
			}
			alternate := "agente"
			if tt.locale == "pt-BR" {
				alternate = "agent"
			}
			if found[alternate] {
				t.Fatalf("localized slash commands unexpectedly include %q", alternate)
			}
		})
	}
}

func TestCtrlGOpensAgentPicker(t *testing.T) {
	m := New(agent.Claude(), nil, Options{}, nil, nil)
	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlG})
	if m.overlay != overlayAgents {
		t.Fatalf("overlay = %v, want agent picker", m.overlay)
	}
}

func TestAgentSlashAcceptsShortCode(t *testing.T) {
	makeAgentAvailable(t, agent.Codex())
	m := New(agent.Claude(), nil, Options{}, nil, nil)
	if _, ok := m.runLocalCommand("/agent cx"); !ok {
		t.Fatal("/agent cx was not handled locally")
	}
	if m.overlay != overlayAgentConfirm || m.agents.selected.ID != "codex" {
		t.Fatalf("selected agent = %q, overlay = %v", m.agents.selected.ID, m.overlay)
	}
}

func TestAgentSlashAcceptsCustomProfile(t *testing.T) {
	custom := agent.Profile{ID: "local-agent", Name: "Local Agent", Bin: os.Args[0], Custom: true}
	m := New(agent.Claude(), nil, Options{CustomProfiles: []agent.Profile{custom}}, nil, nil)
	if _, ok := m.runLocalCommand("/agent local-agent"); !ok {
		t.Fatal("custom /agent command was not handled locally")
	}
	if m.overlay != overlayAgentConfirm || m.agents.selected.ID != custom.ID {
		t.Fatalf("selected agent = %q, overlay = %v", m.agents.selected.ID, m.overlay)
	}
}

func TestAgentPickerIncludesCustomProfiles(t *testing.T) {
	custom := agent.Profile{ID: "local-agent", Name: "Local Agent", Bin: "local-agent-acp", Custom: true}
	m := New(agent.Claude(), nil, Options{CustomProfiles: []agent.Profile{custom}}, nil, nil)
	m.openAgentPicker(false)
	if got := m.agents.profiles[len(m.agents.profiles)-1].ID; got != custom.ID {
		t.Fatalf("last picker profile = %q, want %q", got, custom.ID)
	}
}

func TestUnavailableAgentShowsSetupGuidanceWithoutClosingPicker(t *testing.T) {
	setTUILanguage(t, "en")
	profile := agent.Codex()
	t.Setenv("PATH", t.TempDir())
	m := New(agent.Claude(), nil, Options{}, nil, nil)
	m.sessionID = "current-session"
	m.openAgentPicker(false)
	m.agents.filter.SetValue(profile.ID)
	m.refilterAgents()

	m.updateAgentPicker(tea.KeyMsg{Type: tea.KeyEnter})

	if m.overlay != overlayAgents || m.agents.setupProfile == nil {
		t.Fatalf("unavailable selection closed picker or omitted setup guidance: overlay=%d setup=%+v", m.overlay, m.agents.setupProfile)
	}
	if m.sessionID != "current-session" || m.profile.ID != "claude" {
		t.Fatalf("setup guidance changed current session or agent: session=%q profile=%q", m.sessionID, m.profile.ID)
	}
	view := m.viewAgentPicker(100, 20)
	for _, want := range []string{profile.InstallCommand, profile.DocsURL, profile.LoginHint, "not run by Mestrion"} {
		if !strings.Contains(view, want) {
			t.Errorf("setup view missing %q:\n%s", want, view)
		}
	}

	m.updateAgentPicker(tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != overlayAgents || m.agents.setupProfile != nil {
		t.Fatalf("Escape did not return to the agent list: overlay=%d setup=%+v", m.overlay, m.agents.setupProfile)
	}
}

func TestUnavailableAgentSetupFallbackAndPortugueseStrings(t *testing.T) {
	setTUILanguage(t, "pt-BR")
	profile := agent.Profile{ID: "custom", Name: "Custom agent", Bin: "missing-agent"}
	t.Setenv("PATH", t.TempDir())
	m := New(agent.Claude(), nil, Options{CustomProfiles: []agent.Profile{profile}}, nil, nil)
	m.openAgentPicker(false)
	m.agents.filter.SetValue(profile.ID)
	m.refilterAgents()
	m.updateAgentPicker(tea.KeyMsg{Type: tea.KeyEnter})

	view := ansi.Strip(m.viewAgentPicker(50, 20))
	for _, want := range []string{"Configurar Custom agent", "Consulte a documentação", "voltar à lista"} {
		if !strings.Contains(view, want) {
			t.Errorf("Portuguese fallback missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Documentation:") || strings.Contains(view, "Login:") {
		t.Errorf("fallback showed empty setup labels:\n%s", view)
	}
}

func TestMakeContextSummaryIncludesRecentTaskAndFiles(t *testing.T) {
	got := makeContextSummary([]*entry{
		{kind: kindUser, text: "Please update `internal/app/app.go`"},
		{kind: kindAgent, text: "I will inspect it"},
	})
	for _, want := range []string{"Please update", "internal/app/app.go", "I will inspect it"} {
		if !strings.Contains(got, want) {
			t.Errorf("context summary missing %q: %s", want, got)
		}
	}
}

func TestAgentSwitchStartsNewSessionAndPersistsSelection(t *testing.T) {
	old := startTUIFakeClient(t)
	makeAgentAvailable(t, agent.Codex())
	saved := ""
	m := New(agent.Claude(), old, Options{Cwd: t.TempDir()}, nil, nil)
	m.sessionID = "fake-1"
	m.opts.StartAgent = startTUIFake
	m.opts.SaveAgent = func(id string) error { saved = id; return nil }
	m.opts.DiscoverSkills = func(agent.Profile) []skills.Skill { return nil }

	m.openAgentPicker(false)
	m.agents.filter.SetValue("cx")
	m.refilterAgents()
	if got := m.agents.profiles[m.agents.cursor].ID; got != "codex" {
		t.Fatalf("fuzzy match selected %q, want codex", got)
	}
	m.updateAgentPicker(tea.KeyMsg{Type: tea.KeyEnter})
	if m.overlay != overlayAgentConfirm {
		t.Fatalf("overlay = %v, want confirmation", m.overlay)
	}
	cmd := m.updateAgentConfirm(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected agent startup command")
	}
	result := cmd()
	started, ok := result.(agentStartedMsg)
	if !ok {
		t.Fatalf("startup command returned %T", result)
	}
	m.finishAgentSwitch(started)
	if m.profile.ID != "codex" || m.sessionID == "" || m.client == old {
		t.Fatalf("agent switch did not install a fresh session: profile=%s session=%q", m.profile.ID, m.sessionID)
	}
	if saved != "codex" {
		t.Fatalf("saved agent = %q, want codex", saved)
	}
}

func TestAgentSwitchFailureKeepsPreviousClient(t *testing.T) {
	old := startTUIFakeClient(t)
	m := New(agent.Claude(), old, Options{Cwd: t.TempDir()}, nil, nil)
	m.sessionID = "fake-1"
	m.opts.StartAgent = func(context.Context, agent.Profile) (*acp.Client, error) {
		return nil, errors.New("fake startup failure")
	}

	cmd := m.startAgent(agent.Codex())
	msg := cmd().(agentStartedMsg)
	m.finishAgentSwitch(msg)
	if m.client != old || m.profile.ID != "claude" {
		t.Fatal("failed startup replaced the active agent")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := old.ListSessions(ctx); err != nil {
		t.Fatalf("previous agent is no longer usable after rollback: %v", err)
	}
}

func TestAgentSwitchWaitsForActiveTurnCancellation(t *testing.T) {
	old := startTUIFakeClient(t)
	makeAgentAvailable(t, agent.Codex())
	m := New(agent.Claude(), old, Options{Cwd: t.TempDir()}, nil, nil)
	m.sessionID = "fake-1"
	m.opts.StartAgent = startTUIFake
	m.busy = true
	m.chooseAgent(agent.Codex())

	if cmd := m.updateAgentConfirm(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("switch should wait for the active turn")
	}
	if m.switchAfterPrompt == nil || m.client != old {
		t.Fatal("agent switch was not deferred until cancellation completes")
	}
	_, cmd := m.Update(promptDoneMsg{})
	if cmd == nil {
		t.Fatal("turn completion did not start the deferred switch")
	}
	result := cmd()
	started, ok := result.(agentStartedMsg)
	if !ok {
		t.Fatalf("deferred command returned %T", result)
	}
	m.finishAgentSwitch(started)
	if m.profile.ID != "codex" {
		t.Fatalf("profile = %q, want codex", m.profile.ID)
	}
}

func startTUIFake(ctx context.Context, _ agent.Profile) (*acp.Client, error) {
	return acp.Start(context.Background(), os.Args[0], []string{"-test.run=^TestFakeACPAgentProcess$"}, nil)
}

func startTUIFakeClient(t *testing.T) *acp.Client {
	t.Helper()
	t.Setenv("MESTRION_TUI_FAKE_AGENT", "1")
	client, err := startTUIFake(context.Background(), agent.Claude())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.NewSession(context.Background(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close fake agent: %v", err)
		}
	})
	return client
}

func makeAgentAvailable(t *testing.T, profile agent.Profile) {
	t.Helper()
	path := t.TempDir()
	name := profile.Bin
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(path, name), []byte(""), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", path)
}
