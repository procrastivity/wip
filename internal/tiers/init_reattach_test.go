package tiers

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestInit_ReattachesADetachedWorktree(t *testing.T) {
	s := newStore(t)
	mainDir := newRepo(t, "widget")
	if _, err := Init(ctx, s, store.ActorHuman, mainDir, ""); err != nil {
		t.Fatal(err)
	}
	wtDir := addWorktree(t, mainDir, filepath.Join(filepath.Dir(mainDir), "widget-feature"), "feature")
	wt, err := Init(ctx, s, store.ActorHuman, wtDir, "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Commit(ctx, store.Request{Actor: store.ActorHuman, Env: store.Env{Repo: wt.Repo.ID}},
		func(context.Context, *store.Tx) ([]store.Draft, error) {
			return []store.Draft{{
				Type: store.TypeWorktreeDetached, Subject: wt.Worktree.ID,
				Payload: store.WorktreeDetached{Clone: wt.Clone.ID},
			}}, nil
		}); err != nil {
		t.Fatal(err)
	}

	again, err := Init(ctx, s, store.ActorHuman, wtDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !again.Reattached || again.AlreadyInitialized || again.Worktree.ID != wt.Worktree.ID {
		t.Fatalf("re-init = reattached %v, already %v, worktree %s (want %s)",
			again.Reattached, again.AlreadyInitialized, again.Worktree.ID, wt.Worktree.ID)
	}
	if detached, err := s.WorktreeDetached(ctx, wt.Worktree.ID); err != nil || detached {
		t.Fatalf("detached = %v, err %v after re-init", detached, err)
	}

	before, err := s.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	third, err := Init(ctx, s, store.ActorHuman, wtDir, "")
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !third.AlreadyInitialized || len(after) != len(before) {
		t.Fatalf("third init: already %v, events %d -> %d", third.AlreadyInitialized, len(before), len(after))
	}
}
