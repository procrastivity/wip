package testenv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// FileTemplate is a file that costs a lot to build, such as a fully migrated
// database. It is built at most once per test binary, and each test gets its
// own copy. The content is kept in memory, so nothing is left on disk for a
// TestMain to remove.
type FileTemplate struct {
	build func(path string) error

	once sync.Once
	data []byte
	err  error
}

// NewFileTemplate returns a FileTemplate whose content build writes to path.
// build runs on the first CopyTo, in a temporary directory that is removed as
// soon as the content is read. When build returns, path must be the only entry
// in that directory: close a database before returning, so that no -wal or
// -shm file is left beside it.
func NewFileTemplate(build func(path string) error) *FileTemplate {
	return &FileTemplate{build: build}
}

// CopyTo writes a copy of the template to path. It creates the parent
// directory (mode 0o700) if necessary, and refuses a path that already
// exists. It is safe for concurrent use; concurrent first calls wait for one
// build. A failed build fails every call with the same error.
func (f *FileTemplate) CopyTo(path string) error {
	f.once.Do(f.load)
	if f.err != nil {
		return f.err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("testenv: prepare %s: %w", filepath.Dir(path), err)
	}
	// 0o644 is the mode SQLite gives a new database file (before umask).
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("testenv: copy the template: %w", err)
	}
	if _, err := out.Write(f.data); err != nil {
		_ = out.Close()
		return fmt.Errorf("testenv: copy the template to %s: %w", path, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("testenv: copy the template to %s: %w", path, err)
	}
	return nil
}

func (f *FileTemplate) load() {
	// If build panics, once is still done: this error stays for later calls.
	f.err = errors.New("testenv: the template build did not return")
	dir, err := os.MkdirTemp("", "wip-template-*")
	if err != nil {
		f.err = fmt.Errorf("testenv: template directory: %w", err)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	path := filepath.Join(dir, "template")
	if err := f.build(path); err != nil {
		f.err = fmt.Errorf("testenv: build the template: %w", err)
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		f.err = fmt.Errorf("testenv: read the template directory: %w", err)
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) != 1 || names[0] != filepath.Base(path) {
		f.err = fmt.Errorf("testenv: the template build left %v; it must leave only %q (close every handle before returning)", names, filepath.Base(path))
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		f.err = fmt.Errorf("testenv: read the template: %w", err)
		return
	}
	f.data, f.err = data, nil
}
