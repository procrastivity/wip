package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func wantClaims(t *testing.T, s *Store, matter string, want ...string) {
	t.Helper()
	got, err := s.Ownership(context.Background(), matter)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	if len(ids) != len(want) {
		t.Fatalf("claims = %v, want %v", ids, want)
	}
	for i := range ids {
		if ids[i] != want[i] {
			t.Fatalf("claims = %v, want %v", ids, want)
		}
	}
}

func TestOwnershipDispatchAtomicityAndStaleClose(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	matter := h.matter("ownership", "unchanged lifecycle")
	d, err := h.StartMatterDispatch(h.ctx, h.req(), matter, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Run != "" || d.Matter != matter || d.Claim == "" {
		t.Fatalf("interactive dispatch: %+v", d)
	}
	n, _ := h.Node(h.ctx, matter)
	if n.Lifecycle != Planned {
		t.Fatal("dispatch changed lifecycle")
	}
	if _, ok, err := h.OpenDispatch(h.ctx, h.Worktree); err != nil || ok {
		t.Fatalf("Matter dispatch became neutral render bracket: %v %v", ok, err)
	}
	// Even an explicitly requested takeover rolls back if local execution is
	// contended. The wrong implementation leaves a replacement claim behind.
	if _, err = h.StartMatterDispatch(h.ctx, h.req(), matter, "", []string{d.Claim}); err == nil || !strings.Contains(err.Error(), "contention") {
		t.Fatalf("contended start: %v", err)
	}
	wantClaims(t, h.Store, matter, d.Claim)
	if _, err = h.CloseMatterDispatch(h.ctx, h.req(), d.ID, false); err != nil {
		t.Fatal(err)
	}
	wantClaims(t, h.Store, matter, d.Claim)
	d2, err := h.StartMatterDispatch(h.ctx, h.req(), matter, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if d2.Claim != d.Claim {
		t.Fatal("same-store start did not reuse claim")
	}
	successor, err := h.TakeOwnership(h.ctx, h.req(), matter, []string{d.Claim})
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.MatterCoordination(h.ctx, matter)
	if err != nil || len(v.DispatchWarnings) != 1 {
		t.Fatalf("continuing dispatch warning: %+v %v", v, err)
	}
	if _, err = h.CloseMatterDispatch(h.ctx, h.req(), d2.ID, true); err != nil {
		t.Fatal(err)
	}
	wantClaims(t, h.Store, matter, successor)
	if err = h.ReleaseOwnership(h.ctx, h.req(), d.Claim); err != nil {
		t.Fatal(err)
	}
	wantClaims(t, h.Store, matter, successor)
	if err = h.Rebuild(h.ctx); err != nil {
		t.Fatal(err)
	}
	wantClaims(t, h.Store, matter, successor)
	if err = h.ReleaseOwnership(h.ctx, h.req(), successor); err != nil {
		t.Fatal(err)
	}
	wantClaims(t, h.Store, matter)
}

func TestOwnershipStoreRaceAndLocationContinuity(t *testing.T) {
	// Not parallel: two handles race BEGIN IMMEDIATE on one file and must finish inside busy_timeout.
	h := newHarness(t)
	l, err := h.Location(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Open(h.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	l2, _ := second.Location(h.ctx)
	if l != l2 {
		t.Fatal("same store has different locations")
	}
	matter := h.matter("race", "one dispatch")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, s := range []*Store{h.Store, second} {
		wg.Add(1)
		go func(s *Store) {
			defer wg.Done()
			_, err := s.StartMatterDispatch(h.ctx, h.req(), matter, "", nil)
			errs <- err
		}(s)
	}
	wg.Wait()
	close(errs)
	wins := 0
	for err := range errs {
		if err == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("race successes = %d", wins)
	}
	claims, _ := h.Ownership(h.ctx, matter)
	if len(claims) != 1 {
		t.Fatal("race leaked claims")
	}
	renamed, err := h.RenameLocation(h.ctx, "duplicate label allowed")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.ID != l.ID || renamed.Revision != l.Revision+1 {
		t.Fatal("rename changed identity")
	}
	if err = h.Rebuild(h.ctx); err != nil {
		t.Fatal(err)
	}
	again, err := h.reopen(register, latestVersion(register))
	if err != nil {
		t.Fatal(err)
	}
	retained, _ := again.Location(h.ctx)
	if retained != renamed {
		t.Fatal("rebuild/reopen changed location")
	}
	// A real fresh build, not a template copy: this checks that schema v17
	// mints a new location_id, not that openTemplateCopy re-mints one.
	fresh := newHarnessAt(t, filepath.Join(t.TempDir(), "wip.db"), register, latestVersion(register))
	fl, _ := fresh.Location(h.ctx)
	if fl.ID == l.ID {
		t.Fatal("fresh store reused identity")
	}
}

func TestOwnershipMigrationPreservesHistoryAndRefusesDowngrade(t *testing.T) {
	t.Parallel()

	h := newHarnessAt(t, filepath.Join(t.TempDir(), "wip.db"), register[:16], 16)
	matter := h.matter("old", "retained")
	before, err := h.EventsOfSubject(h.ctx, matter)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := h.reopen(register, 17)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := migrated.EventsOfSubject(h.ctx, matter)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("migration rewrote history")
	}
	if _, err = migrated.reopen(register[:16], 16); err == nil {
		t.Fatal("old binary accepted new store")
	}
}

func TestOwnershipDeliveryPermutations(t *testing.T) {
	t.Parallel()

	a := newHarness(t)
	matter := a.matter("shared", "shared")
	if err := a.EnableSharedStoreExperiment(a.ctx); err != nil {
		t.Fatal(err)
	}
	x, err := a.TakeOwnership(a.ctx, a.req(), matter, nil)
	if err != nil {
		t.Fatal(err)
	}
	y, err := a.TakeOwnership(a.ctx, a.req(), matter, []string{x})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.ReleaseOwnership(a.ctx, a.req(), x); err != nil {
		t.Fatal(err)
	}
	// A late unseen claim must survive the resolution; a concurrent resolution
	// of x must also survive. Deliberately asymmetric causal sets distinguish
	// observed-claim semantics from last-write-wins or supersede-everything.
	l, _ := a.Location(a.ctx)
	l.ID = "another-location"
	z := a.NewID()
	r := a.NewID()
	a.commit(Draft{Type: TypeOwnershipRecorded, Subject: z, Payload: OwnershipFact{Matter: matter, Location: l, Claim: true}})
	a.commit(Draft{Type: TypeOwnershipRecorded, Subject: r, Payload: OwnershipFact{Matter: matter, Location: l, Claim: true, Targets: []string{x}}})
	history, err := a.Events(a.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sources []ExperimentSource
	for _, ev := range history {
		if ev.Type == TypeOwnershipRecorded {
			s, err := a.ExperimentExport(a.ctx, "author", ev.ID)
			if err != nil {
				t.Fatal(err)
			}
			sources = append(sources, s)
		}
	}
	orders := [][]int{{0, 1, 2, 3, 4}, {4, 3, 2, 1, 0}, {2, 1, 4, 0, 3}, {1, 0, 3, 4, 2}}
	for _, order := range orders {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			b := newHarness(t)
			if err := b.EnableSharedStoreExperiment(b.ctx); err != nil {
				t.Fatal(err)
			}
			for _, i := range order {
				for retry := 0; retry < 2; retry++ {
					d, err := b.ExperimentImportBound(b.ctx, sources[i], b.Repo)
					if err != nil || d.Disposition != "integrated" {
						t.Fatalf("import %d: %+v %v", i, d, err)
					}
				}
			}
			claims, err := b.Ownership(b.ctx, matter)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, c := range claims {
				got[c.ID] = true
			}
			if len(got) != 3 || !got[y] || !got[z] || !got[r] {
				t.Fatalf("claims %v", got)
			}
			if err = b.Rebuild(b.ctx); err != nil {
				t.Fatal(err)
			}
			rebuilt, _ := b.Ownership(b.ctx, matter)
			if !reflect.DeepEqual(claims, rebuilt) {
				t.Fatal("rebuild changed claim set")
			}
		})
	}
}

func TestOwnershipAttentionMoveClearAndReverseDelivery(t *testing.T) {
	t.Parallel()

	a := newHarness(t)
	first := a.matter("first", "first")
	second := a.matter("second", "second")
	other := a.attachWorktree(a.Repo, WorktreeAttached{Clone: a.Clone, Name: "other"})
	a.commit(Draft{Type: TypeCursorMoved, Subject: a.Worktree, Payload: CursorMoved{Node: first}})
	a.with(Env{Repo: a.Repo, Clone: a.Clone, Worktree: other}).commit(Draft{Type: TypeCursorMoved, Subject: other, Payload: CursorMoved{Node: second}})
	a.commit(Draft{Type: TypeCursorMoved, Subject: a.Worktree, Payload: CursorMoved{Node: second, Previous: first}})
	a.commit(Draft{Type: TypeCursorMoved, Subject: a.Worktree, Payload: CursorMoved{Previous: second}})
	wantClaims(t, a.Store, first)
	wantClaims(t, a.Store, second)
	reports, err := a.ReportedAttention(a.ctx, a.Repo)
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports %+v %v", reports, err)
	}
	for _, r := range reports {
		if r.Worktree == a.Worktree && (r.Node != "" || r.Revision != 3) {
			t.Fatal("cursor clear lost")
		}
		if r.Worktree == other && r.Node != second {
			t.Fatal("clear changed another reporter")
		}
	}
	if err = a.EnableSharedStoreExperiment(a.ctx); err != nil {
		t.Fatal(err)
	}
	events, _ := a.Events(a.ctx)
	b := newHarness(t)
	if err = b.EnableSharedStoreExperiment(b.ctx); err != nil {
		t.Fatal(err)
	}
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Type != TypeAttentionReported {
			continue
		}
		source, err := a.ExperimentExport(a.ctx, "reporter", ev.ID)
		if err != nil {
			t.Fatal(err)
		}
		d, err := b.ExperimentImportBound(b.ctx, source, b.Repo)
		if err != nil || d.Disposition != "integrated" {
			t.Fatalf("attention import %+v %v", d, err)
		}
	}
	received, err := b.ReportedAttention(b.ctx, b.Repo)
	if err != nil || !reflect.DeepEqual(reports, received) {
		t.Fatalf("reverse delivery resurrected report: %+v %v", received, err)
	}
	if err = b.Rebuild(b.ctx); err != nil {
		t.Fatal(err)
	}
	received, _ = b.ReportedAttention(b.ctx, b.Repo)
	if !reflect.DeepEqual(reports, received) {
		t.Fatal("rebuild resurrected report")
	}
}

