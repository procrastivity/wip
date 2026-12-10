package status

// Rendering coverage for the attention block (attention-view step-03). Every
// case builds a repoAttention directly: classification is store's to test
// (internal/store/attention_class_test.go) and git liveness is tiers's
// (internal/tiers/worktree_liveness_test.go). This file tests only what the
// status views print for classified rows.

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/readsurface"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/tiers"
)

var (
	localLoc  = store.Location{ID: "01JLOCALLOCATION0000000000", Label: "bsim-wsl"}
	remoteLoc = store.Location{ID: "01JREMOTELOCATION000000000", Label: "BSIMENSEN1"}
)

func age(s int64) *int64 { return &s }

// row builds one classified row. Local rows use localLoc and the clone
// "clone-a"; remote rows use remoteLoc.
func row(name string, local bool, class store.AttentionClass, state, target string, ageSeconds int64) attentionRow {
	loc := remoteLoc
	if local {
		loc = localLoc
	}
	r := attentionRow{
		ReportedAttentionDetail: store.ReportedAttentionDetail{
			AttentionReport: store.AttentionReport{Location: loc, Clone: "clone-a", Worktree: "wt-" + name, Name: name},
			State:           state,
			People:          []store.ClaimPerson{},
			AgeSeconds:      age(ageSeconds),
			Local:           local,
			Class:           class,
		},
		Target:  target,
		Checked: local,
	}
	if target != "" {
		r.Node = "01JNODE" + name
	}
	return r
}

func gone(r attentionRow) attentionRow {
	r.Gone = true
	return r
}

func attention(here hereContext, hereTarget string, rows ...attentionRow) repoAttention {
	a := repoAttention{Here: here, HereTarget: hereTarget, Rows: rows}
	a.Coordination.Matters = []store.MatterCoordination{}
	for _, r := range rows {
		a.Coordination.ReportedAttention = append(a.Coordination.ReportedAttention, r.ReportedAttentionDetail)
	}
	return a
}

var mainHere = hereContext{Scoped: true, Clone: "clone-a", Worktree: "wt-main", Name: "main"}

// xmrToday is bsimensen/xmr on 2026-12-10: every row local, main is here
// with a cleared cursor, two deleted worktrees still point at sealed work,
// and five deleted worktrees have cleared cursors.
func xmrToday() repoAttention {
	rows := []attentionRow{
		row("main", true, store.AttentionHere, "cleared", "", 3600),
		gone(row("verb-gaps", true, store.AttentionEnded, "sealed", "verb-gaps", 5*86400)),
		gone(row("profiles", true, store.AttentionEnded, "sealed", "toolsmith-v1-7", 4*86400)),
	}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		rows = append(rows, gone(row("old-"+name, true, store.AttentionEnded, "cleared", "", 6*86400)))
	}
	return attention(mainHere, "", rows...)
}

