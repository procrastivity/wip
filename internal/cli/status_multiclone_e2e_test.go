package cli_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

// Two clones of one Repo: status in clone A sees a deleted worktree of clone B,
// and `clone prune` acts only on the clone it runs in. The advice must name
// clone B, and a dry run must write nothing.
func TestStatusMultiClonePruneAdviceNamesTheClone(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wip.db")
	dbEnv := []string{"WIP_DB_PATH=" + dbPath}
	a := newGitRepo(t, "widget")
	gitIn(t, a, "remote", "add", "origin", "git@github.com:acme/widget.git")
	gitIn(t, a, "commit", "-q", "--allow-empty", "-m", "init")
	b := newGitRepo(t, "widget2")
	gitIn(t, b, "remote", "add", "origin", "git@github.com:acme/widget.git")
	gitIn(t, b, "commit", "-q", "--allow-empty", "-m", "init")
	invoke := func(in string, args ...string) string {
		t.Helper()
		r := runIn(t, in, dbEnv, args...)
		if r.exitCode != 0 {
			t.Fatalf("%v in %s: exit=%d stdout=%q stderr=%q", args, in, r.exitCode, r.stdout, r.stderr)
		}
		return r.stdout
	}
	invoke(a, "init")
	invoke(b, "init")
	m := mustJSON[nodePayload](t, invoke(a, "plumbing", "matter", "create", "--title", "Beta", "--json"))
	wt := filepath.Join(filepath.Dir(b), "feat")
	gitIn(t, b, "worktree", "add", "-q", "-b", "feat", wt)
	invoke(wt, "init")
	invoke(wt, "plumbing", "next", "--set", m.Locator)
	gitIn(t, b, "worktree", "remove", "--force", wt)

	st := invoke(a, "status")
	if !strings.Contains(st, `wip plumbing clone prune in clone "widget2"`) {
		t.Fatalf("status in clone A lacks the clone-qualified advice:\n%s", st)
	}
	if pr := invoke(a, "plumbing", "clone", "prune"); !strings.Contains(pr, "nothing to prune") {
		t.Fatalf("prune in clone A = %q, want nothing to prune", pr)
	}

	// Run in clone B, the advice works.
	if pr := invoke(b, "plumbing", "clone", "prune"); !strings.Contains(pr, "detached worktree") {
		t.Fatalf("prune in clone B = %q, want a detach", pr)
	}
	if st := invoke(a, "status"); strings.Contains(st, "clone prune") {
		t.Fatalf("status still advises prune after prune in clone B:\n%s", st)
	}
}

func eventCountAt(t *testing.T, dbPath string) int {
	t.Helper()
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	events, err := s.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(events)
}

// `clone prune --dry-run` is read-only: it must not adopt a remote key.
func TestClonePruneDryRunWritesNothing(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wip.db")
	dbEnv := []string{"WIP_DB_PATH=" + dbPath}
	dir := newGitRepo(t, "widget")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	if r := runIn(t, dir, dbEnv, "init"); r.exitCode != 0 {
		t.Fatalf("init: %q", r.stderr)
	}
	// A remote appearing after init gives the next resolving verb a key to adopt.
	gitIn(t, dir, "remote", "add", "origin", "git@github.com:acme/widget.git")
	before := eventCountAt(t, dbPath)
	if r := runIn(t, dir, dbEnv, "plumbing", "clone", "prune", "--dry-run"); r.exitCode != 0 {
		t.Fatalf("dry run: exit=%d stderr=%q", r.exitCode, r.stderr)
	}
	if after := eventCountAt(t, dbPath); after != before {
		t.Fatalf("dry run wrote %d event(s)", after-before)
	}
}
