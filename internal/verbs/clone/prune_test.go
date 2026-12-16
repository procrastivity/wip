package clone

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/store/storetest"
	"github.com/procrastivity/wip/internal/tiers"
	"github.com/procrastivity/wip/internal/wiperr"
)

type pruneFixture struct {
	s                         *store.Store
	repo                      store.Repo
	clone                     store.Clone
	main, gone, alive, nodeID string
	liveness                  *tiers.WorktreeLiveness
}

func newPruneFixture(t *testing.T) *pruneFixture {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(storetest.FreshStorePath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	f := &pruneFixture{s: s}
	repoID, cloneID := s.NewID(), s.NewID()
	req := store.Request{Actor: store.ActorHuman, Env: store.Env{Repo: repoID}}
	if _, err := s.Commit(ctx, req, func(_ context.Context, tx *store.Tx) ([]store.Draft, error) {
		f.main, f.gone, f.alive = tx.NewID(), tx.NewID(), tx.NewID()
		return []store.Draft{
			{Type: store.TypeRepoAttached, Subject: repoID, Payload: store.RepoAttached{Label: "fixture"}},
			{Type: store.TypeCloneAttached, Subject: cloneID, Payload: store.CloneAttached{Repo: repoID, GitCommonDir: "/tmp/x/.git", Label: "widget"}},
			{Type: store.TypeWorktreeAttached, Subject: f.main, Payload: store.WorktreeAttached{Clone: cloneID}},
			{Type: store.TypeWorktreeAttached, Subject: f.gone, Payload: store.WorktreeAttached{Clone: cloneID, Name: "gone"}},
			{Type: store.TypeWorktreeAttached, Subject: f.alive, Payload: store.WorktreeAttached{Clone: cloneID, Name: "alive"}},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if f.repo, err = s.Repo(ctx, repoID); err != nil {
		t.Fatal(err)
	}
	if f.clone, err = s.Clone(ctx, cloneID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, req, func(_ context.Context, tx *store.Tx) ([]store.Draft, error) {
		f.nodeID = tx.NewID()
		return []store.Draft{{
			Type: store.TypeMatterCreated, Subject: f.nodeID,
			Payload: store.NodeBirth{Title: "Matter", Locator: "m", SortKey: 1024},
		}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	f.setCursor(t)

	live := &tiers.WorktreeLiveness{Known: true, Gone: map[string]bool{f.gone: true, f.main: true}}
	f.liveness = live
	orig := worktreeLiveness
	worktreeLiveness = func(context.Context, store.View, store.Clone) (tiers.WorktreeLiveness, error) { return *live, nil }
	t.Cleanup(func() { worktreeLiveness = orig })
	return f
}

// setCursor points the gone worktree's cursor at the fixture matter.
func (f *pruneFixture) setCursor(t *testing.T) {
	t.Helper()
	env := store.Env{Repo: f.repo.ID, Clone: f.clone.ID, Worktree: f.gone}
	if _, err := f.s.Commit(context.Background(), store.Request{Actor: store.ActorHuman, Env: env},
		func(context.Context, *store.Tx) ([]store.Draft, error) {
			return []store.Draft{{Type: store.TypeCursorMoved, Subject: f.gone, Payload: store.CursorMoved{Node: f.nodeID}}}, nil
		}); err != nil {
		t.Fatal(err)
	}
}

func (f *pruneFixture) eventCount(t *testing.T) int {
	t.Helper()
	events, err := f.s.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(events)
}

func (f *pruneFixture) newestAttentionNode(t *testing.T) (string, bool) {
	t.Helper()
	events, err := f.s.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Type != store.TypeAttentionReported {
			continue
		}
		var r store.AttentionReport
		if err := json.Unmarshal(events[i].Payload, &r); err != nil {
			t.Fatal(err)
		}
		if r.Worktree == f.gone {
			return r.Node, true
		}
	}
	return "", false
}

func (f *pruneFixture) prune(t *testing.T, dryRun bool) PruneResult {
	t.Helper()
	res, err := Prune(context.Background(), f.s, store.ActorHuman, f.clone, dryRun)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPruneDetachesGoneWorktreeAndClearsItsCursor(t *testing.T) {
	f := newPruneFixture(t)
	ctx := context.Background()
	res := f.prune(t, false)
	want := PruneEntry{Worktree: f.gone, Name: "gone", Detach: true, ClearedCursor: f.nodeID}
	if len(res.Worktrees) != 1 || res.Worktrees[0] != want {
		t.Fatalf("result = %+v, want [%+v]", res.Worktrees, want)
	}
	for id, wantDetached := range map[string]bool{f.gone: true, f.alive: false, f.main: false} {
		if got, err := f.s.WorktreeDetached(ctx, id); err != nil || got != wantDetached {
			t.Errorf("WorktreeDetached(%s) = %v, %v; want %v", id, got, err, wantDetached)
		}
	}
	if _, set, err := f.s.Cursor(ctx, f.clone.ID, f.gone); err != nil || set {
		t.Errorf("cursor set = %v, err %v after prune", set, err)
	}
	if node, ok := f.newestAttentionNode(t); !ok || node != "" {
		t.Errorf("newest attention report node = %q (found %v), want a clear", node, ok)
	}
}

func TestPruneIsIdempotent(t *testing.T) {
	f := newPruneFixture(t)
	f.prune(t, false)
	before := f.eventCount(t)
	res := f.prune(t, false)
	if res.Worktrees == nil || len(res.Worktrees) != 0 {
		t.Fatalf("second prune worktrees = %#v, want empty non-nil", res.Worktrees)
	}
	if after := f.eventCount(t); after != before {
		t.Fatalf("events %d -> %d on a second prune", before, after)
	}
}

func TestPruneDryRunWritesNothing(t *testing.T) {
	f := newPruneFixture(t)
	before := f.eventCount(t)
	res := f.prune(t, true)
	if !res.DryRun || len(res.Worktrees) != 1 || !res.Worktrees[0].Detach {
		t.Fatalf("dry run = %+v", res)
	}
	if after := f.eventCount(t); after != before {
		t.Fatalf("dry run wrote events: %d -> %d", before, after)
	}
	if applied := f.prune(t, false); len(applied.Worktrees) != 1 {
		t.Fatalf("real prune after dry run = %+v", applied)
	}
}

func TestPruneRefusesWhenLivenessUnknown(t *testing.T) {
	f := newPruneFixture(t)
	*f.liveness = tiers.WorktreeLiveness{Known: false, Reason: "git failed"}
	before := f.eventCount(t)
	_, err := Prune(context.Background(), f.s, store.ActorHuman, f.clone, false)
	var we *wiperr.Error
	if !errors.As(err, &we) || we.Code != "refusal.worktree-liveness-unknown" {
		t.Fatalf("err = %v, want refusal.worktree-liveness-unknown", err)
	}
	if after := f.eventCount(t); after != before {
		t.Fatalf("refused prune wrote events: %d -> %d", before, after)
	}
}

func TestPruneReclearsADetachedWorktreeWithACursor(t *testing.T) {
	f := newPruneFixture(t)
	f.prune(t, false)
	f.setCursor(t)

	before := f.eventCount(t)
	res := f.prune(t, false)
	want := PruneEntry{Worktree: f.gone, Name: "gone", Detach: false, ClearedCursor: f.nodeID}
	if len(res.Worktrees) != 1 || res.Worktrees[0] != want {
		t.Fatalf("result = %+v, want [%+v]", res.Worktrees, want)
	}
	events, err := f.s.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var detaches, moves int
	for _, e := range events[before:] {
		switch e.Type {
		case store.TypeWorktreeDetached:
			detaches++
		case store.TypeCursorMoved:
			moves++
		}
	}
	if detaches != 0 || moves != 1 {
		t.Fatalf("new events: %d detach, %d cursor.moved; want 0 and 1", detaches, moves)
	}
}

func TestPrunableFindings(t *testing.T) {
	f := newPruneFixture(t)
	got, err := PrunableFindings(context.Background(), f.s.View, f.clone)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Code != PrunableWorktreeCode || !strings.Contains(got[0].Message, "wip plumbing clone prune") {
		t.Fatalf("findings = %+v", got)
	}
	*f.liveness = tiers.WorktreeLiveness{Known: false, Reason: "git failed"}
	got, err = PrunableFindings(context.Background(), f.s.View, f.clone)
	if err != nil || len(got) != 0 {
		t.Fatalf("unknown liveness findings = %+v, err %v", got, err)
	}
}
