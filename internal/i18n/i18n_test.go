package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestCurrentLanguageDetection(t *testing.T) {
	if err := SetOverride(""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := SetOverride(""); err != nil {
			t.Fatal(err)
		}
	})
	cases := []struct {
		name string
		env  map[string]string
		want Lang
	}{
		{"default", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": ""}, EN},
		{"explicit pt", map[string]string{"MESTRION_LANG": "pt-BR", "LANG": "en_US.UTF-8"}, PTBR},
		{"locale pt_BR", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "pt_BR.UTF-8"}, PTBR},
		{"LC_ALL overrides LANG", map[string]string{"MESTRION_LANG": "", "LC_ALL": "pt_BR.UTF-8", "LC_MESSAGES": "", "LANG": "en_US.UTF-8"}, PTBR},
		{"C locale is English", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "C.UTF-8"}, EN},
		{"explicit en overrides pt locale", map[string]string{"MESTRION_LANG": "en", "LANG": "pt_BR.UTF-8"}, EN},
		{"unsupported locale falls back to English", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "fr_FR.UTF-8"}, EN},
		{"explicit es", map[string]string{"MESTRION_LANG": "es", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "en_US.UTF-8"}, ES},
		{"explicit es_ES", map[string]string{"MESTRION_LANG": "es_ES", "LC_ALL": "", "LC_MESSAGES": "", "LANG": ""}, ES},
		{"locale es_ES.UTF-8", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "es_ES.UTF-8"}, ES},
		{"LC_MESSAGES es overrides LANG", map[string]string{"MESTRION_LANG": "", "LC_ALL": "", "LC_MESSAGES": "es_MX.UTF-8", "LANG": "en_US.UTF-8"}, ES},
		{"explicit en overrides es locale", map[string]string{"MESTRION_LANG": "en", "LANG": "es_ES.UTF-8"}, EN},
		{"explicit pt overrides es locale", map[string]string{"MESTRION_LANG": "pt-BR", "LANG": "es_ES.UTF-8"}, PTBR},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := Current(); got != tc.want {
				t.Fatalf("Current() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLanguageOverride(t *testing.T) {
	t.Setenv("MESTRION_LANG", "pt-BR")
	if err := SetOverride("en"); err != nil {
		t.Fatal(err)
	}
	if got := Current(); got != EN {
		t.Fatalf("Current() = %q, want %q", got, EN)
	}
	if err := SetOverride("pt_BR"); err != nil {
		t.Fatal(err)
	}
	if got := Current(); got != PTBR {
		t.Fatalf("Current() = %q, want %q", got, PTBR)
	}
	if err := SetOverride("es"); err != nil {
		t.Fatal(err)
	}
	if got := Current(); got != ES {
		t.Fatalf("Current() = %q, want %q", got, ES)
	}
	if err := SetOverride("es_ES.UTF-8"); err != nil {
		t.Fatal(err)
	}
	if got := Current(); got != ES {
		t.Fatalf("Current() = %q, want %q", got, ES)
	}
	if err := SetOverride("fr"); err == nil {
		t.Fatal("SetOverride(fr) should fail")
	} else if !strings.Contains(err.Error(), "en, pt-BR, es") {
		t.Fatalf("SetOverride(fr) error = %q, want supported languages list", err)
	}
	if got := Current(); got != ES {
		t.Fatalf("failed override changed current language to %q", got)
	}
	if err := SetOverride(""); err != nil {
		t.Fatal(err)
	}
}

func TestEnglishAndPortugueseCatalogKeysMatch(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate i18n test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "../.."))
	enCatalog := make(map[string]string)
	ptCatalog := make(map[string]string)

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "bin", "vendor", ".worktrees":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// These wrappers forward their string parameters; their callers are
		// scanned and provide the concrete locale pairs.
		if filepath.ToSlash(relative) == "internal/tui/i18n.go" {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, direct := translationCallName(call.Fun)
			switch name {
			case "T", "F", "tr", "trf":
				if direct && name != "T" && name != "F" {
					return true
				}
				if len(call.Args) < 2 {
					t.Errorf("%s:%d: translation call has fewer than two locale strings", relative, fset.Position(call.Pos()).Line)
					return true
				}
				en, enOK := stringArgument(call.Args[0])
				pt, ptOK := stringArgument(call.Args[1])
				if !enOK || !ptOK {
					t.Errorf("%s:%d: locale strings must be literals", relative, fset.Position(call.Pos()).Line)
					return true
				}
				addCatalogPair(t, enCatalog, ptCatalog,
					fmt.Sprintf("%s:%d:%s", filepath.ToSlash(relative), fset.Position(call.Pos()).Line, name), en, pt)
			case "N":
				if !direct {
					return true
				}
				if len(call.Args) < 5 {
					t.Errorf("%s:%d: plural translation requires four locale forms", relative, fset.Position(call.Pos()).Line)
					return true
				}
				enOne, enOneOK := stringArgument(call.Args[1])
				enMany, enManyOK := stringArgument(call.Args[2])
				ptOne, ptOneOK := stringArgument(call.Args[3])
				ptMany, ptManyOK := stringArgument(call.Args[4])
				if !enOneOK || !enManyOK || !ptOneOK || !ptManyOK {
					t.Errorf("%s:%d: plural locale forms must be literals", relative, fset.Position(call.Pos()).Line)
					return true
				}
				position := fset.Position(call.Pos()).Line
				prefix := fmt.Sprintf("%s:%d:N", filepath.ToSlash(relative), position)
				addCatalogPair(t, enCatalog, ptCatalog, prefix+":one", enOne, ptOne)
				addCatalogPair(t, enCatalog, ptCatalog, prefix+":many", enMany, ptMany)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("scan locale message pairs: %v", err)
	}
	if len(enCatalog) == 0 {
		t.Fatal("no locale message pairs were found")
	}
	if !reflect.DeepEqual(catalogKeySet(enCatalog), catalogKeySet(ptCatalog)) {
		t.Fatalf("English and pt-BR catalog keys differ: en=%d pt-BR=%d", len(enCatalog), len(ptCatalog))
	}
}