func TestOwnershipRetainedAfterLifecycleAndReaping(t *testing.T) {
	t.Parallel()

	for _, ending := range []string{"canceled", "sealed", "reaped", "removed"} {
		t.Run(ending, func(t *testing.T) {
			h := newHarness(t)
			matter := h.matter("retained", "retained")
			d, err := h.StartMatterDispatch(h.ctx, h.req(), matter, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			target := matter
			if ending == "removed" {
				target = h.step(matter, "removed-step", "Removed")
			}
			h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: target}})
			h.start(matter)
			switch ending {
			case "canceled":
				h.cancel(matter)
			case "sealed":
				h.finish(matter)
			case "reaped":
				h.commit(Draft{Type: TypeDispatchClosed, Subject: d.ID, Payload: DispatchClosed{Reason: CloseReaped}})
			case "removed":
				h.remove(target, "descoped")
			}
			wantClaims(t, h.Store, matter, d.Claim)
			v, err := h.Coordination(h.ctx, h.Repo)
			if err != nil || len(v.ReportedAttention) != 1 {
				t.Fatalf("attention: %+v %v", v, err)
			}
			want := ending
			if ending == "reaped" {
				want = "reported"
			}
			if v.ReportedAttention[0].State != want {
				t.Fatalf("attention state = %s, want %s", v.ReportedAttention[0].State, want)
			}
			if err = h.Rebuild(h.ctx); err != nil {
				t.Fatal(err)
			}
			wantClaims(t, h.Store, matter, d.Claim)
		})
	}
}

