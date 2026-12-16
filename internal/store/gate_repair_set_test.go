package store

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
)

func TestRepairGateExemptionsCommitsOneEventPerGateInOneCommand(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	for _, gate := range []string{"reviewed-local", "verified"} {
		h.declareGate(gate, ScaleMatter)
	}
	m := h.matter("missed", "Missed two exemptions")
	h.start(m)
	h.finish(m)

	before := len(h.eventsOf(m))
	if err := h.RepairGateExemptions(h.ctx, h.Repo, m, []string{"reviewed-local", "verified"}); err != nil {
		t.Fatal(err)
	}
	events := h.eventsOf(m)
	if len(events) != before+2 {
		t.Fatalf("repairing two gates appended %d events, want two", len(events)-before)
	}
	added := events[before:]
	var gates []string
	for _, ev := range added {
		if ev.Type != TypeGateExemptionRepaired {
			t.Fatalf("appended %s, want %s", ev.Type, TypeGateExemptionRepaired)
		}
		if ev.Correlation != added[0].ID {
			t.Fatalf("event %s correlates to %s, want one command rooted at %s", ev.ID, ev.Correlation, added[0].ID)
		}
		var p GateExemptionRepaired
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		gates = append(gates, p.Gate)
	}
	if !slices.Equal(gates, []string{"reviewed-local", "verified"}) {
		t.Fatalf("repaired gates = %v", gates)
	}
	for _, gate := range []string{"reviewed-local", "verified"} {
		exempt, err := h.GateExempt(h.ctx, h.Repo, m, gate)
		if err != nil || !exempt {
			t.Fatalf("%s exemption = %v, err=%v", gate, exempt, err)
		}
	}

	// An empty set is no command at all.
	all := len(h.eventsOf(m))
	if err := h.RepairGateExemptions(h.ctx, h.Repo, m, nil); err != nil {
		t.Fatal(err)
	}
	if got := len(h.eventsOf(m)); got != all {
		t.Fatalf("an empty repair changed %s's history from %d to %d events", m, all, got)
	}
}

func TestRepairGateExemptionsWritesEveryRowBeforeV13(t *testing.T) {
	t.Parallel()

	h := newHarnessAt(t, filepath.Join(t.TempDir(), "wip.db"), preV13Register(), 12)
	for _, gate := range []string{"reviewed-local", "verified"} {
		if err := h.DeclareGate(h.ctx, h.Repo, gate, ScaleMatter); err != nil {
			t.Fatalf("legacy DeclareGate: %v", err)
		}
	}
	m := h.matter("missed", "Missed two exemptions")
	h.start(m)
	h.finish(m)

	before := len(h.eventsOf(m))
	if err := h.RepairGateExemptions(h.ctx, h.Repo, m, []string{"reviewed-local", "verified"}); err != nil {
		t.Fatalf("legacy RepairGateExemptions: %v", err)
	}
	h.wantRowCount("after the legacy repair", "gate_exemptions", "node=?", []any{m}, 2)
	if got := len(h.eventsOf(m)); got != before {
		t.Fatalf("the pre-v13 repair appended %d events, want none", got-before)
	}
}
