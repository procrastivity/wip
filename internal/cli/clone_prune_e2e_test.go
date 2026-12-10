package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClonePrune_DetachesDeletedWorktreeAndReattachOnReuse(t *testing.T) {
	dir, dbEnv := setupRepo(t)
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	wtDir := filepath.Join(filepath.Dir(dir), "widget-feature")
	gitIn(t, dir, "worktree", "add", "-q", "-b", "feature", wtDir)

	type initOut struct {
		Worktree    string `json:"worktree"`
		Reattached  bool   `json:"reattached"`
		AlreadyInit bool   `json:"alreadyInitialized"`
	}
	first := runIn(t, wtDir, dbEnv, "init", "--json")
	if first.exitCode != 0 {
		t.Fatalf("init in linked worktree: exit=%d stderr=%q", first.exitCode, first.stderr)
	}
	firstInit := mustJSON[initOut](t, first.stdout)

	m := createMatter(t, dir, dbEnv, "Prune target")
	if r := runIn(t, wtDir, dbEnv, "next", "--set", m.Locator); r.exitCode != 0 {
		t.Fatalf("next --set: exit=%d stderr=%q", r.exitCode, r.stderr)
	}
	if err := os.RemoveAll(wtDir); err != nil {
		t.Fatal(err)
	}

	type findings struct {
		Findings []struct {
			Code string `json:"code"`
		} `json:"findings"`
	}
	hasPrunable := func() bool {
		r := runIn(t, dir, dbEnv, "doctor", "--json")
		if r.exitCode != 0 {
			t.Fatalf("doctor: exit=%d stdout=%q stderr=%q", r.exitCode, r.stdout, r.stderr)
		}
		for _, f := range mustJSON[findings](t, r.stdout).Findings {
			if f.Code == "advisory.prunable-worktree" {
				return true
			}
		}
		return false
	}
	if !hasPrunable() {
		t.Fatal("doctor did not report the prunable worktree")
	}

	type pruneOut struct {
		DryRun    bool `json:"dryRun"`
		Worktrees []struct {
			Name          string `json:"name"`
			Detach        bool   `json:"detach"`
			ClearedCursor string `json:"clearedCursor"`
		} `json:"worktrees"`
	}
	prune := func(args ...string) pruneOut {
		r := runIn(t, dir, dbEnv, append([]string{"plumbing", "clone", "prune"}, args...)...)
		if r.exitCode != 0 {
			t.Fatalf("prune %v: exit=%d stderr=%q", args, r.exitCode, r.stderr)
		}
		return mustJSON[pruneOut](t, r.stdout)
	}
	wantEntry := func(what string, out pruneOut, dryRun bool) {
		t.Helper()
		if out.DryRun != dryRun || len(out.Worktrees) != 1 {
			t.Fatalf("%s: %+v", what, out)
		}
		e := out.Worktrees[0]
		if e.Name != "widget-feature" || !e.Detach || e.ClearedCursor != m.ID {
			t.Fatalf("%s entry = %+v, want detach of widget-feature clearing %s", what, e, m.ID)
		}
	}
	wantEntry("dry run", prune("--dry-run", "--json"), true)
	wantEntry("prune", prune("--json"), false)
	if again := prune("--json"); len(again.Worktrees) != 0 {
		t.Fatalf("second prune = %+v, want nothing", again)
	}
	if r := runIn(t, dir, dbEnv, "plumbing", "clone", "prune"); r.exitCode != 0 || !strings.Contains(r.stdout, "nothing to prune in clone ") || !strings.Contains(r.stdout, ": no deleted worktree is left to detach\n") {
		t.Fatalf("human prune: exit=%d stdout=%q stderr=%q", r.exitCode, r.stdout, r.stderr)
	}
	if hasPrunable() {
		t.Fatal("doctor still reports a prunable worktree after prune")
	}

	gitIn(t, dir, "worktree", "prune")
	gitIn(t, dir, "worktree", "add", "-q", "-b", "feature2", wtDir)
	r := runIn(t, wtDir, dbEnv, "init", "--json")
	if r.exitCode != 0 {
		t.Fatalf("re-init: exit=%d stderr=%q", r.exitCode, r.stderr)
	}
	re := mustJSON[initOut](t, r.stdout)
	if !re.Reattached || re.Worktree != firstInit.Worktree {
		t.Fatalf("re-init = %+v, want reattached row %s", re, firstInit.Worktree)
	}
}
