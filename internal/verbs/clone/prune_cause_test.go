package clone

import (
	"context"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

// An entry with its own detach chains its cursor.moved to that detach; an
// already-detached entry has no detach to point at, so its cursor.moved sits at
// the command's origin and never names another worktree's detach.
func TestPruneCursorMovedCausation(t *testing.T) {
	ctx := context.Background()
	f := newPruneFixture(t)
	f.prune(t, false) // detaches f.gone

	var fresh string
	env := store.Env{Repo: f.repo.ID, Clone: f.clone.ID}
	if _, err := f.s.Commit(ctx, store.Request{Actor: store.ActorHuman, Env: env},
		func(_ context.Context, tx *store.Tx) ([]store.Draft, error) {
			fresh = tx.NewID()
			return []store.Draft{{Type: store.TypeWorktreeAttached, Subject: fresh, Payload: store.WorktreeAttached{Clone: f.clone.ID, Name: "fresh"}}}, nil
		}); err != nil {
		t.Fatal(err)
	}
	f.liveness.Gone[fresh] = true
	freshEnv := store.Env{Repo: f.repo.ID, Clone: f.clone.ID, Worktree: fresh}
	if _, err := f.s.Commit(ctx, store.Request{Actor: store.ActorHuman, Env: freshEnv},
		func(context.Context, *store.Tx) ([]store.Draft, error) {
			return []store.Draft{{Type: store.TypeCursorMoved, Subject: fresh, Payload: store.CursorMoved{Node: f.nodeID}}}, nil
		}); err != nil {
		t.Fatal(err)
	}
	f.setCursor(t) // f.gone: detached, cursor set again

	before := f.eventCount(t)
	f.prune(t, false)
	events, err := f.s.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var detachID string
	moves := map[string]store.Event{}
	for _, e := range events[before:] {
		switch e.Type {
		case store.TypeWorktreeDetached:
			if e.Subject != fresh {
				t.Fatalf("unexpected detach of %s", e.Subject)
			}
			detachID = e.ID
		case store.TypeCursorMoved:
			moves[e.Subject] = e
		}
	}
	if detachID == "" || len(moves) != 2 {
		t.Fatalf("detach %q, %d cursor.moved; want a detach and 2 moves", detachID, len(moves))
	}
	if got := moves[fresh].Causation; got != detachID {
		t.Fatalf("fresh cursor.moved causation = %s, want its detach %s", got, detachID)
	}
	if got := moves[f.gone]; got.Causation == detachID {
		t.Fatalf("already-detached cursor.moved caused by another worktree's detach %s", detachID)
	}
}
