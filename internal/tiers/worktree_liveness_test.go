package tiers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

// livenessFixture is one wip-init'd Clone (main worktree "widget") with a
// wip-init'd linked worktree per entry of linked, keyed by that entry.
type livenessFixture struct {
	s     *store.Store
	main  string
	clone store.Clone
	mainW store.Worktree
	dirs  map[string]string         // key -> worktree dir
	wts   map[string]store.Worktree // key -> recorded Worktree
}

// newLivenessFixture adds one linked worktree per key, at
// <parent of main>/<key>. A key may hold a slash ("x/feat") to put two
// worktree paths with the same basename side by side.
func newLivenessFixture(t *testing.T, keys ...string) livenessFixture {
	t.Helper()
	s := newStore(t)
	main := newRepo(t, "widget")
	res, err := Init(ctx, s, store.ActorHuman, main, "")
	if err != nil {
		t.Fatalf("Init(main): %v", err)
	}
	f := livenessFixture{
		s: s, main: main, clone: res.Clone, mainW: res.Worktree,
		dirs: map[string]string{}, wts: map[string]store.Worktree{},
	}
	for i, key := range keys {
		dir := filepath.Join(filepath.Dir(main), key)
		addWorktree(t, main, dir, "branch-"+string(rune('a'+i)))
		r, err := Init(ctx, s, store.ActorHuman, dir, "")
		if err != nil {
			t.Fatalf("Init(%s): %v", key, err)
		}
		f.dirs[key] = dir
		f.wts[key] = r.Worktree
	}
	return f
}

func (f livenessFixture) check(t *testing.T) WorktreeLiveness {
	t.Helper()
	l, err := GoneWorktrees(ctx, f.s.View, f.clone)
	if err != nil {
		t.Fatalf("GoneWorktrees: %v", err)
	}
	return l
}

// assertGone checks that exactly the worktrees named by goneKeys are gone.
func (f livenessFixture) assertGone(t *testing.T, l WorktreeLiveness, goneKeys ...string) {
	t.Helper()
	if !l.Known {
		t.Fatalf("Known = false (%s), want true", l.Reason)
	}
	want := map[string]bool{}
	for _, k := range goneKeys {
		want[f.wts[k].ID] = true
	}
	for key, w := range f.wts {
		if got := l.IsGone(w.ID); got != want[w.ID] {
			t.Errorf("IsGone(%s, name %q) = %v, want %v", key, w.Name, got, want[w.ID])
		}
	}
	if l.IsGone(f.mainW.ID) {
		t.Error("the main worktree is reported gone, want never")
	}
	if len(l.Gone) != len(want) {
		t.Errorf("Gone = %v, want %d entries", l.Gone, len(want))
	}
}

func TestGoneWorktrees_AllLive(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	l := f.check(t)
	f.assertGone(t, l)
	if l.Gone == nil {
		t.Error("Gone is nil when Known, want an empty map")
	}
}

