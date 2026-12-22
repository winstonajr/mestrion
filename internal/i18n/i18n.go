// Package i18n selects the interface language from the environment.
//
// English is the default. Portuguese (pt-BR) and Spanish (es) are enabled
// when MESTRION_LANG, --lang, or the POSIX locale variables (LC_ALL,
// LC_MESSAGES, LANG) select them. MESTRION_LANG takes precedence, so the
// language can be changed for a single command, for example:
// MESTRION_LANG=pt_BR mestrion backup or MESTRION_LANG=es mestrion backup.
package i18n

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// Lang is a supported interface language.
type Lang string

const (
	// EN is the default interface language.
	EN Lang = "en"
	// PTBR is Brazilian Portuguese.
	PTBR Lang = "pt-BR"
	// ES is Spanish.
	ES Lang = "es"
)

var (
	overrideMu sync.RWMutex
	override   Lang
)

// SetOverride sets a per-process language selection. An empty value restores
// environment-based detection.
func SetOverride(value string) error {
	value = normalize(value)
	var lang Lang
	switch value {
	case "":
	case "en":
		lang = EN
	case "pt", "pt-br":
		lang = PTBR
	case "es", "es-es":
		lang = ES
	default:
		return fmt.Errorf("unsupported language %q (available: en, pt-BR, es)", value)
	}
	overrideMu.Lock()
	override = lang
	overrideMu.Unlock()
	return nil
}

// Current returns the interface language selected by --lang or the environment.
func Current() Lang {
	overrideMu.RLock()
	selected := override
	overrideMu.RUnlock()
	if selected != "" {
		return selected
	}
	for _, key := range []string{"MESTRION_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		v := normalize(os.Getenv(key))
		if v == "" {
			continue
		}
		switch {
		case v == "pt" || strings.HasPrefix(v, "pt-"):
			return PTBR
		case v == "es" || strings.HasPrefix(v, "es-"):
			return ES
		case v == "c" || v == "posix" || strings.HasPrefix(v, "c.") || strings.HasPrefix(v, "posix."):
			return EN
		case strings.HasPrefix(v, "en"):
			return EN
		}
	}
	return EN
}

func normalize(value string) string {
	value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "_", "-"))
	if i := strings.IndexAny(value, ".@"); i >= 0 {
		value = value[:i]
	}
	return value
}

// IsPT reports whether Brazilian Portuguese is active.
func IsPT() bool { return Current() == PTBR }

// IsES reports whether Spanish is active.
func IsES() bool { return Current() == ES }

// T returns the active translation for a pair of English and Portuguese
// strings. Spanish translations are looked up in the es catalog by the
// English string, falling back to English when a key is missing.
func T(en, pt string) string {
	switch Current() {
	case PTBR:
		return pt
	case ES:
		if translated := es[en]; translated != "" {
			return translated
		}
		return en
	}
	return en
}

// F formats the active translation for a pair of English and Portuguese
// format strings.
func F(en, pt string, args ...any) string {
	switch Current() {
	case PTBR:
		return fmt.Sprintf(pt, args...)
	case ES:
		template := en
		if translated := es[en]; translated != "" {
			template = translated
		}
		return fmt.Sprintf(template, args...)
	}
	return fmt.Sprintf(en, args...)
}

// N picks singular/plural English and Portuguese forms for count n. The
// templates are formatted with n followed by the remaining arguments. In
// Spanish, both English forms are looked up individually in the es catalog,
// with each entry falling back to its English form when missing.
func N(n int, enOne, enMany, ptOne, ptMany string, args ...any) string {
	all := append([]any{n}, args...)
	switch Current() {
	case PTBR:
		if n == 1 {
			return fmt.Sprintf(ptOne, all...)
		}
		return fmt.Sprintf(ptMany, all...)
	case ES:
		one, many := enOne, enMany
		if translated := es[enOne]; translated != "" {
			one = translated
		}
		if translated := es[enMany]; translated != "" {
			many = translated
		}
		if n == 1 {
			return fmt.Sprintf(one, all...)
		}
		return fmt.Sprintf(many, all...)
	}
	if n == 1 {
		return fmt.Sprintf(enOne, all...)
	}
	return fmt.Sprintf(enMany, all...)
}
