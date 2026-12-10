package readsurface

import (
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestSetCursorIfAbsent_SetsOnlyWhenNoCursor(t *testing.T) {
	f := newFixture(t)
	first := f.matter("first", "First")
	second := f.matter("second", "Second")
	cur := f.current()

	moved, err := SetCursorIfAbsent(ctx, f.Store, store.ActorHuman, cur, first)
	if err != nil || !moved {
		t.Fatalf("absent cursor: moved=%v err=%v, want moved", moved, err)
	}
	if node, set, err := Cursor(ctx, f.View, cur); err != nil || !set || node != first {
		t.Fatalf("cursor = %q %v %v, want %s", node, set, err, first)
	}
	reports, err := f.ReportedAttention(ctx, f.Repo)
	if err != nil || len(reports) != 1 || reports[0].Node != first || reports[0].Revision != 1 {
		t.Fatalf("reports = %+v %v, want one report for %s at revision 1", reports, err, first)
	}

	moved, err = SetCursorIfAbsent(ctx, f.Store, store.ActorHuman, cur, second)
	if err != nil || moved {
		t.Fatalf("set cursor: moved=%v err=%v, want untouched", moved, err)
	}
	if node, _, _ := Cursor(ctx, f.View, cur); node != first {
		t.Fatalf("cursor = %q, want it still at %s", node, first)
	}
	if got := countCursorMoves(t, f); got != 1 {
		t.Fatalf("cursor.moved events = %d, want 1", got)
	}
}

func TestSetCursorIfAbsent_RespectsAnExplicitClear(t *testing.T) {
	f := newFixture(t)
	m := f.matter("cleared", "Cleared")
	cur := f.current()
	if _, err := SetCursorForTest(f, cur, m); err != nil {
		t.Fatal(err)
	}
	if _, err := clearCursor(ctx, f.Store, store.ActorHuman, cur); err != nil {
		t.Fatal(err)
	}
	moved, err := SetCursorIfAbsent(ctx, f.Store, store.ActorHuman, cur, m)
	if err != nil || moved {
		t.Fatalf("cleared cursor: moved=%v err=%v, want it left cleared", moved, err)
	}
	if _, set, err := Cursor(ctx, f.View, cur); err != nil || set {
		t.Fatalf("cursor set=%v err=%v, want it still cleared", set, err)
	}
	if got := countCursorMoves(t, f); got != 2 {
		t.Fatalf("cursor.moved events = %d, want 2 (set, clear)", got)
	}
}
