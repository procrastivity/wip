package testenv_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/procrastivity/wip/internal/testenv"
)

// TestFileTemplateBuildsOnceAndCopiesToEachPath starts many first calls at
// once. They must share one build, and every copy must hold the same bytes.
func TestFileTemplateBuildsOnceAndCopiesToEachPath(t *testing.T) {
	t.Parallel()

	var builds atomic.Int32
	content := []byte("template content")
	tpl := testenv.NewFileTemplate(func(path string) error {
		builds.Add(1)
		return os.WriteFile(path, content, 0o600)
	})

	dir := t.TempDir()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = tpl.CopyTo(filepath.Join(dir, string(rune('a'+i)), "copy.db"))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("copy %d: %v", i, err)
		}
		got, err := os.ReadFile(filepath.Join(dir, string(rune('a'+i)), "copy.db"))
		if err != nil {
			t.Fatalf("read copy %d: %v", i, err)
		}
		if !bytes.Equal(got, content) {
			t.Errorf("copy %d = %q, want %q", i, got, content)
		}
	}
	if n := builds.Load(); n != 1 {
		t.Errorf("built %d times, want 1", n)
	}
}

// TestFileTemplateRefusesAnExistingPath makes sure a copy never overwrites a
// file that a test already has.
func TestFileTemplateRefusesAnExistingPath(t *testing.T) {
	t.Parallel()

	tpl := testenv.NewFileTemplate(func(path string) error {
		return os.WriteFile(path, []byte("x"), 0o600)
	})
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tpl.CopyTo(path); err == nil {
		t.Fatal("copy over an existing file succeeded, want an error")
	}
	if got, _ := os.ReadFile(path); string(got) != "keep" {
		t.Errorf("the existing file now holds %q, want %q", got, "keep")
	}
}

// TestFileTemplateRefusesALeftoverFile makes sure a build that leaves a
// second file (such as a database -wal file) fails, because the copy would
// not hold the whole state.
func TestFileTemplateRefusesALeftoverFile(t *testing.T) {
	t.Parallel()

	tpl := testenv.NewFileTemplate(func(path string) error {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			return err
		}
		return os.WriteFile(path+"-wal", []byte("y"), 0o600)
	})
	err := tpl.CopyTo(filepath.Join(t.TempDir(), "copy.db"))
	if err == nil || !strings.Contains(err.Error(), "-wal") {
		t.Fatalf("copy after a build that left a -wal file: err = %v, want one that names it", err)
	}
}

// TestFileTemplateKeepsTheBuildError makes sure a failed build runs once and
// fails every later call with the same error.
func TestFileTemplateKeepsTheBuildError(t *testing.T) {
	t.Parallel()

	var builds atomic.Int32
	boom := errors.New("boom")
	tpl := testenv.NewFileTemplate(func(string) error {
		builds.Add(1)
		return boom
	})
	for i := 0; i < 2; i++ {
		if err := tpl.CopyTo(filepath.Join(t.TempDir(), "copy.db")); !errors.Is(err, boom) {
			t.Fatalf("call %d: err = %v, want %v", i, err, boom)
		}
	}
	if n := builds.Load(); n != 1 {
		t.Errorf("built %d times, want 1", n)
	}
}
