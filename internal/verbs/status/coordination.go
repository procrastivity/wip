package status

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/readsurface"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/tiers"
)

// clock is the read clock for attention ages and the sealed-recency window.
// Tests in this package replace it; production reads the wall clock once per
// status run.
var clock = time.Now

// hereContext is where status runs, as far as it can tell. Scoped is false
// in the host-wide case (outside any known Clone). Clone, Worktree and Name
// are empty when the current worktree is not resolvable (host-wide, or a
// linked worktree nobody ran `wip init` in).
type hereContext struct {
	Scoped   bool
	Clone    string
	Worktree string
	// Name is the current worktree's display name, "main" for the main
	// worktree — the same rule attention reports use for their Name.
	Name string
}

// attentionRow is one classified attention report with its target node
// resolved for display.
type attentionRow struct {
	store.ReportedAttentionDetail
	// Target is the display locator of Node, the raw node ID when this store
	// cannot address it (removed or unknown), or "" when the row has no node.
	Target string
	// Checked is true when git liveness ran for this row's Clone, so a false
	// Gone means "git still has this worktree", not "nobody looked".
	Checked bool
}

// repoAttention is one Repo's coordination as status renders it. gatherStatus
// reads it once per Repo, and every human view and --json share it, so the
// rows are classified with one clock and one liveness answer.
type repoAttention struct {
	// Coordination is CoordinationFor's result, unchanged; --json emits it.
	Coordination store.RepoCoordination
	// Rows is Coordination.ReportedAttention, same order, targets resolved.
	Rows []attentionRow
	// Here is where status runs; HereTarget is the display locator of the
	// current worktree's cursor node ("" when no cursor is set).
	Here       hereContext
	HereTarget string
}

// attentionByRepo reads coordination for every Repo the view renders. Only
// the Repo-scoped case passes a current worktree and runs git liveness: the
// host-wide case has no current Clone and stays cheap.
func attentionByRepo(ctx context.Context, v store.View, view tiers.StatusView, here hereContext, cursorNode string, now time.Time) (map[string]repoAttention, error) {
	out := map[string]repoAttention{}
	if view.HostWide {
		for _, rs := range view.Repos {
			a, err := loadAttention(ctx, v, rs.Repo.ID, store.CoordinationOptions{Now: now}, nil, hereContext{}, "")
			if err != nil {
				return nil, err
			}
			out[rs.Repo.ID] = a
		}
		return out, nil
	}
	repo := view.Repo.Repo.ID
	gone, checked := liveness(ctx, v, repo)
	opts := store.CoordinationOptions{Clone: here.Clone, Worktree: here.Worktree, Now: now, Gone: gone}
	a, err := loadAttention(ctx, v, repo, opts, checked, here, cursorNode)
	if err != nil {
		return nil, err
	}
	out[repo] = a
	return out, nil
}

// liveness asks git, read-only, which of this host's recorded worktrees that
// carry an attention row in repo are deleted. It checks only Clones named by
// a row from this store's own location: the clones table carries no
// location, so a peer's clone path must never be probed here. It is best
// effort and never fails status: a Clone whose check cannot run, or fails,
// marks nothing gone and is left out of checked.
func liveness(ctx context.Context, v store.View, repo string) (gone, checked map[string]bool) {
	gone, checked = map[string]bool{}, map[string]bool{}
	reports, err := v.ReportedAttention(ctx, repo)
	if err != nil || len(reports) == 0 {
		return gone, checked
	}
	loc, err := v.Location(ctx)
	if err != nil {
		return gone, checked
	}
	tried := map[string]bool{}
	for _, r := range reports {
		if r.Location.ID != loc.ID || tried[r.Clone] {
			continue
		}
		tried[r.Clone] = true
		clone, err := v.Clone(ctx, r.Clone)
		if err != nil {
			continue
		}
		l, err := tiers.GoneWorktrees(ctx, v, clone)
		if err != nil || !l.Known {
			continue
		}
		checked[clone.ID] = true
		for id := range l.Gone {
			gone[id] = true
		}
	}
	return gone, checked
}

