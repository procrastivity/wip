package status

import (
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestRowWarningAbandonedNamesTheCloneUnlessCurrent(t *testing.T) {
	r := gone(row("feat", true, store.AttentionGone, "reported", "beta", 3600))
	want := "  warning: feat: worktree deleted with unfinished work (beta) — wip plumbing clone prune"
	if got := rowWarning(r); got != want {
		t.Fatalf("same clone: %q, want %q", got, want)
	}
	r.OtherClone = "widget2"
	want += ` in clone "widget2"`
	if got := rowWarning(r); got != want {
		t.Fatalf("other clone: %q, want %q", got, want)
	}
}

func TestRowWarningFinishedWorkNamesAnotherClone(t *testing.T) {
	r := row("feat", true, store.AttentionEnded, "sealed", "beta", 3600)
	if got := rowWarning(r); strings.Contains(got, "clone") {
		t.Fatalf("same clone: %q names a clone", got)
	}
	r.OtherClone = "widget2"
	want := `  warning: feat (clone "widget2"): cursor on finished work (beta is sealed) — wip plumbing next --set|--clear in that worktree`
	if got := rowWarning(r); got != want {
		t.Fatalf("other clone: %q, want %q", got, want)
	}
}

func TestLiveDispatchesDetachedButListedStillAttends(t *testing.T) {
	ds := []store.OpenMatterDispatch{
		{ID: "d-live", Clone: "c1", Worktree: "w-live"},
		{ID: "d-gone", Clone: "c1", Worktree: "w-gone"},
		{ID: "d-reused", Clone: "c1", Worktree: "w-reused", Detached: true},
		{ID: "d-detached-gone", Clone: "c1", Worktree: "w-dgone", Detached: true},
		{ID: "d-unchecked", Clone: "c2", Worktree: "w-unchecked", Detached: true},
	}
	gone := map[string]bool{"w-gone": true, "w-dgone": true}
	checked := map[string]bool{"c1": true}
	var got []string
	for _, d := range liveDispatches(ds, gone, checked) {
		got = append(got, d.ID)
	}
	if strings.Join(got, ",") != "d-live,d-reused" {
		t.Fatalf("live = %v, want d-live,d-reused", got)
	}
}
