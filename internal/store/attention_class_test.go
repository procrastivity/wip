package store

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestClassifyAttentionPrecedence(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Hour)
	old := now.Add(-AttentionStaleAfter - time.Millisecond)
	edge := now.Add(-AttentionStaleAfter)
	for _, tc := range []struct {
		name string
		d    ReportedAttentionDetail
		now  time.Time
		want AttentionClass
	}{
		{"live node is active", ReportedAttentionDetail{State: "reported", ReportedAt: fresh}, now, AttentionActive},
		{"done unsealed awaits gates", ReportedAttentionDetail{State: "awaiting-gates", ReportedAt: fresh}, now, AttentionAwaitingGates},
		{"cleared is ended", ReportedAttentionDetail{State: "cleared", ReportedAt: fresh}, now, AttentionEnded},
		{"sealed is ended", ReportedAttentionDetail{State: "sealed", ReportedAt: fresh}, now, AttentionEnded},
		{"canceled is ended", ReportedAttentionDetail{State: "canceled", ReportedAt: fresh}, now, AttentionEnded},
		{"removed is ended", ReportedAttentionDetail{State: "removed", ReportedAt: fresh}, now, AttentionEnded},
		{"unresolved", ReportedAttentionDetail{State: "unresolved", ReportedAt: fresh}, now, AttentionUnresolved},
		{"unknown state is unresolved", ReportedAttentionDetail{State: "future", ReportedAt: fresh}, now, AttentionUnresolved},
		{"old live report is stale", ReportedAttentionDetail{State: "reported", ReportedAt: old}, now, AttentionStale},
		{"old awaiting report is stale", ReportedAttentionDetail{State: "awaiting-gates", ReportedAt: old}, now, AttentionStale},
		{"exactly seven days is not stale", ReportedAttentionDetail{State: "reported", ReportedAt: edge}, now, AttentionActive},
		{"zero now never stale", ReportedAttentionDetail{State: "reported", ReportedAt: old}, time.Time{}, AttentionActive},
		{"ended beats stale", ReportedAttentionDetail{State: "sealed", ReportedAt: old}, now, AttentionEnded},
		{"unresolved beats stale", ReportedAttentionDetail{State: "unresolved", ReportedAt: old}, now, AttentionUnresolved},
		{"local gone", ReportedAttentionDetail{State: "reported", Local: true, Gone: true, ReportedAt: fresh}, now, AttentionGone},
		{"gone beats stale", ReportedAttentionDetail{State: "awaiting-gates", Local: true, Gone: true, ReportedAt: old}, now, AttentionGone},
		{"ended beats gone", ReportedAttentionDetail{State: "cleared", Local: true, Gone: true, ReportedAt: fresh}, now, AttentionEnded},
		{"unresolved beats gone", ReportedAttentionDetail{State: "unresolved", Local: true, Gone: true, ReportedAt: fresh}, now, AttentionUnresolved},
		{"remote row is never gone", ReportedAttentionDetail{State: "reported", Gone: true, ReportedAt: fresh}, now, AttentionActive},
		{"here beats stale", ReportedAttentionDetail{State: "reported", Local: true, Here: true, ReportedAt: old}, now, AttentionHere},
		{"here beats ended", ReportedAttentionDetail{State: "cleared", Local: true, Here: true, ReportedAt: fresh}, now, AttentionHere},
		{"here beats gone", ReportedAttentionDetail{State: "reported", Local: true, Here: true, Gone: true, ReportedAt: fresh}, now, AttentionHere},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyAttention(tc.d, tc.now); got != tc.want {
				t.Fatalf("ClassifyAttention = %s, want %s", got, tc.want)
			}
		})
	}
}

func attentionRow(t *testing.T, c RepoCoordination, worktree string) ReportedAttentionDetail {
	t.Helper()
	for _, r := range c.ReportedAttention {
		if r.Worktree == worktree {
			return r
		}
	}
	t.Fatalf("no attention row for worktree %s in %+v", worktree, c.ReportedAttention)
	return ReportedAttentionDetail{}
}

