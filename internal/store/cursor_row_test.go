package store

import "testing"

func TestCursorRowDistinguishesAbsentSetAndCleared(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	m := h.matter("row", "Row")
	v := h.View

	if node, exists, err := v.CursorRow(h.ctx, h.Clone, h.Worktree); err != nil || exists || node != "" {
		t.Fatalf("never set: %q, %v, %v; want no row", node, exists, err)
	}
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: m}})
	if node, exists, err := v.CursorRow(h.ctx, h.Clone, h.Worktree); err != nil || !exists || node != m {
		t.Fatalf("set: %q, %v, %v; want a row at %s", node, exists, err, m)
	}
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Previous: m}})
	if node, exists, err := v.CursorRow(h.ctx, h.Clone, h.Worktree); err != nil || !exists || node != "" {
		t.Fatalf("cleared: %q, %v, %v; want a row with no node", node, exists, err)
	}
	if _, set, err := v.Cursor(h.ctx, h.Clone, h.Worktree); err != nil || set {
		t.Fatalf("View.Cursor on a cleared row: set=%v err=%v, want false", set, err)
	}
}