func TestOwnershipConcurrentFreshInitialization(t *testing.T) {
	// Not parallel: two concurrent opens of one file must finish inside busy_timeout, which CPU contention from parallel tests can exceed.
	path := filepath.Join(t.TempDir(), "fresh.db")
	var wg sync.WaitGroup
	locations := make(chan string, 2)
	errors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Open(path)
			if err != nil {
				errors <- err
				return
			}
			defer func() { _ = s.Close() }()
			l, err := s.Location(context.Background())
			if err != nil {
				errors <- err
				return
			}
			locations <- l.ID
		}()
	}
	wg.Wait()
	close(errors)
	close(locations)
	for err := range errors {
		t.Fatal(err)
	}
	var first string
	for id := range locations {
		if first != "" && id != first {
			t.Fatal("initializers created different locations")
		}
		first = id
	}
	if first == "" {
		t.Fatal("no location")
	}
}

func TestOwnershipRepoIsolationAndCurrentLabels(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	matter := h.matter("private", "private")
	claim, err := h.TakeOwnership(h.ctx, h.req(), matter, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.commit(Draft{Type: TypeCursorMoved, Subject: h.Worktree, Payload: CursorMoved{Node: matter}})
	if _, err = h.RenameLocation(h.ctx, "renamed reporter"); err != nil {
		t.Fatal(err)
	}
	reports, err := h.ReportedAttention(h.ctx, h.Repo)
	if err != nil || len(reports) != 1 || reports[0].Location.Label != "renamed reporter" {
		t.Fatalf("stale label: %+v %v", reports, err)
	}
	other := h.attachRepo(RepoAttached{Label: "other account"})
	l, _ := h.Location(h.ctx)
	foreign := h.with(Env{Repo: other})
	foreign.commit(Draft{Type: TypeOwnershipRecorded, Subject: h.NewID(), Payload: OwnershipFact{Matter: matter, Location: l, Targets: []string{claim}}})
	foreign.commit(Draft{Type: TypeOwnershipRecorded, Subject: h.NewID(), Payload: OwnershipFact{Matter: matter, Location: l, Claim: true}})
	wantClaims(t, h.Store, matter, claim)
	v, err := h.Coordination(h.ctx, other)
	if err != nil || len(v.Matters) != 0 {
		t.Fatalf("cross-Repo ownership leaked: %+v %v", v, err)
	}
}
