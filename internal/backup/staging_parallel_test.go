package backup

import (
	"archive/tar"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/winstonajr/mestrion/internal/agent"
)

// #67: concurrent staging must produce the same ordered hashes, staged
// contents, manifest totals, and archive payload as the single-worker default.
func TestStagePlanWorkersPreserveOrderAndResults(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/projects/a.jsonl"), "first")
	writeFile(t, filepath.Join(home, ".claude/projects/b.jsonl"), "second")
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"sonnet"}`)

	serialItems := planFrom(t, home)
	serial, err := stagePlan(serialItems, t.TempDir(), 1)
	if err != nil {
		t.Fatalf("stagePlan jobs=1: %v", err)
	}
	if len(serial) == 0 {
		t.Fatal("stagePlan returned no hashes")
	}
	for _, tc := range []int{0, 2, 8} {
		items := planFrom(t, home)
		parallel, err := stagePlan(items, t.TempDir(), tc)
		if err != nil {
			t.Fatalf("stagePlan jobs=%d: %v", tc, err)
		}
		if !reflect.DeepEqual(serial, parallel) {
			t.Fatalf("jobs=%d hashes differ or changed order: serial=%+v parallel=%+v", tc, serial, parallel)
		}
		for i := range items {
			if items[i].typ != tar.TypeReg {
				continue
			}
			got, err := os.ReadFile(items[i].src)
			if err != nil {
				t.Fatalf("jobs=%d read staged %s: %v", tc, items[i].rel, err)
			}
			want, err := os.ReadFile(serialItems[i].src)
			if err != nil {
				t.Fatalf("read serial staged %s: %v", serialItems[i].rel, err)
			}
			if string(got) != string(want) {
				t.Errorf("jobs=%d staged %s = %q, want %q", tc, items[i].rel, got, want)
			}
		}
	}
}

// #67: the default and explicit --jobs values produce equivalent archives.
func TestCreateJobsPreserveArchiveContents(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/projects/a.jsonl"), "first")
	writeFile(t, filepath.Join(home, ".claude/projects/b.jsonl"), "second")
	writeFile(t, filepath.Join(home, ".claude/settings.json"), `{"model":"sonnet"}`)

	var baseline Manifest
	var baselineFiles map[string]string
	for _, jobs := range []int{0, 1, 4} {
		archive := filepath.Join(t.TempDir(), "backup.tar.gz")
		created, err := Create(Options{
			Home: home, Agents: []agent.Profile{agent.Claude()}, Output: archive, Jobs: jobs,
		})
		if err != nil {
			t.Fatalf("Create jobs=%d: %v", jobs, err)
		}
		if _, err := Verify(archive, nil); err != nil {
			t.Fatalf("Verify jobs=%d: %v", jobs, err)
		}
		manifest, files := readTar(t, archive)
		if jobs == 0 {
			baseline, baselineFiles = manifest, files
			continue
		}
		if !reflect.DeepEqual(manifest.Hashes, baseline.Hashes) {
			t.Errorf("jobs=%d manifest hashes differ from default", jobs)
		}
		if manifest.Files != baseline.Files || manifest.Bytes != baseline.Bytes {
			t.Errorf("jobs=%d totals = %d/%d, want %d/%d", jobs, manifest.Files, manifest.Bytes, baseline.Files, baseline.Bytes)
		}
		if !reflect.DeepEqual(files, baselineFiles) {
			t.Errorf("jobs=%d archive files differ from default", jobs)
		}
		if created.Manifest.Bytes != baseline.Bytes {
			t.Errorf("jobs=%d created manifest bytes = %d, want %d", jobs, created.Manifest.Bytes, baseline.Bytes)
		}
	}
}

func TestCreateRejectsNegativeJobs(t *testing.T) {
	_, err := Create(Options{
		Home: t.TempDir(), Agents: []agent.Profile{agent.Claude()},
		Output: filepath.Join(t.TempDir(), "backup.tar.gz"), Jobs: -1,
	})
	if err == nil {
		t.Fatal("Create with negative jobs should fail")
	}
}

func planFrom(t *testing.T, home string) []planItem {
	t.Helper()
	_, items, _, err := buildPlan(home, Options{Agents: []agent.Profile{agent.Claude()}}, t.TempDir())
	if err != nil {
		t.Fatalf("buildPlan: %v", err)
	}
	return items
}
