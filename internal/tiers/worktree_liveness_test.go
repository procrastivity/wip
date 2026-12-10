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

// assertUnknown checks that l refuses to answer, and so reports no
// worktree gone.
func (f livenessFixture) assertUnknown(t *testing.T, l WorktreeLiveness) {
	t.Helper()
	if l.Known {
		t.Fatalf("Known = true (Gone = %v), want false", l.Gone)
	}
	if l.Reason == "" {
		t.Error("Reason is empty, want why the check could not run")
	}
	for key, w := range f.wts {
		if l.IsGone(w.ID) {
			t.Errorf("IsGone(%s) = true while Known = false, want false", key)
		}
	}
}

// git exports GIT_DIR (and sometimes GIT_WORK_TREE and friends) to hooks.
// A check run from a hook must not let those redirect git: when every
// worktree resolved to one git-dir, every other worktree looked gone, and
// `clone prune` detached live worktrees.
func TestGoneWorktrees_RepoEnvVarsDoNotRedirect(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  func(t *testing.T, f livenessFixture) map[string]string
	}{
		{"GIT_DIR", func(_ *testing.T, f livenessFixture) map[string]string {
			return map[string]string{"GIT_DIR": filepath.Join(f.clone.GitCommonDir, "worktrees", f.wts["widget-a"].Name)}
		}},
		{"GIT_WORK_TREE", func(_ *testing.T, f livenessFixture) map[string]string {
			return map[string]string{"GIT_WORK_TREE": f.dirs["widget-a"]}
		}},
		{"GIT_DIR and GIT_WORK_TREE", func(_ *testing.T, f livenessFixture) map[string]string {
			return map[string]string{
				"GIT_DIR":       filepath.Join(f.clone.GitCommonDir, "worktrees", f.wts["widget-a"].Name),
				"GIT_WORK_TREE": f.dirs["widget-a"],
			}
		}},
		{"GIT_COMMON_DIR and GIT_INDEX_FILE", func(t *testing.T, _ livenessFixture) map[string]string {
			return map[string]string{
				"GIT_COMMON_DIR": t.TempDir(),
				"GIT_INDEX_FILE": filepath.Join(t.TempDir(), "index"),
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLivenessFixture(t, "widget-a", "widget-b", "widget-c")
			if err := os.RemoveAll(f.dirs["widget-c"]); err != nil {
				t.Fatal(err)
			}
			for k, v := range tc.env(t, f) {
				t.Setenv(k, v)
			}
			f.assertGone(t, f.check(t), "widget-c")
		})
	}
}

