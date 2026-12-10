package writesurface

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/wiperr"
)

// newMissedExemptionsFixture declares each gate at Matter scale while the
// fixture's Matter is still Planned, then finishes the Matter: the Done Matter
// carries every gate open and none exempt — the shape a pre-v8 declaration
// over an already-Done Matter left behind.
func newMissedExemptionsFixture(t *testing.T, title string, gates ...string) batchFixture {
	t.Helper()
	f := newBatchFixture(t, title)
	ctx := context.Background()
	for _, gate := range gates {
		if err := DeclareGate(ctx, f.s, f.env.Repo, gate, store.ScaleMatter); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Start(ctx, f.s, store.ActorHuman, f.env.Repo, title); err != nil {
		t.Fatal(err)
	}
	if _, err := FinishWithEnv(ctx, f.s, store.ActorHuman, f.env, title); err != nil {
		t.Fatal(err)
	}
	return f
}

// wantRepairSetCode is wantRepairCode for a set: the repair fails with want
// and appends no event.
func wantRepairSetCode(t *testing.T, f batchFixture, gates []string, locator, want string) *wiperr.Error {
	t.Helper()
	before := lenEvents(t, f.s)
	_, err := RepairGateExemptions(context.Background(), f.s, f.env.Repo, gates, locator)
	var structured *wiperr.Error
	if !errors.As(err, &structured) || structured.Code != want {
		t.Fatalf("repair %v error = %v, want %s", gates, err, want)
	}
	if got := lenEvents(t, f.s); got != before {
		t.Fatalf("refused repair %v changed event count from %d to %d", gates, before, got)
	}
	return structured
}

// repairedGates returns the gates named by subject's gate.exemption-repaired
// events, in log order.
func repairedGates(t *testing.T, s *store.Store, subject string) []string {
	t.Helper()
	events, err := s.EventsOfSubject(context.Background(), subject)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range events {
		if ev.Type != store.TypeGateExemptionRepaired {
			continue
		}
		var p store.GateExemptionRepaired
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p.Gate)
	}
	return out
}

// wantExemptions asserts whether each gate is exempt on node.
func wantExemptions(t *testing.T, s *store.Store, repo, node string, want bool, gates ...string) {
	t.Helper()
	for _, gate := range gates {
		exempt, err := s.GateExempt(context.Background(), repo, node, gate)
		if err != nil || exempt != want {
			t.Fatalf("%s exemption on %s = %v, err=%v, want %v", gate, node, exempt, err, want)
		}
	}
}

func TestRepairGateExemptionsBreaksTheMutualPrerequisiteDeadlock(t *testing.T) {
	f := newMissedExemptionsFixture(t, "deadlocked", "reviewed-local", "verified")
	ctx := context.Background()

	// Each single-gate repair names the other gate as open: the deadlock.
	wantRepairCode(t, f, "reviewed-local", "deadlocked", "refusal.gate-repair-prerequisite")
	wantRepairCode(t, f, "verified", "deadlocked", "refusal.gate-repair-prerequisite")

	before := lenEvents(t, f.s)
	n, err := RepairGateExemptions(ctx, f.s, f.env.Repo, []string{"reviewed-local", "verified"}, "deadlocked")
	if err != nil {
		t.Fatal(err)
	}
	if n.ID != f.matter {
		t.Fatalf("repaired node = %s, want %s", n.ID, f.matter)
	}
	if got := lenEvents(t, f.s); got != before+2 {
		t.Fatalf("event count = %d, want %d", got, before+2)
	}
	events, err := f.s.EventsOfSubject(ctx, f.matter)
	if err != nil {
		t.Fatal(err)
	}
	first, second := events[len(events)-2], events[len(events)-1]
	if first.Type != store.TypeGateExemptionRepaired || second.Type != store.TypeGateExemptionRepaired {
		t.Fatalf("last events are %s and %s, want two %s", first.Type, second.Type, store.TypeGateExemptionRepaired)
	}
	// One command, not two.
	if first.Correlation != first.ID || second.Correlation != first.ID {
		t.Fatalf("correlations %s and %s, want both rooted at %s", first.Correlation, second.Correlation, first.ID)
	}
	if got := repairedGates(t, f.s, f.matter); !slices.Equal(got, []string{"reviewed-local", "verified"}) {
		t.Fatalf("repaired gates = %v", got)
	}
	node, err := f.s.Node(ctx, f.matter)
	if err != nil {
		t.Fatal(err)
	}
	completion, err := f.s.NodeCompletion(ctx, node)
	if err != nil {
		t.Fatal(err)
	}
	if !completion.Sealed || len(completion.Pending) != 0 {
		t.Fatalf("completion = %+v, want sealed with nothing pending", completion)
	}
	wantExemptions(t, f.s, f.env.Repo, f.matter, true, "reviewed-local", "verified")

	if err := f.s.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	wantExemptions(t, f.s, f.env.Repo, f.matter, true, "reviewed-local", "verified")

	path := f.s.Path()
	if err := f.s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	wantExemptions(t, reopened, f.env.Repo, f.matter, true, "reviewed-local", "verified")
	if got := lenEvents(t, reopened); got != before+2 {
		t.Fatalf("reopened event count = %d, want %d", got, before+2)
	}
}

