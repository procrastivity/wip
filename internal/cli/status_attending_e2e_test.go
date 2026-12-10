// End-to-end coverage of attention on in-progress work (attention-view
// step-04): a cursor here, a cursor on a Step in another worktree, an open
// Matter dispatch, a deleted worktree that attends nothing, and the digest
// footer after `clone prune`.
package cli_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusAttachesAttentionToInProgressWork(t *testing.T) {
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
	matter := func(title string) nodePayload {
		t.Helper()
		m := mustJSON[nodePayload](t, invoke(dir, "plumbing", "matter", "create", "--title", title, "--json"))
		return m
	}
	alpha, beta, gamma, delta, epsilon := matter("Alpha"), matter("Beta"), matter("Gamma"), matter("Delta"), matter("Epsilon")
	step := mustJSON[nodePayload](t, invoke(dir, "plumbing", "step", "create", alpha.Locator, "--title", "Work", "--json"))
	stepAddr := alpha.Locator + "/" + step.Locator
	invoke(dir, "plumbing", "start", stepAddr) // cascades alpha to In Progress
	for _, m := range []nodePayload{beta, gamma, delta, epsilon} {
		invoke(dir, "plumbing", "start", m.Locator)
	}

	// widget-step's cursor is on alpha's Step: it attends alpha.
	invoke(worktree("widget-step"), "plumbing", "next", "--set", stepAddr)
	// widget-dispatch has no cursor, only an open Matter dispatch on beta.
	invoke(worktree("widget-dispatch"), "plumbing", "dispatch", "start", beta.Locator)
	// widget-gone pointed at gamma, then git deleted it: it attends nothing.
	gone := worktree("widget-gone")
	invoke(gone, "plumbing", "next", "--set", gamma.Locator)
	gitIn(t, dir, "worktree", "remove", "--force", gone)
	// widget-orphan's dispatch on epsilon outlived its worktree.
	orphan := worktree("widget-orphan")
	invoke(orphan, "plumbing", "dispatch", "start", epsilon.Locator)
	gitIn(t, dir, "worktree", "remove", "--force", orphan)
	// The main worktree is here, on delta.
	invoke(dir, "plumbing", "next", "--set", delta.Locator)

	line := func(addr, rest string) string { return fmt.Sprintf("  %-24s %s\n", addr, rest) }
	wantLines := func(what, out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s missing %q:\n%s", what, w, out)
			}
		}
	}

	digest := invoke(dir, "status")
	wantLines("digest", digest,
		line(alpha.Locator, "matter · widget-step"),
		line(alpha.Locator+" · "+step.Locator, "step"),
		line(beta.Locator, "matter · widget-dispatch"),
		line(gamma.Locator, "matter · nobody attending"),
		line(delta.Locator, "matter · cursor · main (here)"),
		line(epsilon.Locator, "matter · nobody attending"),
		"  warning: widget-gone: worktree deleted with unfinished work ("+gamma.Locator+") — wip plumbing clone prune\n",
	)
	// widget-step's row is on alpha's line, so the rows block has nothing
	// left to list.
	if strings.Contains(digest, "Reported attention") {
		t.Errorf("digest lists an attached row again:\n%s", digest)
	}

	full := invoke(dir, "status", "--full")
	wantLines("--full", full,
		line(alpha.Locator, "matter · widget-step"),
		line(gamma.Locator, "matter · nobody attending"),
		"  Reported attention (not live activity):\n",
		"widget-step @ ",
	)
	plumbing := invoke(dir, "plumbing", "status")
	wantLines("plumbing status", plumbing,
		line(alpha.Locator, "matter · in-progress · widget-step"),
		line(delta.Locator, "matter · in-progress · cursor · main (here)"),
	)

	type attendingJSON struct {
		Name     string `json:"name"`
		Here     bool   `json:"here"`
		Local    bool   `json:"local"`
		Class    string `json:"class"`
		Dispatch string `json:"dispatch"`
	}
	type statusJSON struct {
		Repo struct {
			Content struct {
				InProgress []struct {
					Address   string          `json:"address"`
					Attending []attendingJSON `json:"attending"`
				} `json:"inProgress"`
			} `json:"content"`
		} `json:"repo"`
	}
	payload := mustJSON[statusJSON](t, invoke(dir, "status", "--json"))
	got := map[string][]attendingJSON{}
	for _, n := range payload.Repo.Content.InProgress {
		if n.Attending == nil {
			t.Errorf("--json %s has no attending list", n.Address)
		}
		got[n.Address] = n.Attending
	}
	one := func(addr string, want attendingJSON, dispatch bool) {
		t.Helper()
		list := got[addr]
		if len(list) != 1 || list[0].Name != want.Name || list[0].Here != want.Here || !list[0].Local || list[0].Class != want.Class || (list[0].Dispatch != "") != dispatch {
			t.Errorf("--json attending of %s = %+v, want one %+v (dispatch %v)", addr, list, want, dispatch)
		}
	}
	one(alpha.Locator, attendingJSON{Name: "widget-step", Class: "active"}, false)
	one(alpha.Locator+" · "+step.Locator, attendingJSON{Name: "widget-step", Class: "active"}, false)
	one(beta.Locator, attendingJSON{Name: "widget-dispatch"}, true)
	one(delta.Locator, attendingJSON{Name: "main", Here: true, Class: "here"}, false)
	for _, addr := range []string{gamma.Locator, epsilon.Locator} {
		if len(got[addr]) != 0 {
			t.Errorf("--json attending of %s = %+v, want none", addr, got[addr])
		}
	}

	// Prune detaches widget-gone and widget-orphan and clears widget-gone's
	// cursor. The cleared row is ended on a detached worktree: the digest
	// neither warns nor counts it, and --full marks it detached.
	invoke(dir, "plumbing", "clone", "prune")
	digest = invoke(dir, "status")
	wantLines("digest after prune", digest,
		line(gamma.Locator, "matter · nobody attending"),
		line(epsilon.Locator, "matter · nobody attending"),
	)
	for _, unwanted := range []string{"warning: widget-gone", "attention report"} {
		if strings.Contains(digest, unwanted) {
			t.Errorf("digest after prune contains %q:\n%s", unwanted, digest)
		}
	}
	full = invoke(dir, "status", "--full")
	wantLines("--full after prune", full, "widget-gone @ ", " · ended · cleared · detached · ")
}