func translationCallName(function ast.Expr) (string, bool) {
	switch fn := function.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if ok && pkg.Name == "i18n" {
			return fn.Sel.Name, true
		}
	case *ast.Ident:
		return fn.Name, false
	}
	return "", false
}

func stringArgument(expression ast.Expr) (string, bool) {
	literal, ok := expression.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	return value, err == nil
}

func addCatalogPair(t *testing.T, enCatalog, ptCatalog map[string]string, key, en, pt string) {
	t.Helper()
	if en == "" || pt == "" {
		t.Errorf("translation key %q has an empty locale value", key)
		return
	}
	enCatalog[key] = en
	ptCatalog[key] = pt
}

func catalogKeySet(catalog map[string]string) map[string]struct{} {
	keys := make(map[string]struct{}, len(catalog))
	for key := range catalog {
		keys[key] = struct{}{}
	}
	return keys
}

func TestTranslations(t *testing.T) {
	t.Setenv("MESTRION_LANG", "en")
	if got := T("Hello", "Olá"); got != "Hello" {
		t.Fatalf("T(en) = %q", got)
	}
	if got := F("%d files", "%d arquivos", 3); got != "3 files" {
		t.Fatalf("F(en) = %q", got)
	}
	if got := N(1, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "1 file" {
		t.Fatalf("N(en,1) = %q", got)
	}
	if got := N(2, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "2 files" {
		t.Fatalf("N(en,2) = %q", got)
	}

	t.Setenv("MESTRION_LANG", "pt-BR")
	if got := T("Hello", "Olá"); got != "Olá" {
		t.Fatalf("T(pt) = %q", got)
	}
	if got := F("%d files", "%d arquivos", 3); got != "3 arquivos" {
		t.Fatalf("F(pt) = %q", got)
	}
	if got := N(1, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "1 arquivo" {
		t.Fatalf("N(pt,1) = %q", got)
	}
	if got := N(2, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "2 arquivos" {
		t.Fatalf("N(pt,2) = %q", got)
	}
}

func TestSpanishTranslationsAndFallback(t *testing.T) {
	t.Setenv("MESTRION_LANG", "es")
	if err := SetOverride(""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := SetOverride(""); err != nil {
			t.Fatal(err)
		}
	})
	if got := T("New session", "Nova sessão"); got != "Nueva sesión" {
		t.Fatalf("T(es) = %q, want %q", got, "Nueva sesión")
	}
	if got := F("Archive: %s", "Arquivo: %s", "demo"); got != "Archivo: demo" {
		t.Fatalf("F(es) = %q, want %q", got, "Archivo: demo")
	}
	if got := N(1, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "1 archivo" {
		t.Fatalf("N(es,1) = %q, want %q", got, "1 archivo")
	}
	if got := N(2, "%d file", "%d files", "%d arquivo", "%d arquivos"); got != "2 archivos" {
		t.Fatalf("N(es,2) = %q, want %q", got, "2 archivos")
	}
	// Missing catalog entries fall back to English individually.
	if got := T("Untranslated probe string", "Sonda"); got != "Untranslated probe string" {
		t.Fatalf("T(es missing) = %q, want English fallback", got)
	}
	if got := F("Untranslated probe %s", "Sonda %s", "x"); got != "Untranslated probe x" {
		t.Fatalf("F(es missing) = %q, want English fallback", got)
	}
	if got := N(1, "%d file", "%d untranslated probe files", "%d arquivo", "%d arquivos"); got != "1 archivo" {
		t.Fatalf("N(es partial,1) = %q, want %q", got, "1 archivo")
	}
	if got := N(5, "%d file", "%d untranslated probe files", "%d arquivo", "%d arquivos"); got != "5 untranslated probe files" {
		t.Fatalf("N(es partial,5) = %q, want English fallback for plural", got)
	}
}

func TestSpanishCatalogParity(t *testing.T) {
	required := collectEnglishCatalogKeys(t)
	if len(required) == 0 {
		t.Fatal("no translation keys were found")
	}
	var missing, stale []string
	for key := range required {
		if strings.TrimSpace(es[key]) == "" {
			missing = append(missing, key)
		}
	}
	for key := range es {
		if _, ok := required[key]; !ok {
			stale = append(stale, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("es catalog is missing %d translation(s) used by call sites:\n%s", len(missing), strings.Join(missing, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("es catalog has %d stale key(s) not used by any call site:\n%s", len(stale), strings.Join(stale, "\n"))
	}
}

func TestSpanishFormatVerbParity(t *testing.T) {
	keys := make([]string, 0, len(es))
	for key := range es {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, en := range keys {
		translated := es[en]
		if strings.TrimSpace(translated) == "" {
			t.Errorf("es catalog key %q has an empty translation", en)
			continue
		}
		want := formatVerbs(en)
		got := formatVerbs(translated)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("format verbs differ for %q:\nenglish: %v\nspanish: %v", en, want, got)
		}
	}
}

var formatVerbPattern = regexp.MustCompile(`%[-+# 0-9.*\[\]]*[a-zA-Z%]`)

// formatVerbs returns the sequence of format verbs in s, ignoring "%%".
// Each result includes any flags, width, precision, explicit argument index,
// and the final verb letter so callers can compare order and indexes.
func formatVerbs(s string) []string {
	var verbs []string
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		loc := formatVerbPattern.FindStringIndex(s[i:])
		if loc == nil || loc[0] != 0 {
			verbs = append(verbs, "%!")
			continue
		}
		token := s[i : i+loc[1]]
		i += loc[1] - 1
		if token == "%%" {
			continue
		}
		verbs = append(verbs, token)
	}
	return verbs
}

func collectEnglishCatalogKeys(t *testing.T) map[string]struct{} {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate i18n test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "../.."))
	keys := make(map[string]struct{})
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "bin", "vendor", ".worktrees":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if filepath.ToSlash(relative) == "internal/tui/i18n.go" {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, direct := translationCallName(call.Fun)
			switch name {
			case "T", "F", "tr", "trf":
				if direct && name != "T" && name != "F" {
					return true
				}
				if len(call.Args) < 2 {
					t.Errorf("%s:%d: translation call has fewer than two locale strings", relative, fset.Position(call.Pos()).Line)
					return true
				}
				en, enOK := stringArgument(call.Args[0])
				if !enOK {
					t.Errorf("%s:%d: English locale string must be a literal", relative, fset.Position(call.Pos()).Line)
					return true
				}
				keys[en] = struct{}{}
			case "N":
				if !direct {
					return true
				}
				if len(call.Args) < 5 {
					t.Errorf("%s:%d: plural translation requires four locale forms", relative, fset.Position(call.Pos()).Line)
					return true
				}
				enOne, enOneOK := stringArgument(call.Args[1])
				enMany, enManyOK := stringArgument(call.Args[2])
				if !enOneOK || !enManyOK {
					t.Errorf("%s:%d: plural English locale forms must be literals", relative, fset.Position(call.Pos()).Line)
					return true
				}
				keys[enOne] = struct{}{}
				keys[enMany] = struct{}{}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("scan translation call sites: %v", err)
	}
	return keys
}
