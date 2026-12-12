package cli_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestRepoScopedNodeLocators(t *testing.T) {
	dir, env := setupRepo(t)
	other := newGitRepo(t, "other")
	if r := runIn(t, other, env, "init"); r.exitCode != 0 {
		t.Fatal(r.stderr)
	}
	local := mustJSON[nodePayload](t, runIn(t, dir, env, "plumbing", "matter", "create", "--title", "Local", "--json").stdout)
	foreign := mustJSON[nodePayload](t, runIn(t, other, env, "plumbing", "matter", "create", "--title", "Elsewhere", "--json").stdout)
	step := mustJSON[nodePayload](t, runIn(t, other, env, "plumbing", "step", "create", foreign.ID, "--title", "Remote step", "--json").stdout)
	if r := runIn(t, dir, env, "next", "--set", local.Locator); r.exitCode != 0 {
		t.Fatal(r.stderr)
	}

	s := openTestStore(t, dbEnvPath(env))
	ctx := context.Background()
	before, err := s.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"plumbing", "start", step.ID},
		{"plumbing", "finding", "add", foreign.ID, "wrong repo"},
		{"next", "--set", step.ID},
		{"plumbing", "refresh", step.ID},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			wantWipError(t, runIn(t, dir, env, append(args, "--json")...), 1, "validation.unknown-locator")
		})
	}
	after, err := s.Events(ctx)
	if err != nil || len(after) != len(before) {
		t.Errorf("refused commands changed event count from %d to %d: %v", len(before), len(after), err)
	}
	if got, _ := nextJSON(t, dir, env, "next"); got.Node == nil || got.Node.ID != local.ID {
		t.Errorf("cursor changed: %+v", got.Node)
	}
	generated := filepath.Join(dir, ".wip", "generated")
	if entries, err := os.ReadDir(generated); (err != nil && !os.IsNotExist(err)) || len(entries) != 0 {
		t.Errorf("unexpected generated tree: %v, %v", entries, err)
	}

	// The same Step ID and its path work in the owning Repo.
	path := foreign.Locator + "/" + step.Locator
	for _, args := range [][]string{
		{"start", foreign.Locator},
		{"start", step.ID},
		{"finding", "add", path, "first note"},
		{"finding", "add", step.ID, "second note"},
	} {
		if r := runIn(t, other, env, append([]string{"plumbing"}, args...)...); r.exitCode != 0 {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if n, err := s.Node(ctx, step.ID); err != nil || n.Lifecycle != store.InProgress {
		t.Fatalf("Step lifecycle = %s, want in-progress: %v", n.Lifecycle, err)
	}
	if notes, err := s.ContentSegments(ctx, step.ID, store.KindFindings); err != nil || len(notes) != 2 {
		t.Fatalf("Step findings = %d, want 2: %v", len(notes), err)
	}
	wantDir := filepath.Join(other, ".wip", "generated", foreign.Locator)
	for _, locator := range []string{step.ID, path} {
		set := mustJSON[struct{ Node, Matter, GeneratedDir string }](t, runIn(t, other, env, "next", "--set", locator, "--json").stdout)
		if set.Node != step.ID || set.Matter != foreign.Locator || set.GeneratedDir != wantDir {
			t.Fatalf("--set %s: %+v", locator, set)
		}
		refresh := mustJSON[refreshPayload](t, runIn(t, other, env, "plumbing", "refresh", locator, "--json").stdout)
		if len(refresh.GeneratedFiles) == 0 || refresh.GeneratedFiles[0] != filepath.Join(wantDir, "matter.md") {
			t.Fatalf("refresh %s: %+v", locator, refresh)
		}
		if _, err := os.Stat(refresh.GeneratedFiles[0]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNextPersistedForeignCursor(t *testing.T) {
	env := []string{"WIP_DB_PATH=" + filepath.Join(t.TempDir(), "wip.db")}
	dir, other := newGitRepo(t, "local"), newGitRepo(t, "other")
	cur := mustJSON[store.Env](t, runIn(t, dir, env, "init", "--json").stdout)
	remote := mustJSON[store.Env](t, runIn(t, other, env, "init", "--json").stdout)
	s := openTestStore(t, dbEnvPath(env))
	foreign := seedMatter(t, s, remote.Repo, "elsewhere", "Foreign matter")
	// Reproduce a cursor saved by an older binary without going through --set.
	_, err := s.Commit(context.Background(), store.Request{Actor: store.ActorHuman, Env: cur}, func(context.Context, *store.Tx) ([]store.Draft, error) {
		return []store.Draft{{Type: store.TypeCursorMoved, Subject: cur.Worktree, Payload: store.CursorMoved{Node: foreign}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	human := runIn(t, dir, env, "next")
	if human.exitCode != 0 || !strings.Contains(human.stdout, "elsewhere") || strings.Contains(human.stdout, "generated:") || strings.Contains(human.stdout, "refresh") {
		t.Errorf("foreign cursor: %+v", human)
	}
	got, raw := nextJSON(t, dir, env, "next")
	if got.Node == nil || got.Node.ID != foreign || got.Node.Address != "elsewhere" {
		t.Fatalf("foreign cursor missing: %s", raw)
	}
	wantNodeVerbatim(t, raw, navNode{ID: foreign, Address: "elsewhere", Kind: "matter", Lifecycle: "planned"})
}