func assertLines(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCoordinationLinesDigestHidesEndedRowsOfToday(t *testing.T) {
	lines, hidden := coordinationLines(xmrToday(), false)
	assertLines(t, lines, []string{"  Here: main · no cursor"})
	if hidden != "7 ended attention reports" {
		t.Fatalf("hidden = %q, want the here row left out of the count", hidden)
	}
}

func TestCoordinationLinesFullListsEveryRowOfToday(t *testing.T) {
	lines, hidden := coordinationLines(xmrToday(), true)
	if hidden != "" {
		t.Fatalf("full hidden = %q, want empty", hidden)
	}
	assertLines(t, lines, []string{
		"  Here: main · no cursor",
		"  Reported attention (not live activity):",
		"    main @ bsim-wsl [01JLOCAL] · here · cleared · 1h ago",
		"    verb-gaps @ bsim-wsl [01JLOCAL] · ended · sealed → verb-gaps · worktree deleted · 5d ago",
		"    profiles @ bsim-wsl [01JLOCAL] · ended · sealed → toolsmith-v1-7 · worktree deleted · 4d ago",
		"    old-a @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 6d ago",
		"    old-b @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 6d ago",
		"    old-c @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 6d ago",
		"    old-d @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 6d ago",
		"    old-e @ bsim-wsl [01JLOCAL] · ended · cleared · worktree deleted · 6d ago",
	})
}

func mixed() repoAttention {
	remote := row("feature-x", false, store.AttentionActive, "reported", "xmr-foo · step-02", 3*3600)
	remote.People = []store.ClaimPerson{{Service: "gitlab", Account: "alice"}}
	gated := row("review", true, store.AttentionAwaitingGates, "awaiting-gates", "xmr-bar", 2*86400)
	gated.PendingGates = []store.PendingGate{{Gate: "code-review"}, {Gate: "qa"}, {Gate: "code-review"}}
	return attention(hereContext{Scoped: true, Clone: "clone-a", Worktree: "wt-main", Name: "main"}, "xmr-foo",
		row("main", true, store.AttentionHere, "reported", "xmr-foo", 120),
		gated,
		row("old-laptop-wt", false, store.AttentionStale, "reported", "xmr-old", 9*86400),
		row("done-wt", true, store.AttentionEnded, "cleared", "", 86400),
		row("ghost", false, store.AttentionUnresolved, "unresolved", "01JUNKNOWNNODE", 3600),
		remote,
	)
}

func TestCoordinationLinesDigestShowsActiveAndAwaitingGates(t *testing.T) {
	lines, hidden := coordinationLines(mixed(), false)
	assertLines(t, lines, []string{
		"  Here: main → xmr-foo",
		"  Reported attention (not live activity):",
		"    review → xmr-bar · awaiting gates: code-review, qa · 2d ago",
		"    feature-x @ BSIMENSEN1 → xmr-foo · step-02 · 3h ago · account alice at gitlab",
	})
	if want := "3 hidden attention reports (1 ended, 1 stale, 1 unresolved)"; hidden != want {
		t.Fatalf("hidden = %q, want %q", hidden, want)
	}
}

func TestCoordinationLinesFullShowsClassStateLocationAndAge(t *testing.T) {
	lines, _ := coordinationLines(mixed(), true)
	assertLines(t, lines, []string{
		"  Here: main → xmr-foo",
		"  Reported attention (not live activity):",
		"    main @ bsim-wsl [01JLOCAL] · here · reported → xmr-foo · 2m ago",
		"    review @ bsim-wsl [01JLOCAL] · awaiting-gates · awaiting-gates → xmr-bar · pending gates: code-review, qa · 2d ago",
		"    old-laptop-wt @ BSIMENSEN1 [01JREMOT] · stale · reported → xmr-old · 9d ago · unverified reporter",
		"    done-wt @ bsim-wsl [01JLOCAL] · ended · cleared · 1d ago",
		"    ghost @ BSIMENSEN1 [01JREMOT] · unresolved · unresolved → 01JUNKNOWNNODE · 1h ago · unverified reporter",
		"    feature-x @ BSIMENSEN1 [01JREMOT] · active · reported → xmr-foo · step-02 · 3h ago · account alice at gitlab",
	})
}

func TestCoordinationLinesWarnings(t *testing.T) {
	unchecked := row("unchecked", true, store.AttentionEnded, "sealed", "m-unchecked", 3600)
	unchecked.Checked = false
	a := attention(mainHere, "m-here",
		row("main", true, store.AttentionHere, "canceled", "m-here", 60),
		row("profiles", true, store.AttentionEnded, "sealed", "toolsmith-v1-7", 3600),
		row("removed-wt", true, store.AttentionEnded, "removed", "01JREMOVEDNODE", 3600),
		row("cleared-wt", true, store.AttentionEnded, "cleared", "", 3600),
		gone(row("verb-gaps", true, store.AttentionGone, "reported", "xmr-baz · step-04", 86400)),
		gone(row("gated-gone", true, store.AttentionGone, "awaiting-gates", "xmr-qux", 86400)),
		gone(row("sealed-gone", true, store.AttentionEnded, "sealed", "xmr-old", 86400)),
		row("their-wt", false, store.AttentionEnded, "sealed", "xmr-theirs", 3600),
		unchecked,
	)
	for _, full := range []bool{false, true} {
		lines, hidden := coordinationLines(a, full)
		var warnings []string
		for _, l := range lines {
			if strings.HasPrefix(l, "  warning: ") {
				warnings = append(warnings, l)
			}
		}
		assertLines(t, warnings, []string{
			"  warning: here: cursor on finished work (m-here is canceled) — wip plumbing next --set|--clear",
			"  warning: profiles: cursor on finished work (toolsmith-v1-7 is sealed) — wip plumbing next --set|--clear in that worktree",
			"  warning: removed-wt: cursor on finished work (01JREMOVEDNODE is removed) — wip plumbing next --set|--clear in that worktree",
			"  warning: verb-gaps: worktree deleted with unfinished work (xmr-baz · step-04) — wip plumbing clone prune",
			"  warning: gated-gone: worktree deleted with unfinished work (xmr-qux) — wip plumbing clone prune",
		})
		if full {
			continue
		}
		// Warned rows are not counted again; cleared, gone-and-sealed,
		// remote-sealed and unchecked-sealed rows are.
		if want := "4 ended attention reports"; hidden != want {
			t.Fatalf("hidden = %q, want %q", hidden, want)
		}
		if strings.Contains(strings.Join(lines, "\n"), "Reported attention") {
			t.Fatalf("digest printed a rows header with no visible rows:\n%s", strings.Join(lines, "\n"))
		}
	}
}

func TestCoordinationLinesNothingToShow(t *testing.T) {
	if lines, hidden := coordinationLines(attention(mainHere, "m"), false); lines != nil || hidden != "" {
		t.Fatalf("no coordination history: lines=%q hidden=%q, want nothing", lines, hidden)
	}
	// Only the here row: the Here line and nothing else.
	lines, hidden := coordinationLines(attention(mainHere, "", row("main", true, store.AttentionHere, "cleared", "", 60)), false)
	assertLines(t, lines, []string{"  Here: main · no cursor"})
	if hidden != "" {
		t.Fatalf("hidden = %q, want empty", hidden)
	}
	for _, l := range lines {
		if strings.Contains(l, "No attention report received") {
			t.Fatal("digest printed the no-report line")
		}
	}
}

func TestCoordinationLinesFullWithOwnershipButNoReports(t *testing.T) {
	a := attention(mainHere, "")
	a.Coordination.Matters = []store.MatterCoordination{{Matter: "01JMATTER", State: "unowned"}}
	full, _ := coordinationLines(a, true)
	assertLines(t, full, []string{"  Here: main · no cursor", "  Ownership 01JMATTER: unowned", "  No attention report received"})
	digest, _ := coordinationLines(a, false)
	assertLines(t, digest, []string{"  Here: main · no cursor", "  Ownership 01JMATTER: unowned"})
}

func TestCoordinationLinesHostWideHasNoHereLine(t *testing.T) {
	a := xmrToday()
	a.Here = hereContext{}
	a.Rows[0].Class = store.AttentionEnded
	lines, hidden := coordinationLines(a, false)
	if lines != nil {
		t.Fatalf("host-wide digest lines = %q, want none", lines)
	}
	if hidden != "8 ended attention reports" {
		t.Fatalf("hidden = %q", hidden)
	}
}

func TestCoordinationLinesUnresolvableWorktree(t *testing.T) {
	a := attention(hereContext{Scoped: true}, "", row("x", true, store.AttentionEnded, "cleared", "", 60))
	lines, _ := coordinationLines(a, false)
	assertLines(t, lines, []string{"  Here: no cursor"})
}

func TestCoordinationLinesHaveNoDoubleSpaces(t *testing.T) {
	for _, a := range []repoAttention{xmrToday(), mixed()} {
		for _, full := range []bool{false, true} {
			lines, _ := coordinationLines(a, full)
			for _, l := range lines {
				if strings.Contains(strings.TrimLeft(l, " "), "  ") {
					t.Errorf("double space in %q", l)
				}
			}
		}
	}
}

func TestAgo(t *testing.T) {
	for _, tc := range []struct {
		in   *int64
		want string
	}{
		{nil, ""},
		{age(0), "just now"},
		{age(59), "just now"},
		{age(60), "1m ago"},
		{age(3599), "59m ago"},
		{age(3600), "1h ago"},
		{age(86399), "23h ago"},
		{age(86400), "1d ago"},
		{age(10 * 86400), "10d ago"},
	} {
		if got := ago(tc.in); got != tc.want {
			t.Errorf("ago(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHiddenSummary(t *testing.T) {
	for _, tc := range []struct {
		in   map[store.AttentionClass]int
		want string
	}{
		{nil, ""},
		{map[store.AttentionClass]int{store.AttentionEnded: 1}, "1 ended attention report"},
		{map[store.AttentionClass]int{store.AttentionStale: 2}, "2 stale attention reports"},
		{map[store.AttentionClass]int{store.AttentionEnded: 7, store.AttentionStale: 1, store.AttentionUnresolved: 1}, "9 hidden attention reports (7 ended, 1 stale, 1 unresolved)"},
	} {
		if got := hiddenSummary(tc.in); got != tc.want {
			t.Errorf("hiddenSummary(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestRenderRepoDigestFooterCountsHiddenAttention checks the digest folds
// hidden rows into the one existing "… — wip status --full" footer.
func TestRenderRepoDigestFooterCountsHiddenAttention(t *testing.T) {
	var out bytes.Buffer
	rs := tiers.RepoStatus{Repo: store.Repo{ID: "01JREPO", RemoteURL: "gitlab.example.com/bsimensen/xmr"}}
	c := readsurface.RepoContent{HiddenSealedMatters: 3}
	if err := renderRepoDigest(context.Background(), &iostreams.Streams{Out: &out}, store.View{}, rs, c, xmrToday(), "", 2); err != nil {
		t.Fatal(err)
	}
	want := "bsimensen/xmr\n" +
		"  Here: main · no cursor\n" +
		"\nnothing in progress, nothing unblocked\n" +
		"\n… 3 finished · 7 ended attention reports — wip status --full\n" +
		"… 2 backlog — wip backlog\n"
	if out.String() != want {
		t.Fatalf("digest:\n%s\nwant:\n%s", out.String(), want)
	}
}
