package refresh

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/readsurface"
	"github.com/procrastivity/wip/internal/render"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/store/storetest"
	"github.com/procrastivity/wip/internal/tiers"
	"github.com/procrastivity/wip/internal/writesurface"
)

var ctx = context.Background()

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v (in %s): %v\n%s", args, dir, err, out)
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// newRepo mirrors internal/render's helper: a fresh repo with one commit.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := realTempDir(t)
	git(t, dir, "init", "-q")
	git(t, dir, "config", "user.email", "test@example.com")
	git(t, dir, "config", "user.name", "test")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "commit", "--allow-empty", "-q", "-m", "init")
	return dir
}

func initAt(t *testing.T, s *store.Store, dir string) render.Current {
	t.Helper()
	if _, err := tiers.Init(ctx, s, store.ActorHuman, dir, ""); err != nil {
		t.Fatalf("tiers.Init(%s): %v", dir, err)
	}
	cur, err := render.ResolveCurrent(ctx, s, store.ActorHuman, dir)
	if err != nil {
		t.Fatalf("ResolveCurrent(%s): %v", dir, err)
	}
	return cur
}

// setup opens a store and inits the main worktree of a fresh repo.
func setup(t *testing.T) (*store.Store, string, render.Current) {
	t.Helper()
	s, err := store.Open(storetest.FreshStorePath(t))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	dir := newRepo(t)
	return s, dir, initAt(t, s, dir)
}

// linkedWorktree adds a git worktree whose name is name, inits it, and
// returns its dir and Current.
func linkedWorktree(t *testing.T, s *store.Store, mainDir, name string) (string, render.Current) {
	t.Helper()
	wtDir := filepath.Join(realTempDir(t), name)
	git(t, mainDir, "worktree", "add", "-q", "-b", name, wtDir)
	return wtDir, initAt(t, s, wtDir)
}

func createMatter(t *testing.T, s *store.Store, repo, locator string) store.Node {
	t.Helper()
	n, err := writesurface.CreateMatter(ctx, s, store.ActorHuman, repo, "Matter "+locator, locator)
	if err != nil {
		t.Fatalf("CreateMatter(%s): %v", locator, err)
	}
	return n
}

func countType(t *testing.T, s *store.Store, typ string) int {
	t.Helper()
	events, err := s.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ev := range events {
		if ev.Type == typ {
			n++
		}
	}
	return n
}

func cursorOf(t *testing.T, s *store.Store, cur render.Current) (string, bool) {
	t.Helper()
	node, set, err := s.Cursor(ctx, cur.Clone.ID, cur.Worktree.ID)
	if err != nil {
		t.Fatal(err)
	}
	return node, set
}

func refreshBare(t *testing.T, s *store.Store, cur render.Current) outcome {
	t.Helper()
	out, err := run(ctx, s, cur, store.ActorHuman, nil, render.NoPrecondition)
	if err != nil {
		t.Fatalf("bare refresh: %v", err)
	}
	return out
}

func TestRefreshBareOpenSetsAbsentCursorToWorktreeMatter(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	m := createMatter(t, s, mainCur.Repo.ID, "feature-work")
	_, cur := linkedWorktree(t, s, mainDir, "feature-work")

	out := refreshBare(t, s, cur)
	if !out.Opened || out.CursorSet != "feature-work" || out.Reasserted {
		t.Fatalf("outcome = %+v, want opened with the cursor set", out)
	}
	if node, set := cursorOf(t, s, cur); !set || node != m.ID {
		t.Fatalf("cursor = %q %v, want %s", node, set, m.ID)
	}
	if _, set := cursorOf(t, s, mainCur); set {
		t.Fatal("main worktree cursor was set")
	}
	reports, err := s.ReportedAttention(ctx, cur.Repo.ID)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports = %+v, %v; want one", reports, err)
	}
	r := reports[0]
	if r.Worktree != cur.Worktree.ID || r.Node != m.ID || r.Revision != 1 || r.Name != "feature-work" {
		t.Fatalf("report = %+v", r)
	}
	if got := countType(t, s, store.TypeCursorMoved); got != 1 {
		t.Fatalf("cursor.moved = %d, want 1", got)
	}
	if got := countType(t, s, store.TypeAttentionReported); got != 1 {
		t.Fatalf("attention.reported = %d, want 1", got)
	}
}

func TestRefreshContinuingDispatchChangesNoAttention(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	createMatter(t, s, mainCur.Repo.ID, "feature-work")
	_, cur := linkedWorktree(t, s, mainDir, "feature-work")
	refreshBare(t, s, cur)
	moves := countType(t, s, store.TypeCursorMoved)
	reports := countType(t, s, store.TypeAttentionReported)

	out := refreshBare(t, s, cur)
	if out.Opened || out.CursorSet != "" || out.Reasserted {
		t.Fatalf("outcome = %+v, want a continuing dispatch with no attention change", out)
	}
	if countType(t, s, store.TypeCursorMoved) != moves || countType(t, s, store.TypeAttentionReported) != reports {
		t.Fatal("a continuing dispatch changed attention events")
	}
}