func loadAttention(ctx context.Context, v store.View, repo string, opts store.CoordinationOptions, checked map[string]bool, here hereContext, cursorNode string) (repoAttention, error) {
	c, err := v.CoordinationFor(ctx, repo, opts)
	if err != nil {
		return repoAttention{}, err
	}
	a := repoAttention{Coordination: c, Here: here}
	if cursorNode != "" {
		a.HereTarget = nodeTarget(ctx, v, cursorNode)
	}
	for _, d := range c.ReportedAttention {
		row := attentionRow{ReportedAttentionDetail: d, Checked: d.Local && checked[d.Clone]}
		if d.Node != "" {
			row.Target = nodeTarget(ctx, v, d.Node)
		}
		a.Rows = append(a.Rows, row)
	}
	return a, nil
}

// nodeTarget is a node's display locator (readsurface.Address), or its raw
// ID when this store cannot address it. Orientation is best effort: an
// unresolvable node is never a status failure.
func nodeTarget(ctx context.Context, v store.View, id string) string {
	n, err := v.Node(ctx, id)
	if err != nil {
		return id
	}
	addr, _, err := readsurface.Address(ctx, v, n)
	if err != nil {
		return id
	}
	return addr
}

// renderCoordination writes one Repo's coordination block and returns the
// digest footer fragment for the attention rows it hid ("" when none, and
// always "" when full).
func renderCoordination(streams *iostreams.Streams, a repoAttention, full bool) (string, error) {
	lines, hidden := coordinationLines(a, full)
	for _, l := range lines {
		if _, err := fmt.Fprintln(streams.Out, l); err != nil {
			return "", err
		}
	}
	return hidden, nil
}

// coordinationLines is the pure render of one Repo's coordination block.
//
// A Repo with no ownership facts and no attention reports prints nothing,
// which leaves stores with no coordination history unchanged. Otherwise the
// block is: the Here line (Repo-scoped runs only), ownership, the attention
// rows, then warnings.
//
// full lists every attention row, the here row included, with class, state,
// location and age. The digest (full false) lists only active and
// awaiting-gates rows, never the here row (the Here line covers it), and
// counts the rest in the returned footer fragment. A row that produces a
// warning is not counted: the warning already shows it. Both views print the
// same warnings.
func coordinationLines(a repoAttention, full bool) ([]string, string) {
	c := a.Coordination
	if len(c.Matters) == 0 && len(a.Rows) == 0 {
		return nil, ""
	}
	var lines []string
	if a.Here.Scoped {
		lines = append(lines, "  Here: "+hereText(a))
	}
	for _, m := range c.Matters {
		lines = append(lines, fmt.Sprintf("  Ownership %s: %s", m.Matter, m.State))
		for _, claim := range m.Claims {
			lines = append(lines, "    "+claim.Display())
		}
		for _, w := range m.DispatchWarnings {
			lines = append(lines, fmt.Sprintf("    warning: dispatch %s: %s", w.Dispatch, w.Warning))
		}
	}
	var shown, warnings []string
	hidden := map[store.AttentionClass]int{}
	for _, r := range a.Rows {
		w := rowWarning(r)
		if w != "" {
			warnings = append(warnings, w)
		}
		switch {
		case full:
			shown = append(shown, "    "+fullRowText(r))
		case r.Class == store.AttentionActive || r.Class == store.AttentionAwaitingGates:
			shown = append(shown, "    "+digestRowText(r))
		case r.Class == store.AttentionHere || w != "":
			// The Here line, or the warning, already shows this row.
		default:
			hidden[r.Class]++
		}
	}
	switch {
	case len(shown) > 0:
		lines = append(lines, "  Reported attention (not live activity):")
		lines = append(lines, shown...)
	case full:
		lines = append(lines, "  No attention report received")
	}
	lines = append(lines, warnings...)
	return lines, hiddenSummary(hidden)
}

// hereText is the Here line's value: the current worktree and where its
// cursor points.
func hereText(a repoAttention) string {
	switch {
	case a.Here.Name == "":
		return "no cursor"
	case a.HereTarget == "":
		return a.Here.Name + " · no cursor"
	}
	return a.Here.Name + " → " + a.HereTarget
}

// finishedState reports whether a row's State says its cursor points at
// finished work. A cleared cursor points at nothing, so it is not finished
// work.
func finishedState(state string) bool {
	return state == "sealed" || state == "canceled" || state == "removed"
}

// abandoned reports whether a row is a deleted local worktree whose cursor
// still points at unfinished work.
func abandoned(r attentionRow) bool {
	return r.Class == store.AttentionGone && (r.State == "reported" || r.State == "awaiting-gates")
}

