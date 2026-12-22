package tui

import (
	"testing"

	"github.com/winstonajr/mestrion/internal/i18n"
)

func TestTrSpanish(t *testing.T) {
	t.Setenv("MESTRION_LANG", "es")
	if err := i18n.SetOverride(""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.SetOverride(""); err != nil {
			t.Fatal(err)
		}
	})
	if got := tr("New session", "Nova sessão"); got != "Nueva sesión" {
		t.Fatalf("tr(es) = %q, want %q", got, "Nueva sesión")
	}
	if got := trf("Archive: %s", "Arquivo: %s", "demo"); got != "Archivo: demo" {
		t.Fatalf("trf(es) = %q, want %q", got, "Archivo: demo")
	}
	if got := tr("Untranslated probe string", "Sonda"); got != "Untranslated probe string" {
		t.Fatalf("tr(es missing) = %q, want English fallback", got)
	}
}

func TestTrLanguageOverrideSpanish(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	if err := i18n.SetOverride("es"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.SetOverride(""); err != nil {
			t.Fatal(err)
		}
	})
	if got := tr("Quit", "Sair"); got != "Salir" {
		t.Fatalf("tr(--lang es) = %q, want %q", got, "Salir")
	}
}
