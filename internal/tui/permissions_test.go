package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/winstonajr/mestrion/internal/acp"
)

func TestPermissionChoice(t *testing.T) {
	options := []acp.PermissionOption{
		{Name: "Allow once", Kind: "allow_once", OptionID: "once"},
		{Name: "Allow for this session", Kind: "allow_always", OptionID: "session"},
		{Name: "Reject", Kind: "reject_once", OptionID: "reject"},
	}
	tests := []struct {
		name        string
		selected    int
		key         string
		empty       bool
		wantOption  string
		wantHandled bool
	}{
		{name: "enter selects highlighted option", selected: 1, key: "enter", wantOption: "session", wantHandled: true},
		{name: "number selects matching option", key: "2", wantOption: "session", wantHandled: true},
		{name: "y keeps allow once shortcut", selected: 1, key: "y", wantOption: "once", wantHandled: true},
		{name: "n keeps reject shortcut", selected: 0, key: "n", wantOption: "reject", wantHandled: true},
		{name: "invalid number is ignored", key: "4"},
		{name: "enter without options is ignored", key: "enter", empty: true},
		{name: "enter with invalid selection is ignored", selected: 3, key: "enter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := options
			if tt.empty {
				opts = nil
			}
			got, handled := permissionChoice(opts, tt.selected, tt.key)
			if got != tt.wantOption || handled != tt.wantHandled {
				t.Fatalf("permissionChoice() = (%q, %t), want (%q, %t)", got, handled, tt.wantOption, tt.wantHandled)
			}
		})
	}
}

func TestPermissionNavigation(t *testing.T) {
	m := &Model{
		perms: []acp.PermissionEvent{{Params: acp.PermissionRequest{
			Options: []acp.PermissionOption{{OptionID: "once"}, {OptionID: "session"}, {OptionID: "reject"}},
		}}},
	}
	m.updatePermission(tea.KeyMsg{Type: tea.KeyDown})
	if m.permissionIndex != 1 {
		t.Fatalf("index after down = %d, want 1", m.permissionIndex)
	}
	m.updatePermission(tea.KeyMsg{Type: tea.KeyDown})
	m.updatePermission(tea.KeyMsg{Type: tea.KeyDown})
	if m.permissionIndex != 2 {
		t.Fatalf("index after down at end = %d, want 2", m.permissionIndex)
	}
	m.updatePermission(tea.KeyMsg{Type: tea.KeyUp})
	if m.permissionIndex != 1 {
		t.Fatalf("index after up = %d, want 1", m.permissionIndex)
	}
	m.updatePermission(tea.KeyMsg{Type: tea.KeyUp})
	m.updatePermission(tea.KeyMsg{Type: tea.KeyUp})
	if m.permissionIndex != 0 {
		t.Fatalf("index after up at start = %d, want 0", m.permissionIndex)
	}
}

func TestDefaultPermissionIndexPrefersAllowOnce(t *testing.T) {
	options := []acp.PermissionOption{
		{Name: "Allow for this session", Kind: "allow_always"},
		{Name: "Reject", Kind: "reject_once"},
		{Name: "Allow once", Kind: "allow_once"},
	}
	if got := defaultPermissionIndex(options); got != 2 {
		t.Fatalf("default permission index = %d, want 2", got)
	}
}

func TestPermissionViewKeepsSelectedOptionVisible(t *testing.T) {
	options := make([]acp.PermissionOption, 8)
	for i := range options {
		options[i] = acp.PermissionOption{
			Name:     "Option " + strconv.Itoa(i+1),
			Kind:     "allow_once",
			OptionID: "option",
		}
	}
	request := acp.PermissionRequest{Options: options}
	request.ToolCall.Title = "Run a command"
	m := &Model{
		perms:           []acp.PermissionEvent{{Params: request}},
		permissionIndex: 6,
	}

	view := m.viewPermission(80, 9)
	if !strings.Contains(view, "❯") || !strings.Contains(view, "Option 7") {
		t.Fatalf("view does not show the selected option: %s", view)
	}
	if strings.Contains(view, "Option 1") {
		t.Fatalf("view unexpectedly shows an option outside the visible range: %s", view)
	}
}
