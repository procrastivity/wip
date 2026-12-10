package status

// Coverage for attention attached to in-progress work (attention-view
// step-04). Like coordination_test.go, every case builds classified rows
// directly; the node tree is a fixed parent map.

import (
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

// tree is the fixture's parent map: three in-progress Matters, and a Stage
// and Step under m-step.
var tree = map[string]string{
	"m-here": "", "m-remote": "", "m-step": "", "m-nobody": "", "m-planned": "",
	"st-1": "m-step", "sp-1": "st-1",
}

func chainOf(id string) []string {
	var out []string
	for cur := id; cur != ""; cur = tree[cur] {
		if _, ok := tree[cur]; !ok {
			return out
		}
		out = append(out, cur)
	}
	return out
}

func node(id string, kind store.Scale) store.Node {
	return store.Node{ID: id, Kind: kind, Parent: tree[id], Lifecycle: store.InProgress}
}

// inProgressFixture lists every in-progress node; m-planned is not one.
func inProgressFixture() []store.Node {
	return []store.Node{
		node("m-here", store.ScaleMatter), node("m-remote", store.ScaleMatter),
		node("m-step", store.ScaleMatter), node("m-nobody", store.ScaleMatter),
		node("st-1", store.ScaleStage), node("sp-1", store.ScaleStep),
	}
}

func on(r attentionRow, nodeID string) attentionRow {
	r.Node = nodeID
	return r
}

// attendingFixture: here on m-here, a remote worktree on m-remote, a local
// worktree on m-step's Step, and every non-attending class on m-nobody.
func attendingFixture() repoAttention {
	return attention(mainHere, "m-here",
		on(row("main", true, store.AttentionHere, "reported", "m-here", 60), "m-here"),
		on(row("feature-x", false, store.AttentionActive, "reported", "m-remote", 3*3600), "m-remote"),
		on(row("widget-step", true, store.AttentionActive, "reported", "m-step · step-01", 600), "sp-1"),
		on(row("old-laptop", false, store.AttentionStale, "reported", "m-nobody", 9*86400), "m-nobody"),
		on(gone(row("deleted", true, store.AttentionGone, "reported", "m-nobody", 3600)), "m-nobody"),
		on(row("finished", false, store.AttentionEnded, "sealed", "m-nobody", 3600), "m-nobody"),
		on(row("ghost", false, store.AttentionUnresolved, "unresolved", "01JUNKNOWN", 3600), "01JUNKNOWN"),
		on(row("planner", true, store.AttentionActive, "reported", "m-planned", 60), "m-planned"),
	)
}

func attached(a repoAttention) repoAttention {
	return attachAttending(a, inProgressFixture(), nil, localLoc, "", chainOf)
}

func suffix(a repoAttention, id string) string {
	return withAttending([]string{id}, []store.Node{node(id, store.ScaleMatter)}, a)[0]
}

func TestAttachAttendingAnnotatesTopInProgressNodes(t *testing.T) {
	a := attached(attendingFixture())
	for id, want := range map[string]string{
		"m-here":   "m-here · main (here)",
		"m-remote": "m-remote · feature-x @ BSIMENSEN1 (3h ago)",
		"m-step":   "m-step · widget-step",
		"m-nobody": "m-nobody · nobody attending",
		// Stage and Step rows are not annotated: their Matter's line answers.
		"st-1": "st-1",
		"sp-1": "sp-1",
		// Not in progress: never annotated.
		"m-planned": "m-planned",
	} {
		if got := suffix(a, id); got != want {
			t.Errorf("line of %s = %q, want %q", id, got, want)
		}
	}
	// JSON carries every in-progress node; the cursor on the Step attends
	// the Step, its Stage and its Matter.
	for _, id := range []string{"sp-1", "st-1", "m-step"} {
		if l := a.Attending[id]; len(l) != 1 || l[0].Name != "widget-step" || l[0].Class != store.AttentionActive {
			t.Errorf("Attending[%s] = %+v, want widget-step", id, l)
		}
	}
	if l, ok := a.Attending["m-nobody"]; !ok || l == nil || len(l) != 0 {
		t.Errorf("Attending[m-nobody] = %#v, want an empty list", l)
	}
	if _, ok := a.Attending["m-planned"]; ok {
		t.Error("a node that is not in progress has an Attending entry")
	}
}

func TestAttachAttendingMarksRowsAndDigestSkipsThem(t *testing.T) {
	a := attached(attendingFixture())
	for _, r := range a.Rows {
		want := r.Name == "main" || r.Name == "feature-x" || r.Name == "widget-step"
		if r.Attached != want {
			t.Errorf("row %s Attached = %v, want %v", r.Name, r.Attached, want)
		}
	}
	lines, hidden := coordinationLines(a, false)
	// planner attends planned work, so the rows block still lists it.
	assertLines(t, lines, []string{
		"  Here: main → m-here",
		"  Reported attention (not live activity):",
		"    planner → m-planned · 1m ago",
		"  warning: deleted: worktree deleted with unfinished work (m-nobody) — wip plumbing clone prune",
	})
	if want := "3 hidden attention reports (1 ended, 1 stale, 1 unresolved)"; hidden != want {
		t.Fatalf("hidden = %q, want %q", hidden, want)
	}
	// --full stays worktree-centric: every row, attached or not.
	full, _ := coordinationLines(a, true)
	if n := len(full); n != 2+len(a.Rows)+1 {
		t.Fatalf("--full lines = %d:\n%s", n, strings.Join(full, "\n"))
	}
}

func TestAttachAttendingHereRowOnFinishedWorkDoesNotAttend(t *testing.T) {
	for _, state := range []string{"cleared", "sealed", "canceled", "removed"} {
		a := attached(attention(mainHere, "m-here", on(row("main", true, store.AttentionHere, state, "m-here", 60), "m-here")))
		if got := suffix(a, "m-here"); got != "m-here · nobody attending" {
			t.Errorf("here row %s: %q", state, got)
		}
	}
	a := attached(attention(mainHere, "m-here", on(row("main", true, store.AttentionHere, "awaiting-gates", "m-step · step-01", 60), "sp-1")))
	if got := suffix(a, "m-step"); got != "m-step · main (here)" {
		t.Errorf("here row awaiting gates on a Step: %q", got)
	}
}

func TestAttachAttendingCapsAttenders(t *testing.T) {
	var rows []attentionRow
	for _, name := range []string{"e", "d", "c", "b", "a"} {
		rows = append(rows, on(row("wt-"+name, true, store.AttentionActive, "reported", "m-step", 60), "m-step"))
	}
	rows = append(rows, on(row("far", false, store.AttentionAwaitingGates, "awaiting-gates", "m-step", 86400), "sp-1"))
	a := attached(attention(mainHere, "", rows...))
	if got, want := suffix(a, "m-step"), "m-step · wt-a, wt-b, wt-c, +3 more"; got != want {
		t.Fatalf("capped line = %q, want %q", got, want)
	}
	if len(a.Attending["m-step"]) != 6 {
		t.Fatalf("Attending[m-step] = %d, want all 6", len(a.Attending["m-step"]))
	}
}

func TestAttachAttendingDispatches(t *testing.T) {
	dispatches := []store.OpenMatterDispatch{
		// Same worktree as widget-step's row: one attender, both sources.
		{ID: "d-1", Clone: "clone-a", Worktree: "wt-widget-step", Name: "widget-step", Matter: "m-step"},
		// Only a dispatch.
		{ID: "d-2", Clone: "clone-a", Worktree: "wt-runner", Name: "runner", Matter: "m-nobody"},
		// The main worktree is here.
		{ID: "d-3", Clone: "clone-a", Worktree: "wt-main", Name: "", Matter: "m-remote"},
	}
	a := attachAttending(attendingFixture(), inProgressFixture(), dispatches, localLoc, "", chainOf)
	for id, want := range map[string]string{
		"m-step":   "m-step · widget-step",
		"m-nobody": "m-nobody · runner",
		"m-remote": "m-remote · main (here), feature-x @ BSIMENSEN1 (3h ago)",
	} {
		if got := suffix(a, id); got != want {
			t.Errorf("line of %s = %q, want %q", id, got, want)
		}
	}
	if l := a.Attending["m-step"]; len(l) != 1 || l[0].Class != store.AttentionActive || l[0].Dispatch != "d-1" {
		t.Errorf("Attending[m-step] = %+v, want widget-step with class and dispatch", l)
	}
	if l := a.Attending["m-nobody"]; len(l) != 1 || l[0].Class != "" || l[0].Dispatch != "d-2" || !l[0].Local || l[0].Location != localLoc {
		t.Errorf("Attending[m-nobody] = %+v, want runner by dispatch only", l)
	}
	// A dispatch names a Matter, not its Steps.
	if l := a.Attending["sp-1"]; len(l) != 1 || l[0].Dispatch != "" {
		t.Errorf("Attending[sp-1] = %+v, want only widget-step's cursor", l)
	}
}

func TestAttachAttendingHereCursorWithoutReport(t *testing.T) {
	a := attachAttending(attention(mainHere, "m-step · step-01"), inProgressFixture(), nil, localLoc, "sp-1", chainOf)
	if got := suffix(a, "m-step"); got != "m-step · main (here)" {
		t.Fatalf("cursor with no here row: %q", got)
	}
}

func TestDetachedEndedRowsLeaveTheFooter(t *testing.T) {
	detached := func(r attentionRow) attentionRow {
		r.Detached = true
		return r
	}
	a := attention(mainHere, "",
		row("main", true, store.AttentionHere, "cleared", "", 60),
		detached(gone(row("pruned", true, store.AttentionEnded, "cleared", "", 86400))),
		detached(gone(row("pruned-sealed", true, store.AttentionEnded, "sealed", "m-old", 86400))),
		gone(row("not-pruned", true, store.AttentionEnded, "cleared", "", 86400)),
		// A reused name re-set the cursor after prune: not ended, still warned.
		detached(gone(row("reused", true, store.AttentionGone, "reported", "m-new", 60))),
	)
	lines, hidden := coordinationLines(a, false)
	assertLines(t, lines, []string{
		"  Here: main · no cursor",
		"  warning: reused: worktree deleted with unfinished work (m-new) — wip plumbing clone prune",
	})
	if hidden != "1 ended attention report" {
		t.Fatalf("hidden = %q, want only the unpruned row", hidden)
	}
	full, _ := coordinationLines(a, true)
	assertLines(t, full[3:7], []string{
		"    pruned @ bsim-wsl [01JLOCAL] · ended · cleared · detached · 1d ago",
		"    pruned-sealed @ bsim-wsl [01JLOCAL] · ended · sealed → m-old · detached · 1d ago",
		"    not-pruned @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 1d ago",
		"    reused @ bsim-wsl [01JLOCAL] · gone · reported → m-new · detached · 1m ago",
	})
}