func TestRefreshBareOpenReassertsSetCursor(t *testing.T) {
	s, dir, cur := setup(t)
	m := createMatter(t, s, cur.Repo.ID, "feature-work")
	if _, err := readsurface.SetCursor(ctx, s, store.ActorHuman, dir, m.Locator); err != nil {
		t.Fatal(err)
	}
	out := refreshBare(t, s, cur)
	if !out.Opened || !out.Reasserted || out.Revision != 2 || out.CursorSet != "" {
		t.Fatalf("outcome = %+v, want a re-send at revision 2", out)
	}
	if node, set := cursorOf(t, s, cur); !set || node != m.ID {
		t.Fatalf("cursor = %q %v, want %s", node, set, m.ID)
	}
	if countType(t, s, store.TypeCursorMoved) != 1 || countType(t, s, store.TypeAttentionReported) != 2 {
		t.Fatal("unexpected event counts after the first re-send")
	}
	if _, err := render.CloseExplicit(ctx, s, cur, store.ActorHuman); err != nil {
		t.Fatal(err)
	}
	out = refreshBare(t, s, cur)
	if !out.Opened || !out.Reasserted || out.Revision != 3 {
		t.Fatalf("outcome = %+v, want a re-send at revision 3", out)
	}
	if countType(t, s, store.TypeCursorMoved) != 1 || countType(t, s, store.TypeAttentionReported) != 3 {
		t.Fatal("unexpected event counts after the second re-send")
	}
}

func TestRefreshBareOpenNeverReplacesSetCursor(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	createMatter(t, s, mainCur.Repo.ID, "feature-work")
	other := createMatter(t, s, mainCur.Repo.ID, "other")
	wtDir, cur := linkedWorktree(t, s, mainDir, "feature-work")
	if _, err := readsurface.SetCursor(ctx, s, store.ActorHuman, wtDir, other.Locator); err != nil {
		t.Fatal(err)
	}
	out := refreshBare(t, s, cur)
	if !out.Reasserted || out.CursorSet != "" {
		t.Fatalf("outcome = %+v", out)
	}
	if node, _ := cursorOf(t, s, cur); node != other.ID {
		t.Fatalf("cursor = %q, want it still at %s", node, other.ID)
	}
	if got := countType(t, s, store.TypeCursorMoved); got != 1 {
		t.Fatalf("cursor.moved = %d, want 1", got)
	}
}

func TestRefreshBareOpenLeavesExplicitlyClearedCursorAlone(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	m := createMatter(t, s, mainCur.Repo.ID, "feature-work")
	wtDir, cur := linkedWorktree(t, s, mainDir, "feature-work")
	if _, err := readsurface.SetCursor(ctx, s, store.ActorHuman, wtDir, m.Locator); err != nil {
		t.Fatal(err)
	}
	if _, err := readsurface.ClearCursor(ctx, s, store.ActorHuman, wtDir); err != nil {
		t.Fatal(err)
	}
	moves := countType(t, s, store.TypeCursorMoved)
	reports := countType(t, s, store.TypeAttentionReported)

	out := refreshBare(t, s, cur)
	if !out.Opened || out.CursorSet != "" || out.Reasserted {
		t.Fatalf("outcome = %+v, want a dispatch with no attention change", out)
	}
	if _, set := cursorOf(t, s, cur); set {
		t.Fatal("refresh set a cursor the user cleared")
	}
	if countType(t, s, store.TypeCursorMoved) != moves || countType(t, s, store.TypeAttentionReported) != reports {
		t.Fatal("refresh wrote attention events for a cleared cursor")
	}
}

func TestRefreshBareOpenWithoutWorktreeMatterSetsNothing(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	createMatter(t, s, mainCur.Repo.ID, "feature-work")
	out := refreshBare(t, s, mainCur)
	if !out.Opened || out.CursorSet != "" || out.Reasserted {
		t.Fatalf("main outcome = %+v", out)
	}
	if _, set := cursorOf(t, s, mainCur); set {
		t.Fatal("main cursor set")
	}
	_, other := linkedWorktree(t, s, mainDir, "unrelated")
	out = refreshBare(t, s, other)
	if !out.Opened || out.CursorSet != "" || out.Reasserted {
		t.Fatalf("unrelated outcome = %+v", out)
	}
	if _, set := cursorOf(t, s, other); set {
		t.Fatal("unrelated cursor set")
	}
	if countType(t, s, store.TypeCursorMoved) != 0 || countType(t, s, store.TypeAttentionReported) != 0 {
		t.Fatal("attention events written")
	}
}

