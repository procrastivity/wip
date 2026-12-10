// End-to-end coverage of the attention view (attention-view step-03): real
// linked worktrees, real git liveness, and the digest, --full and --json
// renders of the classified rows.
package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestStatusAttentionViewHidesEndedAndWarns(t *testing.T) {
	dir, dbEnv := setupRepo(t)
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	invoke := func(in string, args ...string) string {
		t.Helper()
		r := runIn(t, in, dbEnv, args...)
		if r.exitCode != 0 {
			t.Fatalf("%v in %s: exit=%d stdout=%q stderr=%q", args, in, r.exitCode, r.stdout, r.stderr)
		}
		return r.stdout
	}
	worktree := func(name string) string {
		t.Helper()
		wt := filepath.Join(filepath.Dir(dir), name)
		gitIn(t, dir, "worktree", "add", "-q", "-b", name, wt)
		invoke(wt, "init")
		return wt
	}
	alpha := mustJSON[nodePayload](t, invoke(dir, "plumbing", "matter", "create", "--title", "Alpha", "--json"))
	beta := mustJSON[nodePayload](t, invoke(dir, "plumbing", "matter", "create", "--title", "Beta", "--json"))
	gamma := mustJSON[nodePayload](t, invoke(dir, "plumbing", "matter", "create", "--title", "Gamma", "--json"))

	// widget-live keeps its worktree but its cursor's Matter is canceled.
	live := worktree("widget-live")
	invoke(live, "plumbing", "next", "--set", alpha.Locator)
	invoke(dir, "plumbing", "start", alpha.Locator)
	invoke(dir, "plumbing", "cancel", alpha.Locator, "--reason", "superseded")
	// widget-gone is deleted with its cursor on planned work.
	gone := worktree("widget-gone")
	invoke(gone, "plumbing", "next", "--set", beta.Locator)
	gitIn(t, dir, "worktree", "remove", "--force", gone)
	// widget-cleared cleared its cursor, then was deleted.
	cleared := worktree("widget-cleared")
	invoke(cleared, "plumbing", "next", "--set", gamma.Locator)
	invoke(cleared, "plumbing", "next", "--clear")
	gitIn(t, dir, "worktree", "remove", "--force", cleared)
	// The main worktree is here, on gamma.
	invoke(dir, "plumbing", "next", "--set", gamma.Locator)

	digest := invoke(dir, "status")
	for _, want := range []string{
		"  Here: main → " + gamma.Locator + "\n",
		"  warning: widget-live: cursor on finished work (" + alpha.Locator + " is canceled) — wip plumbing next --set|--clear in that worktree\n",
		"  warning: widget-gone: worktree deleted with unfinished work (" + beta.Locator + ") — wip plumbing clone prune\n",
		"1 ended attention report — wip status --full\n",
	} {
		if !strings.Contains(digest, want) {
			t.Errorf("digest missing %q:\n%s", want, digest)
		}
	}
	for _, unwanted := range []string{"Reported attention", "No attention report received", "(this worktree)", gamma.ID, beta.ID, alpha.ID} {
		if strings.Contains(digest, unwanted) {
			t.Errorf("digest contains %q:\n%s", unwanted, digest)
		}
	}

	full := invoke(dir, "status", "--full")
	for _, want := range []string{
		"  Reported attention (not live activity):\n",
		" · here · reported → " + gamma.Locator + " · ",
		"widget-live @ ",
		" · ended · canceled → " + alpha.Locator + " · ",
		"widget-gone @ ",
		" · gone · reported → " + beta.Locator + " · ",
		"widget-cleared @ ",
		" · ended · cleared · worktree deleted · ",
		"  warning: widget-gone: worktree deleted with unfinished work",
	} {
		if !strings.Contains(full, want) {
			t.Errorf("--full missing %q:\n%s", want, full)
		}
	}
	if strings.Contains(full, "attention report — wip status --full") {
		t.Errorf("--full printed the digest footer:\n%s", full)
	}

	type statusJSON struct {
		Repo struct {
			Coordination store.RepoCoordination `json:"coordination"`
		} `json:"repo"`
	}
	payload := mustJSON[statusJSON](t, invoke(dir, "status", "--json"))
	classes := map[string]store.AttentionClass{}
	for _, r := range payload.Repo.Coordination.ReportedAttention {
		classes[r.Name] = r.Class
		if r.AgeSeconds == nil {
			t.Errorf("--json row %s has no age_seconds", r.Name)
		}
	}
	want := map[string]store.AttentionClass{
		"main": store.AttentionHere, "widget-live": store.AttentionEnded,
		"widget-gone": store.AttentionGone, "widget-cleared": store.AttentionEnded,
	}
	if len(classes) != len(want) {
		t.Fatalf("--json classes = %v, want %v", classes, want)
	}
	for name, class := range want {
		if classes[name] != class {
			t.Errorf("--json class of %s = %q, want %q", name, classes[name], class)
		}
	}
}