// A worktree whose .git file was copied from another worktree still has
// its own admin entry, and git still lists it at its own path. Names come
// from the admin entries, so both worktrees map to their own names and
// stay live. (Asking git inside the copied worktree would name the other
// worktree, and call this one gone.)
func TestGoneWorktrees_CopiedDotGitFileKeepsBothLive(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	raw, err := os.ReadFile(filepath.Join(f.dirs["widget-a"], ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dirs["widget-b"], ".git"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	f.assertGone(t, f.check(t))
}

// Two admin entries whose gitdir files point at the same worktree cannot
// be told apart. The check must refuse to answer, not pick one.
func TestGoneWorktrees_AmbiguousAdminEntriesAreUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	admin := filepath.Join(f.clone.GitCommonDir, "worktrees")
	raw, err := os.ReadFile(filepath.Join(admin, f.wts["widget-a"].Name, "gitdir"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(admin, f.wts["widget-b"].Name, "gitdir"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	f.assertUnknown(t, f.check(t))
}

// git leaves out of its list an admin entry whose gitdir file it cannot
// read. The worktree itself may still work, so a recorded worktree in that
// state is "unknown", not gone.
func TestGoneWorktrees_UnreadableGitdirIsUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a", "widget-b")
	gitdir := filepath.Join(f.clone.GitCommonDir, "worktrees", f.wts["widget-b"].Name, "gitdir")
	if err := os.Remove(gitdir); err != nil {
		t.Fatal(err)
	}
	if out := run(t, f.main, "worktree", "list", "--porcelain"); strings.Contains(out, f.dirs["widget-b"]) {
		t.Fatalf("precondition: git still lists the worktree without its gitdir file:\n%s", out)
	}
	f.assertUnknown(t, f.check(t))
}

// git 2.48+ can record worktree paths relative to the admin entry. The
// check resolves them against the entry, as git does.
func TestGoneWorktrees_RelativeWorktreePaths(t *testing.T) {
	f := newLivenessFixture(t)
	run(t, f.main, "config", "worktree.useRelativePaths", "true")
	for i, key := range []string{"widget-a", "widget-b"} {
		dir := filepath.Join(filepath.Dir(f.main), key)
		addWorktree(t, f.main, dir, "rel-"+string(rune('a'+i)))
		r, err := Init(ctx, f.s, store.ActorHuman, dir, "")
		if err != nil {
			t.Fatalf("Init(%s): %v", key, err)
		}
		f.dirs[key] = dir
		f.wts[key] = r.Worktree
	}
	raw, err := os.ReadFile(filepath.Join(f.clone.GitCommonDir, "worktrees", f.wts["widget-a"].Name, "gitdir"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(strings.TrimSpace(string(raw))) {
		t.Skip("this git does not support worktree.useRelativePaths")
	}
	f.assertGone(t, f.check(t))
	if err := os.RemoveAll(f.dirs["widget-b"]); err != nil {
		t.Fatal(err)
	}
	f.assertGone(t, f.check(t), "widget-b")
}

// `git worktree list -z` needs git 2.36 or later. An older git rejects
// -z; the check then names the requirement instead of guessing from the
// non -z output.
func TestGoneWorktrees_GitWithoutDashZIsUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a")
	bin := t.TempDir()
	script := "#!/bin/sh\necho \"error: unknown switch \\`z'\" >&2\nexit 129\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	l := f.check(t)
	f.assertUnknown(t, l)
	if !strings.Contains(l.Reason, "2.36") {
		t.Errorf("Reason = %q, want it to name git 2.36", l.Reason)
	}
}

// A common dir that fails git's repository check (HEAD truncated by a
// crash, refs/ gone) must not let git search upward: a parent repository
// (a dotfiles repo at $HOME) would answer instead, list none of this
// Clone's worktrees, and every linked worktree would look gone.
func TestGoneWorktrees_DamagedCommonDirDoesNotWalkUp(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(t *testing.T, f livenessFixture)
	}{
		{"truncated HEAD", func(t *testing.T, f livenessFixture) {
			if err := os.WriteFile(filepath.Join(f.clone.GitCommonDir, "HEAD"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"missing refs dir", func(t *testing.T, f livenessFixture) {
			run(t, f.main, "pack-refs", "--all")
			if err := os.RemoveAll(filepath.Join(f.clone.GitCommonDir, "refs")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLivenessFixture(t, "widget-a", "widget-b")
			run(t, filepath.Dir(f.main), "init", "-q") // the parent repository
			tc.damage(t, f)
			f.assertUnknown(t, f.check(t))
		})
	}
}

// When git's first entry is not this common dir's main worktree, git
// answered for another repository: the check refuses to answer.
func TestGoneWorktrees_ForeignMainWorktreeIsUnknown(t *testing.T) {
	f := newLivenessFixture(t, "widget-a")
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf 'worktree /somewhere/else\\000HEAD 1111\\000\\000'\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	l := f.check(t)
	f.assertUnknown(t, l)
	if !strings.Contains(l.Reason, "/somewhere/else") {
		t.Errorf("Reason = %q, want it to name the foreign main worktree", l.Reason)
	}
}

// With safe.bareRepository=explicit, git refuses to discover a bare
// repository from inside it, but accepts an explicit --git-dir. The check
// names the repository explicitly, so bare Clones still get an answer.
func TestGoneWorktrees_BareRepoWithSafeBareRepositoryExplicit(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	src := newRepo(t, "src")
	run(t, src, "commit", "--allow-empty", "-q", "-m", "init")
	bare := filepath.Join(root, "repo.git")
	run(t, root, "clone", "-q", "--bare", src, bare)
	run(t, bare, "remote", "remove", "origin") // a local path is not a remote wip accepts
	f := livenessFixture{s: s, dirs: map[string]string{}, wts: map[string]store.Worktree{}}
	for _, key := range []string{"wt-a", "wt-b"} {
		dir := filepath.Join(root, key)
		run(t, bare, "worktree", "add", "-q", "-b", key, dir)
		r, err := Init(ctx, s, store.ActorHuman, dir, "")
		if err != nil {
			t.Fatalf("Init(%s): %v", key, err)
		}
		f.clone = r.Clone
		f.dirs[key] = dir
		f.wts[key] = r.Worktree
	}
	if got, want := resolvePath(f.clone.GitCommonDir), resolvePath(bare); got != want {
		t.Fatalf("precondition: Clone git common dir = %s, want %s", got, want)
	}
	gitconfig := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(gitconfig, []byte("[safe]\n\tbareRepository = explicit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	f.assertGone(t, f.check(t))
	if err := os.RemoveAll(f.dirs["wt-b"]); err != nil {
		t.Fatal(err)
	}
	f.assertGone(t, f.check(t), "wt-b")
}

// A Clone whose git common dir is recorded through a symlink still
// matches relative gitdir entries: they are resolved against the real
// common dir, as git resolves them.
func TestGoneWorktrees_RelativePathsSymlinkedCommonDir(t *testing.T) {
	f := newLivenessFixture(t)
	run(t, f.main, "config", "worktree.useRelativePaths", "true")
	dir := filepath.Join(filepath.Dir(f.main), "widget-a")
	addWorktree(t, f.main, dir, "rel-a")
	r, err := Init(ctx, f.s, store.ActorHuman, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	f.dirs["widget-a"] = dir
	f.wts["widget-a"] = r.Worktree
	raw, err := os.ReadFile(filepath.Join(f.clone.GitCommonDir, "worktrees", r.Worktree.Name, "gitdir"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(strings.TrimSpace(string(raw))) {
		t.Skip("this git does not support worktree.useRelativePaths")
	}
	alias := filepath.Join(t.TempDir(), "elsewhere", "alias")
	if err := os.MkdirAll(filepath.Dir(alias), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.main, alias); err != nil {
		t.Fatal(err)
	}
	f.clone.GitCommonDir = filepath.Join(alias, ".git")
	f.assertGone(t, f.check(t))
}