func TestRefreshBareOpenSkipsEndedWorktreeMatter(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	m := createMatter(t, s, mainCur.Repo.ID, "feature-work")
	if _, err := writesurface.Start(ctx, s, store.ActorHuman, mainCur.Repo.ID, m.Locator); err != nil {
		t.Fatal(err)
	}
	if _, err := writesurface.Cancel(ctx, s, store.ActorHuman, mainCur.Repo.ID, m.Locator, "dropped"); err != nil {
		t.Fatal(err)
	}
	_, cur := linkedWorktree(t, s, mainDir, "feature-work")
	out := refreshBare(t, s, cur)
	if !out.Opened || out.CursorSet != "" {
		t.Fatalf("outcome = %+v", out)
	}
	if _, set := cursorOf(t, s, cur); set {
		t.Fatal("cursor set to a canceled Matter")
	}
	if got := countType(t, s, store.TypeCursorMoved); got != 0 {
		t.Fatalf("cursor.moved = %d, want 0", got)
	}
}

func TestRefreshLocatorFormNeverChangesAttention(t *testing.T) {
	s, mainDir, mainCur := setup(t)
	m := createMatter(t, s, mainCur.Repo.ID, "feature-work")
	wtDir, cur := linkedWorktree(t, s, mainDir, "feature-work")

	out, err := run(ctx, s, cur, store.ActorHuman, []string{m.Locator}, render.NoPrecondition)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Opened || out.CursorSet != "" || out.Reasserted {
		t.Fatalf("outcome = %+v", out)
	}
	if _, set := cursorOf(t, s, cur); set {
		t.Fatal("locator form set a cursor")
	}
	if countType(t, s, store.TypeCursorMoved) != 0 || countType(t, s, store.TypeAttentionReported) != 0 {
		t.Fatal("locator form wrote attention events")
	}

	if _, err := readsurface.SetCursor(ctx, s, store.ActorHuman, wtDir, m.Locator); err != nil {
		t.Fatal(err)
	}
	if _, err := render.CloseExplicit(ctx, s, cur, store.ActorHuman); err != nil {
		t.Fatal(err)
	}
	if got := countType(t, s, store.TypeAttentionReported); got != 1 {
		t.Fatalf("attention.reported = %d, want 1", got)
	}
	out, err = run(ctx, s, cur, store.ActorHuman, []string{m.Locator}, render.NoPrecondition)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Opened || out.Reasserted {
		t.Fatalf("outcome = %+v", out)
	}
	if countType(t, s, store.TypeAttentionReported) != 1 || countType(t, s, store.TypeCursorMoved) != 1 {
		t.Fatal("locator form changed attention events")
	}
}

func TestWriteReportsAttention(t *testing.T) {
	base := render.Result{DispatchID: "D", ScratchDir: "/s", Opened: true, Rendered: []string{"feature-work"}, GeneratedFiles: []string{"/g/a.md", "/g/b.md"}}
	var buf bytes.Buffer
	human := func(o outcome) string {
		buf.Reset()
		if err := write(&buf, false, false, o); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	jsonOut := func(o outcome) string {
		buf.Reset()
		if err := write(&buf, true, false, o); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if got, want := human(outcome{Result: base, CursorSet: "feature-work"}),
		"opened dispatch D (scratch dir /s)\nset cursor to feature-work (this worktree had no cursor)\nrendered 1 matter(s)\nwrote 2 file(s)\n"; got != want {
		t.Fatalf("cursor set: %q", got)
	}
	if got, want := human(outcome{Result: base, Reasserted: true, Revision: 4}),
		"opened dispatch D (scratch dir /s)\nre-sent attention report for the cursor (revision 4)\nrendered 1 matter(s)\nwrote 2 file(s)\n"; got != want {
		t.Fatalf("re-sent: %q", got)
	}
	if got, want := human(outcome{Result: base}),
		"opened dispatch D (scratch dir /s)\nrendered 1 matter(s)\nwrote 2 file(s)\n"; got != want {
		t.Fatalf("nothing: %q", got)
	}
	raw := jsonOut(outcome{Result: base, CursorSet: "feature-work"})
	if !strings.Contains(raw, `"cursorSet":"feature-work"`) || strings.Contains(raw, "attentionReasserted") {
		t.Fatalf("json cursor set: %s", raw)
	}
	r, g, c := strings.Index(raw, `"rendered"`), strings.Index(raw, `"generatedFiles"`), strings.Index(raw, `"cursorSet"`)
	if r >= g || g >= c {
		t.Fatalf("json field order: %s", raw)
	}
	raw = jsonOut(outcome{Result: base, Reasserted: true, Revision: 4})
	if !strings.Contains(raw, `"attentionReasserted":true`) || strings.Contains(raw, "cursorSet") {
		t.Fatalf("json re-sent: %s", raw)
	}
	raw = jsonOut(outcome{Result: base})
	if strings.Contains(raw, "cursorSet") || strings.Contains(raw, "attentionReasserted") {
		t.Fatalf("json nothing: %s", raw)
	}
}
