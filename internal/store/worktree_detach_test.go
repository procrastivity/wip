package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func (h *harness) detachDraft(worktree string) Draft {
	return Draft{Type: TypeWorktreeDetached, Subject: worktree, Payload: WorktreeDetached{Clone: h.Clone}}
}

func (h *harness) reattachDraft(worktree string) Draft {
	return Draft{Type: TypeWorktreeReattached, Subject: worktree, Payload: WorktreeReattached{Clone: h.Clone}}
}

func (h *harness) mustDetached(what, worktree string, want bool) {
	h.t.Helper()
	got, err := h.WorktreeDetached(h.ctx, worktree)
	if err != nil {
		h.t.Fatalf("%s: %v", what, err)
	}
	if got != want {
		h.t.Errorf("%s: detached = %v, want %v", what, got, want)
	}
}

func TestWorktreeDetachMarksTheRowAndReattachClearsIt(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	repoEnv := h.with(Env{Repo: h.Repo})

	h.mustDetached("before detach", feature, false)
	ev := repoEnv.commit(h.detachDraft(feature))[0]
	h.mustDetached("after detach", feature, true)
	row := h.rowOf("worktrees", "id = ?", feature)
	if row["detached_event"] != sqlLit(t, ev.ID) || row["last_event"] != sqlLit(t, ev.ID) {
		t.Errorf("detached row = %v, want detached_event and last_event = %s", row, ev.ID)
	}

	repoEnv.commit(h.reattachDraft(feature))
	h.mustDetached("after reattach", feature, false)
}

func TestWorktreeDetachRefusals(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	repoEnv := h.with(Env{Repo: h.Repo})
	refuse := func(d Draft) error {
		return repoEnv.commitError(func(context.Context, *Tx) ([]Draft, error) { return []Draft{d}, nil })
	}

	refusalMentions(t, "detach main", refuse(h.detachDraft(h.Worktree)), "main worktree")
	refusalMentions(t, "reattach live", refuse(h.reattachDraft(feature)), "not detached")
	repoEnv.commit(h.detachDraft(feature))
	refusalMentions(t, "second detach", refuse(h.detachDraft(feature)), "already detached")
	refusalMentions(t, "mismatched clone",
		refuse(Draft{Type: TypeWorktreeReattached, Subject: feature, Payload: WorktreeReattached{Clone: h.NewID()}}),
		"belongs to clone")
	refusalMentions(t, "unknown subject", refuse(h.detachDraft(h.NewID())), "names no worktree")
}

func TestPruneShapedCommitClearsTheDetachedWorktreesAttention(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	m := h.matter("m", "Matter")

	featureEnv := Env{Repo: h.Repo, Clone: h.Clone, Worktree: feature}
	h.with(featureEnv).commit(Draft{Type: TypeCursorMoved, Subject: feature, Payload: CursorMoved{Node: m}})
	if _, set, err := h.Cursor(h.ctx, h.Clone, feature); err != nil || !set {
		t.Fatalf("cursor set = %v, err %v", set, err)
	}

	pruneEnv := featureEnv
	h.with(Env{Repo: h.Repo, Clone: h.Clone}).commit(
		h.detachDraft(feature),
		Draft{Type: TypeCursorMoved, Subject: feature, Env: &pruneEnv, Cause: 0, Payload: CursorMoved{Previous: m}},
	)
	if _, set, err := h.Cursor(h.ctx, h.Clone, feature); err != nil || set {
		t.Fatalf("cursor still set = %v, err %v", set, err)
	}

	events, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var last *AttentionReport
	for _, e := range events {
		if e.Type != TypeAttentionReported {
			continue
		}
		var r AttentionReport
		if err := json.Unmarshal(e.Payload, &r); err != nil {
			t.Fatal(err)
		}
		last = &r
	}
	if last == nil {
		t.Fatal("no attention.reported event")
	}
	if last.Worktree != feature || last.Clone != h.Clone || last.Node != "" {
		t.Errorf("newest attention report = %+v, want a clear for worktree %s", *last, feature)
	}
}

func TestWorktreeDetachRebuildsIdentically(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "live"})
	repoEnv := h.with(Env{Repo: h.Repo})
	repoEnv.commit(h.detachDraft(feature))
	repoEnv.commit(h.reattachDraft(feature))
	repoEnv.commit(h.detachDraft(feature))

	before := h.snapshotProjection()
	if err := h.Rebuild(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.wantSameProjection("after rebuild", before, h.snapshotProjection())
	h.mustDetached("after rebuild", feature, true)
}

func TestV19AddsANullDetachColumn(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "wip.db")
	h := newHarnessAt(t, path, register, 18)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	h.mustDetached("at v18", feature, false)

	h, err := h.reopen(register, 19)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.SchemaVersion(); got != 19 {
		t.Fatalf("schema version = %d, want 19", got)
	}
	h.mustDetached("at v19", feature, false)
	h.with(Env{Repo: h.Repo}).commit(h.detachDraft(feature))
	h.mustDetached("after detach", feature, true)
}