func TestCoordinationForAwaitingGatesNamesPendingGates(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.declareGate("reviewed", ScaleMatter)
	matter := h.matter("gated", "Gated")
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: matter}})
	h.start(matter)
	h.finish(matter)
	c, err := h.CoordinationFor(h.ctx, h.Repo, CoordinationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := attentionRow(t, c, h.Worktree)
	want := []PendingGate{{Gate: "reviewed", Scale: ScaleMatter, Node: matter, Locator: "gated", Relationship: GateOwn}}
	if r.State != "awaiting-gates" || r.Class != AttentionAwaitingGates || !reflect.DeepEqual(r.PendingGates, want) {
		t.Fatalf("done unsealed row: %+v", r)
	}
	h.closeGate(matter, "reviewed", ScaleMatter)
	c, err = h.CoordinationFor(h.ctx, h.Repo, CoordinationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r = attentionRow(t, c, h.Worktree)
	if r.State != "sealed" || r.Class != AttentionEnded || len(r.PendingGates) != 0 {
		t.Fatalf("sealed row: %+v", r)
	}
}

func TestCoordinationForHereLocalGoneAndStale(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	h := newHarnessWithClock(t, func() time.Time { return t0 })
	matter := h.matter("live", "Live")
	other := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "other"})
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: matter}})
	h.with(Env{Repo: h.Repo, Clone: h.Clone, Worktree: other}).commit(Draft{Type: TypeCursorMoved, Subject: other, Payload: CursorMoved{Node: matter}})

	for _, tc := range []struct {
		name                string
		opts                CoordinationOptions
		wantMain, wantOther AttentionClass
		wantAge             *int64
	}{
		{"no caller context", CoordinationOptions{}, AttentionActive, AttentionActive, nil},
		{"caller in main", CoordinationOptions{Clone: h.Clone, Worktree: h.Worktree, Now: t0}, AttentionHere, AttentionActive, new(int64)},
		{"other gone", CoordinationOptions{Clone: h.Clone, Worktree: h.Worktree, Now: t0, Gone: map[string]bool{other: true, h.Worktree: true}}, AttentionHere, AttentionGone, new(int64)},
		{"seven days old", CoordinationOptions{Clone: h.Clone, Worktree: h.Worktree, Now: t0.Add(AttentionStaleAfter)}, AttentionHere, AttentionActive, ageOf(int64(AttentionStaleAfter / time.Second))},
		{"past seven days", CoordinationOptions{Clone: h.Clone, Worktree: h.Worktree, Now: t0.Add(AttentionStaleAfter + time.Second)}, AttentionHere, AttentionStale, ageOf(int64((AttentionStaleAfter + time.Second) / time.Second))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := h.CoordinationFor(h.ctx, h.Repo, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			mainRow, oth := attentionRow(t, c, h.Worktree), attentionRow(t, c, other)
			if mainRow.Class != tc.wantMain || oth.Class != tc.wantOther {
				t.Fatalf("classes = %s/%s, want %s/%s", mainRow.Class, oth.Class, tc.wantMain, tc.wantOther)
			}
			if !mainRow.Local || !oth.Local || oth.Here || mainRow.Here != (tc.wantMain == AttentionHere) {
				t.Fatalf("flags main=%+v other=%+v", mainRow, oth)
			}
			if !mainRow.ReportedAt.Equal(t0) || !oth.ReportedAt.Equal(t0) {
				t.Fatalf("reported_at = %s/%s, want %s", mainRow.ReportedAt, oth.ReportedAt, t0)
			}
			if !reflect.DeepEqual(oth.AgeSeconds, tc.wantAge) {
				t.Fatalf("age = %v, want %v", oth.AgeSeconds, tc.wantAge)
			}
		})
	}
	legacy, err := h.Coordination(h.ctx, h.Repo)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := h.CoordinationFor(h.ctx, h.Repo, CoordinationOptions{})
	if err != nil || !reflect.DeepEqual(legacy, plain) {
		t.Fatalf("Coordination != CoordinationFor(zero): %+v %+v %v", legacy, plain, err)
	}
}

func ageOf(v int64) *int64 { return &v }

func TestCoordinationForReceivedReportKeepsOriginalTimeAndIsRemote(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	a := newHarnessWithClock(t, func() time.Time { return t0 })
	matter := a.matter("remote", "Remote")
	a.commit(Draft{Type: TypeCursorMoved, Subject: a.Worktree, Payload: CursorMoved{Node: matter}})
	if err := a.EnableSharedStoreExperiment(a.ctx); err != nil {
		t.Fatal(err)
	}
	b := newHarnessWithClock(t, func() time.Time { return t0.Add(10 * 24 * time.Hour) })
	if err := b.EnableSharedStoreExperiment(b.ctx); err != nil {
		t.Fatal(err)
	}
	events, err := a.Events(a.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Type != TypeAttentionReported {
			continue
		}
		source, err := a.ExperimentExport(a.ctx, "reporter", ev.ID)
		if err != nil {
			t.Fatal(err)
		}
		if d, err := b.ExperimentImportBound(b.ctx, source, b.Repo); err != nil || d.Disposition != "integrated" {
			t.Fatalf("attention import %+v %v", d, err)
		}
	}
	c, err := b.CoordinationFor(b.ctx, b.Repo, CoordinationOptions{Clone: a.Clone, Worktree: a.Worktree, Now: t0.Add(10 * 24 * time.Hour), Gone: map[string]bool{a.Worktree: true}})
	if err != nil || len(c.ReportedAttention) != 1 {
		t.Fatalf("received attention: %+v %v", c, err)
	}
	r := c.ReportedAttention[0]
	if !r.ReportedAt.Equal(t0) {
		t.Fatalf("reported_at = %s, want original %s", r.ReportedAt, t0)
	}
	if r.Local || r.Here || r.Gone {
		t.Fatalf("remote row flags: %+v", r)
	}
	// The node is not known on b, so unresolved wins over stale.
	if r.State != "unresolved" || r.Class != AttentionUnresolved {
		t.Fatalf("remote row: %+v", r)
	}
}

func TestReportedAttentionDetailJSONIsAdditive(t *testing.T) {
	t.Parallel()

	age := int64(5)
	raw, err := json.Marshal(ReportedAttentionDetail{State: "awaiting-gates", People: []ClaimPerson{}, AgeSeconds: &age, Class: AttentionAwaitingGates, PendingGates: []PendingGate{{Gate: "g"}}})
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err = json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"location", "clone", "worktree", "name", "revision", "state", "people", "reported_at", "age_seconds", "local", "here", "gone", "class", "pending_gates"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("JSON lacks %q: %s", k, raw)
		}
	}
	raw, _ = json.Marshal(PendingGate{Gate: "g", Scale: ScaleStep, Node: "n", Locator: "l", Relationship: GateEnclosing})
	if string(raw) != `{"gate":"g","scale":"step","node":"n","locator":"l","relationship":"enclosing"}` {
		t.Errorf("pending gate JSON = %s", raw)
	}
}
