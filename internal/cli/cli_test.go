package cli

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestLanguageArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
		lang string
	}{
		{"before subcommand", []string{"--lang", "pt-BR", "backup", "--dry-run"}, []string{"backup", "--dry-run"}, "pt-BR"},
		{"equals form", []string{"restore", "--lang=en", "file.tar.gz"}, []string{"restore", "file.tar.gz"}, "en"},
		{"without language", []string{"--version"}, []string{"--version"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, lang, err := languageArgs(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) || lang != tt.lang {
				t.Fatalf("languageArgs() = (%v, %q), want (%v, %q)", got, lang, tt.want, tt.lang)
			}
		})
	}
}

func TestLanguageArgsRequiresValue(t *testing.T) {
	if _, _, err := languageArgs([]string{"backup", "--lang"}); err == nil {
		t.Fatal("languageArgs() accepted --lang without a value")
	}
}

func TestNormalizeCommandArgs(t *testing.T) {
	tests := []struct {
		args []string
		want []string
	}{
		{[]string{"cx", "-c"}, []string{"--agent", "codex", "-c"}},
		{[]string{"gm", "--model", "gemini"}, []string{"--agent", "gemini", "--model", "gemini"}},
		{[]string{"bk", "--force"}, []string{"backup", "--force"}},
		{[]string{"rs", "backup.tar.gz"}, []string{"restore", "backup.tar.gz"}},
		{[]string{"backup", "-h"}, []string{"backup", "-h"}},
	}
	for _, tt := range tests {
		if got := normalizeCommandArgs(append([]string(nil), tt.args...)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("normalizeCommandArgs(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestShortFlagsAndAgentShortcutParse(t *testing.T) {
	var out bytes.Buffer
	if err := Run(context.Background(), []string{"cx", "-a", "codex", "-m", "sample", "-p", "backend", "--version"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(out.String())) < 2 {
		t.Fatalf("version output = %q", out.String())
	}
}

func TestCommandNameUsesInvokedBinary(t *testing.T) {
	original := os.Args
	os.Args = []string{"/usr/local/bin/msn"}
	defer func() { os.Args = original }()
	if got := commandName(); got != "msn" {
		t.Fatalf("commandName() = %q, want msn", got)
	}
}
