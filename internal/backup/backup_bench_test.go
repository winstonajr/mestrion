package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/agent"
)

func BenchmarkCreateLargeHome(b *testing.B) {
	home := b.TempDir()
	content := strings.Repeat("x", 128<<10)
	for i := 0; i < 64; i++ {
		path := filepath.Join(home, ".claude", "projects", "large", fmt.Sprintf("session-%03d.jsonl", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			b.Fatal(err)
		}
	}

	for _, jobs := range []int{1, 4} {
		b.Run(fmt.Sprintf("jobs_%d", jobs), func(b *testing.B) {
			archive := filepath.Join(b.TempDir(), "backup.tar.gz")
			opts := Options{
				Home:   home,
				Agents: []agent.Profile{agent.Claude()},
				Output: archive,
				Force:  true,
				Jobs:   jobs,
			}
			b.ReportAllocs()
			b.SetBytes(64 * int64(len(content)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Create(opts); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVerifyArchive(b *testing.B) {
	home := b.TempDir()
	content := strings.Repeat("x", 128<<10)
	for i := 0; i < 64; i++ {
		path := filepath.Join(home, ".claude", "projects", "large", fmt.Sprintf("session-%03d.jsonl", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	archive := filepath.Join(b.TempDir(), "backup.tar.gz")
	if _, err := Create(Options{
		Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive,
	}); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.SetBytes(64 * int64(len(content)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Verify(archive, nil); err != nil {
			b.Fatal(err)
		}
	}
}
