package tui

import "github.com/winstonajr/mestrion/internal/i18n"

// tr returns the active English, Portuguese or Spanish interface string.
func tr(en, pt string) string { return i18n.T(en, pt) }

// trf formats the active English, Portuguese or Spanish interface string.
func trf(en, pt string, args ...any) string { return i18n.F(en, pt, args...) }