// rowWarning is the warning line for one row, or "" when the row needs none.
//
//   - The current worktree's cursor on finished work.
//   - Another local worktree, known to git still, with its cursor on finished
//     work. "Known to git" needs liveness to have run for its Clone; without
//     it a deleted worktree would get advice it cannot take.
//   - A deleted local worktree with its cursor on unfinished work.
func rowWarning(r attentionRow) string {
	switch {
	case r.Class == store.AttentionHere && finishedState(r.State):
		return fmt.Sprintf("  warning: here: cursor on finished work (%s is %s) — wip plumbing next --set|--clear", r.Target, r.State)
	case r.Local && r.Checked && !r.Gone && finishedState(r.State):
		return fmt.Sprintf("  warning: %s: cursor on finished work (%s is %s) — wip plumbing next --set|--clear in that worktree", r.Name, r.Target, r.State)
	case r.Local && abandoned(r):
		return fmt.Sprintf("  warning: %s: worktree deleted with unfinished work (%s) — wip plumbing clone prune", r.Name, r.Target)
	}
	return ""
}

// digestRowText is one digest row: worktree, its location when it is not
// this one, target, pending gates, age, and the reporter when the row comes
// from another location. Local rows name no person: this store's own
// reports are this host's, and the digest has no room for the obvious.
func digestRowText(r attentionRow) string {
	s := r.Name
	if !r.Local {
		s += " @ " + r.Location.Label
	}
	s += " → " + r.Target
	if r.Class == store.AttentionAwaitingGates {
		s += " · awaiting gates: " + gateNames(r.PendingGates)
	}
	if age := ago(r.AgeSeconds); age != "" {
		s += " · " + age
	}
	if !r.Local {
		if p := person(r); p != "" {
			s += " · " + p
		}
	}
	return s
}

// fullRowText is one --full row: worktree and location, class, state,
// target, pending gates, a gone mark (when the class does not already say
// it), age, and the reporter.
func fullRowText(r attentionRow) string {
	s := fmt.Sprintf("%s @ %s [%s] · %s · %s", r.Name, r.Location.Label, shortID(r.Location.ID), r.Class, r.State)
	if r.Target != "" {
		s += " → " + r.Target
	}
	if len(r.PendingGates) > 0 {
		s += " · pending gates: " + gateNames(r.PendingGates)
	}
	if r.Gone && r.Class != store.AttentionGone {
		s += " · worktree deleted"
	}
	if age := ago(r.AgeSeconds); age != "" {
		s += " · " + age
	}
	switch p := person(r); {
	case p != "":
		s += " · " + p
	case !r.Local:
		s += " · unverified reporter"
	}
	return s
}

func person(r attentionRow) string {
	if len(r.People) == 0 {
		return ""
	}
	return fmt.Sprintf("account %s at %s", r.People[0].Account, r.People[0].Service)
}

// gateNames lists pending gate names once each, in first-seen order.
func gateNames(gates []store.PendingGate) string {
	seen := map[string]bool{}
	var names []string
	for _, g := range gates {
		if !seen[g.Gate] {
			seen[g.Gate] = true
			names = append(names, g.Gate)
		}
	}
	return strings.Join(names, ", ")
}

func shortID(id string) string {
	return id[:min(8, len(id))]
}

// ago renders an age in seconds as "just now", "12m ago", "3h ago" or
// "2d ago"; "" when the row has no age.
func ago(seconds *int64) string {
	if seconds == nil {
		return ""
	}
	s := *seconds
	switch {
	case s < 60:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%dm ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%dh ago", s/3600)
	}
	return fmt.Sprintf("%dd ago", s/86400)
}

// hiddenSummary is the digest footer fragment for the attention rows it hid:
// "7 ended attention reports" for one class, "9 hidden attention reports
// (7 ended, 1 stale, 1 unresolved)" for several.
func hiddenSummary(counts map[store.AttentionClass]int) string {
	total := 0
	var parts []string
	for _, class := range []store.AttentionClass{store.AttentionEnded, store.AttentionStale, store.AttentionUnresolved, store.AttentionGone} {
		if n := counts[class]; n > 0 {
			total += n
			parts = append(parts, fmt.Sprintf("%d %s", n, class))
		}
	}
	noun := "attention reports"
	if total == 1 {
		noun = "attention report"
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0] + " " + noun
	}
	return fmt.Sprintf("%d hidden %s (%s)", total, noun, strings.Join(parts, ", "))
}