func TestRepairGateExemptionsRepeatAppendsNothing(t *testing.T) {
	f := newMissedExemptionsFixture(t, "repeat-repair", "reviewed-local", "verified")
	ctx := context.Background()
	if _, err := RepairGateExemptions(ctx, f.s, f.env.Repo, []string{"reviewed-local", "verified"}, "repeat-repair"); err != nil {
		t.Fatal(err)
	}
	before := lenEvents(t, f.s)

	n, err := RepairGateExemptions(ctx, f.s, f.env.Repo, []string{"reviewed-local", "verified"}, "repeat-repair")
	if err != nil {
		t.Fatal(err)
	}
	if n.ID != f.matter {
		t.Fatalf("repeat repair node = %s, want %s", n.ID, f.matter)
	}
	if _, err := RepairGateExemptions(ctx, f.s, f.env.Repo, []string{"verified", "reviewed-local"}, "repeat-repair"); err != nil {
		t.Fatal(err)
	}
	n, err = RepairGateExemption(ctx, f.s, f.env.Repo, "verified", "repeat-repair")
	if err != nil {
		t.Fatal(err)
	}
	if n.ID != f.matter {
		t.Fatalf("single repeat repair node = %s, want %s", n.ID, f.matter)
	}
	if got := lenEvents(t, f.s); got != before {
		t.Fatalf("repeat repairs changed event count from %d to %d", before, got)
	}
}

func TestRepairGateExemptionsStillRefusesAnOpenGateOutsideTheSet(t *testing.T) {
	t.Run("own gate outside the set", func(t *testing.T) {
		f := newMissedExemptionsFixture(t, "three-open", "reviewed-local", "verified", "ci-green")
		refusal := wantRepairSetCode(t, f, []string{"reviewed-local", "verified"}, "three-open", "refusal.gate-repair-prerequisite")
		if !strings.Contains(refusal.Message, "ci-green is open on three-open") {
			t.Fatalf("message = %q, want it to name ci-green open on three-open", refusal.Message)
		}
		if !strings.Contains(refusal.Message, "before reviewed-local, verified became operative") {
			t.Fatalf("message = %q, want it to name both gates in the set", refusal.Message)
		}
		wantExemptions(t, f.s, f.env.Repo, f.matter, false, "reviewed-local", "verified", "ci-green")

		before := lenEvents(t, f.s)
		if _, err := RepairGateExemptions(context.Background(), f.s, f.env.Repo, []string{"reviewed-local", "verified", "ci-green"}, "three-open"); err != nil {
			t.Fatal(err)
		}
		if got := lenEvents(t, f.s); got != before+3 {
			t.Fatalf("event count = %d, want %d", got, before+3)
		}
	})

	t.Run("enclosing gate open on the parent", func(t *testing.T) {
		f := newBatchFixture(t, "enclosing-open")
		ctx := context.Background()
		for _, d := range []struct {
			gate  string
			scale store.Scale
		}{
			{"step-check", store.ScaleStep},
			{"step-verified", store.ScaleStep},
			{"matter-review", store.ScaleMatter},
		} {
			if err := DeclareGate(ctx, f.s, f.env.Repo, d.gate, d.scale); err != nil {
				t.Fatal(err)
			}
		}
		step, err := CreateStep(ctx, f.s, store.ActorHuman, f.env.Repo, "enclosing-open", "Step")
		if err != nil {
			t.Fatal(err)
		}
		path := "enclosing-open/" + step.Locator
		if _, err := Start(ctx, f.s, store.ActorHuman, f.env.Repo, path); err != nil {
			t.Fatal(err)
		}
		if _, err := Finish(ctx, f.s, store.ActorHuman, f.env.Repo, path); err != nil {
			t.Fatal(err)
		}
		refusal := wantRepairSetCode(t, f, []string{"step-check", "step-verified"}, path, "refusal.gate-repair-prerequisite")
		if !strings.Contains(refusal.Message, "matter-review is open on enclosing-open") {
			t.Fatalf("message = %q, want it to name matter-review open on enclosing-open", refusal.Message)
		}
		wantExemptions(t, f.s, f.env.Repo, step.ID, false, "step-check", "step-verified")
	})
}

func TestRepairGateExemptionsRefusesASatisfiedGateInTheSet(t *testing.T) {
	f := newMissedExemptionsFixture(t, "half-closed", "reviewed-local", "verified")
	if _, err := CloseGateWithEnv(context.Background(), f.s, store.ActorHuman, f.env, "reviewed-local", "half-closed"); err != nil {
		t.Fatal(err)
	}
	// The satisfied gate is second on purpose: the refusal still lands and
	// nothing for verified is written.
	_ = wantRepairSetCode(t, f, []string{"verified", "reviewed-local"}, "half-closed", "refusal.gate-already-satisfied")
	wantExemptions(t, f.s, f.env.Repo, f.matter, false, "verified")
}

func TestRepairGateExemptionsCollapsesDuplicateGateNames(t *testing.T) {
	f := newMissedExemptionsFixture(t, "duplicates", "reviewed-local", "verified")
	before := lenEvents(t, f.s)
	if _, err := RepairGateExemptions(context.Background(), f.s, f.env.Repo, []string{"verified", "reviewed-local", "verified"}, "duplicates"); err != nil {
		t.Fatal(err)
	}
	if got := lenEvents(t, f.s); got != before+2 {
		t.Fatalf("event count = %d, want %d", got, before+2)
	}
	if got := repairedGates(t, f.s, f.matter); !slices.Equal(got, []string{"verified", "reviewed-local"}) {
		t.Fatalf("repaired gates = %v", got)
	}
}

func TestRepairGateExemptionsRefusesAnUndeclaredGateWithoutEvents(t *testing.T) {
	f := newMissedExemptionsFixture(t, "undeclared", "reviewed-local", "verified")
	_ = wantRepairSetCode(t, f, []string{"reviewed-local", "verified", "no-such-gate"}, "undeclared", "validation.gate-not-declared")
	wantExemptions(t, f.s, f.env.Repo, f.matter, false, "reviewed-local", "verified")
	_ = wantRepairSetCode(t, f, nil, "undeclared", "validation.missing-gate-name")
}
