package doccheck

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

type markdownPage struct {
	anchors map[string]bool
	links   []string
}

func headingSlug(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return '-'
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '-', r == '_':
			return unicode.ToLower(r)
		default:
			return -1
		}
	}, strings.TrimSpace(s))
}

func headingText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := node.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(t.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func readMarkdown(docFS fs.FS, filename string) (markdownPage, error) {
	src, err := fs.ReadFile(docFS, filename)
	if err != nil {
		return markdownPage{}, err
	}
	p := markdownPage{anchors: map[string]bool{}}
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(src))
	err = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Heading:
			base := headingSlug(headingText(v, src))
			id := base
			for i := 1; p.anchors[id]; i++ {
				id = fmt.Sprintf("%s-%d", base, i)
			}
			p.anchors[id] = true
		case *ast.Link:
			p.links = append(p.links, string(v.Destination))
		case *ast.Image:
			p.links = append(p.links, string(v.Destination))
		}
		return ast.WalkContinue, nil
	})
	return p, err
}

func localLinkErrors(docFS fs.FS, sources []string) []string {
	var problems []string
	cache := map[string]markdownPage{}
	page := func(name string) (markdownPage, error) {
		if p, ok := cache[name]; ok {
			return p, nil
		}
		p, err := readMarkdown(docFS, name)
		if err == nil {
			cache[name] = p
		}
		return p, err
	}
	for _, source := range sources {
		p, err := page(source)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", source, err))
			continue
		}
		for _, link := range p.links {
			// Site-root and off-site targets are outside this relative-link check.
			if strings.HasPrefix(link, "/") {
				continue
			}
			u, err := url.Parse(link)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: invalid link %q", source, link))
				continue
			}
			if u.IsAbs() || u.Host != "" {
				continue
			}
			target := source
			if u.Path != "" {
				target = path.Join(path.Dir(source), u.Path)
			}
			if _, err := fs.Stat(docFS, target); err != nil {
				problems = append(problems, fmt.Sprintf("%s: missing target for %q", source, link))
				continue
			}
			if u.Fragment != "" && strings.EqualFold(path.Ext(target), ".md") {
				q, err := page(target)
				if err != nil || !q.anchors[u.Fragment] {
					problems = append(problems, fmt.Sprintf("%s: missing heading for %q", source, link))
				}
			}
		}
	}
	return problems
}

func TestRepositoryDocLinks(t *testing.T) {
	root := os.DirFS("../..")
	sources, err := fs.Glob(root, "README*.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(root, "docs", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && path.Ext(name) == ".md" {
			sources = append(sources, name)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, problem := range localLinkErrors(root, sources) {
		t.Error(problem)
	}
}

func TestLocalLinkErrors(t *testing.T) {
	docFS := fstest.MapFS{
		"README.md":     {Data: []byte("[valid](docs/guide.md#setup-1)\n[remote](https://example.invalid/doc#missing)\n[missing](docs/missing.md)\n[bad heading](docs/guide.md#setup-2)\n")},
		"docs/guide.md": {Data: []byte("# Setup!\n\n## Setup!\n\n[back](../README.md)\n\n```md\n[not a link](nowhere.md)\n```\n")},
	}
	got := localLinkErrors(docFS, []string{"README.md", "docs/guide.md"})
	want := []string{
		`README.md: missing target for "docs/missing.md"`,
		`README.md: missing heading for "docs/guide.md#setup-2"`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %q, want %q", got[i], want[i])
		}
	}
}

func TestHeadingAnchorsIncludeInlineFormatting(t *testing.T) {
	docFS := fstest.MapFS{
		"README.md": {Data: []byte("# Use `mestrion` **now**\n\n## Use `mestrion` now\n\n[first](#use-mestrion-now)\n[duplicate](#use-mestrion-now-1)\n")},
	}
	if got := localLinkErrors(docFS, []string{"README.md"}); len(got) != 0 {
		t.Fatalf("localLinkErrors() = %v, want no errors", got)
	}
}
