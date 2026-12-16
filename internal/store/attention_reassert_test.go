package store

import (
	"path/filepath"
	"reflect"
	"testing"
)

func attentionEventsOfType(t *testing.T, h *harness, typ string) []Event {
	t.Helper()
	events, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out []Event
	for _, ev := range events {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

func TestReassertAttentionResendsCursorAtNextRevision(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	m := h.matter("reasserted", "Reasserted")
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: m}})

	report, ok, err := h.ReassertAttention(h.ctx, h.req())
	if err != nil || !ok {
		t.Fatalf("ReassertAttention = %+v, %v, %v; want a re-sent report", report, ok, err)
	}
	if report.Node != m || report.Revision != 2 || report.Clone != h.Clone || report.Worktree != h.Worktree || report.Name != "main" {
		t.Fatalf("report = %+v, want node %s at revision 2 for this worktree", report, m)
	}
	reports, err := h.ReportedAttention(h.ctx, h.Repo)
	if err != nil || len(reports) != 1 || reports[0].Node != m || reports[0].Revision != 2 {
		t.Fatalf("reports = %+v, %v; want one row at revision 2", reports, err)
	}
	if got := len(attentionEventsOfType(t, h, TypeCursorMoved)); got != 1 {
		t.Fatalf("cursor.moved events = %d, want 1: a re-send is not a cursor move", got)
	}
	sent := attentionEventsOfType(t, h, TypeAttentionReported)
	if len(sent) != 2 {
		t.Fatalf("attention.reported events = %d, want 2", len(sent))
	}
	// Step-01 reads report age from the subject's ULID time: the re-send
	// must carry a fresh subject minted at write time.
	if sent[1].Subject == sent[0].Subject {
		t.Fatal("re-send reused the earlier report's subject")
	}
	first, err := timeOfID(sent[0].Subject)
	if err != nil {
		t.Fatal(err)
	}
	second, err := timeOfID(sent[1].Subject)
	if err != nil {
		t.Fatal(err)
	}
	if second.Before(first) {
		t.Fatalf("re-send subject time %v is before the first report's %v", second, first)
	}
	if node, set, err := h.Cursor(h.ctx, h.Clone, h.Worktree); err != nil || !set || node != m {
		t.Fatalf("cursor = %q, %v, %v; want it unchanged at %s", node, set, err, m)
	}
	if err = h.Rebuild(h.ctx); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := h.ReportedAttention(h.ctx, h.Repo)
	if err != nil || !reflect.DeepEqual(reports, rebuilt) {
		t.Fatalf("rebuild changed reports: %+v %v", rebuilt, err)
	}
}

func TestReassertAttentionWithoutCursorWritesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	m := h.matter("cleared", "Cleared")
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := h.ReassertAttention(h.ctx, h.req()); err != nil || ok {
		t.Fatalf("never-set cursor: ok=%v err=%v, want a no-op", ok, err)
	}
	after, _ := h.Events(h.ctx)
	if len(after) != len(before) {
		t.Fatalf("no-op re-send appended %d events", len(after)-len(before))
	}

	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: m}})
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Previous: m}})
	before, _ = h.Events(h.ctx)
	if _, ok, err := h.ReassertAttention(h.ctx, h.req()); err != nil || ok {
		t.Fatalf("cleared cursor: ok=%v err=%v, want a no-op", ok, err)
	}
	after, _ = h.Events(h.ctx)
	if len(after) != len(before) {
		t.Fatalf("no-op re-send after clear appended %d events", len(after)-len(before))
	}
	reports, err := h.ReportedAttention(h.ctx, h.Repo)
	if err != nil || len(reports) != 1 || reports[0].Node != "" || reports[0].Revision != 2 {
		t.Fatalf("reports = %+v, %v; want the clear at revision 2", reports, err)
	}
}

func TestReassertAttentionRefusesBadRequests(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	m := h.matter("refused", "Refused")
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: m}})
	env := h.req().Env
	if _, _, err := h.ReassertAttention(h.ctx, Request{Actor: Actor("nobody"), Env: env}); err == nil {
		t.Fatal("accepted an invalid actor")
	}
	if _, _, err := h.ReassertAttention(h.ctx, Request{Actor: ActorHuman, Env: Env{Repo: h.Repo, Clone: h.Clone}}); err == nil {
		t.Fatal("accepted a request with no worktree")
	}
	if _, _, err := h.ReassertAttention(h.ctx, Request{Actor: RoleActor("builder"), Env: env}); err == nil {
		t.Fatal("accepted a role actor with no open spawn")
	}
	if got := len(attentionEventsOfType(t, h, TypeAttentionReported)); got != 1 {
		t.Fatalf("refused re-sends appended reports: %d, want 1", got)
	}
}

func TestReassertAttentionBeforeV17IsNoOp(t *testing.T) {
	t.Parallel()

	h := newHarnessAt(t, filepath.Join(t.TempDir(), "wip.db"), register[:16], 16)
	m := h.matter("old", "Old")
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: m}})
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := h.ReassertAttention(h.ctx, h.req()); err != nil || ok {
		t.Fatalf("v16 store: ok=%v err=%v, want a no-op", ok, err)
	}
	after, _ := h.Events(h.ctx)
	if len(after) != len(before) {
		t.Fatal("v16 re-send appended events")
	}
}