// A worktree directory deleted with rm -rf stays in `git worktree list`,
// marked prunable. It counts as gone.
func TestGoneWorktrees_DeletedDirectoryIsGone(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	if err := os.RemoveAll(f.dirs["widget-a"]); err != nil {
		t.Fatal(err)
	}
	if out := run(t, f.main, "worktree", "list", "--porcelain"); !strings.Contains(out, "prunable") {
		t.Fatalf("precondition: git does not list the deleted worktree as prunable:\n%s", out)
	}
	f.assertGone(t, f.check(t), "widget-a")

	// Read-only: the recorded rows are all still there.
	wts, err := f.s.WorktreesOfClone(ctx, f.clone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 3 {
		t.Errorf("recorded worktrees after the check = %d, want 3 (main + 2)", len(wts))
	}
}

// `git worktree remove` drops the worktree from git's list entirely.
func TestGoneWorktrees_RemovedWorktreeIsGone(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	run(t, f.main, "worktree", "remove", f.dirs["widget-b"])
	f.assertGone(t, f.check(t), "widget-b")
}

// After `git worktree prune`, a deleted worktree is absent, not prunable.
func TestGoneWorktrees_PrunedWorktreeIsGone(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	if err := os.RemoveAll(f.dirs["widget-a"]); err != nil {
		t.Fatal(err)
	}
	run(t, f.main, "worktree", "prune")
	f.assertGone(t, f.check(t), "widget-a")
}

// git names the second worktree at .../y/feat "feat1", not "feat". The
// check must use git's name (CurrentWorktreeName's basis), not the path's
// basename, or it would call the wrong worktree gone.
func TestGoneWorktrees_UsesGitsWorktreeNameNotPathBasename(t *testing.T) {
	f := newLivenessFixture(t, "x/feat", "y/feat")
	if f.wts["x/feat"].Name != "feat" || f.wts["y/feat"].Name != "feat1" {
		t.Fatalf("precondition: recorded names = %q, %q, want feat, feat1",
			f.wts["x/feat"].Name, f.wts["y/feat"].Name)
	}
	if err := os.RemoveAll(f.dirs["x/feat"]); err != nil {
		t.Fatal(err)
	}
	f.assertGone(t, f.check(t), "x/feat")
}

// A locked worktree whose directory is offline is not prunable in git, and
// is not gone here.
func TestGoneWorktrees_LockedOfflineWorktreeIsLive(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	run(t, f.main, "worktree", "lock", f.dirs["widget-a"])
	if err := os.RemoveAll(f.dirs["widget-a"]); err != nil {
		t.Fatal(err)
	}
	f.assertGone(t, f.check(t))
}

// When the git-common-dir itself is gone, the answer is "unknown", never
// "every worktree is gone".
func TestGoneWorktrees_MissingCommonDirIsUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a")
	if err := os.RemoveAll(f.main); err != nil {
		t.Fatal(err)
	}
	l := f.check(t)
	if l.Known {
		t.Fatalf("Known = true with the git-common-dir deleted, want false (Gone = %v)", l.Gone)
	}
	if l.Reason == "" {
		t.Error("Reason is empty, want why the check could not run")
	}
	if l.IsGone(f.wts["widget-a"].ID) {
		t.Error("IsGone = true while Known = false, want false")
	}
}

// When git fails, the answer is "unknown", never "every worktree is gone".
func TestGoneWorktrees_GitFailureIsUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a")
	notGit := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notGit))
	l, err := GoneWorktrees(ctx, f.s.View, store.Clone{ID: f.clone.ID, GitCommonDir: notGit})
	if err != nil {
		t.Fatalf("GoneWorktrees: %v, want a nil error and Known = false", err)
	}
	if l.Known || l.Reason == "" {
		t.Errorf("got Known = %v, Reason = %q; want false and a reason", l.Known, l.Reason)
	}
}

func TestGoneWorktrees_CanceledContextIsAnError(t *testing.T) {
	f := newLivenessFixture(t, "widget-a")
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := GoneWorktrees(cctx, f.s.View, f.clone); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestParseWorktreePorcelain(t *testing.T) {
	out := strings.Join([]string{
		"worktree /r/main", "HEAD 1111", "branch refs/heads/main", "",
		"worktree /r/gone", "HEAD 2222", "branch refs/heads/c", "prunable gitdir file points to non-existent location", "",
		"worktree /r/locked", "HEAD 3333", "detached", "locked on usb disk", "",
		"worktree /r/bare", "bare", "",
		"worktree /r/with space", "HEAD 4444", "locked", "prunable", "",
	}, "\x00")
	got := parseWorktreePorcelain(out)
	want := []porcelainWorktree{
		{Path: "/r/main"},
		{Path: "/r/gone", Prunable: true},
		{Path: "/r/locked", Locked: true},
		{Path: "/r/bare", Bare: true},
		{Path: "/r/with space", Locked: true, Prunable: true},
	}
	if len(got) != len(want) {
		t.Fatalf("parsed %d records, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
