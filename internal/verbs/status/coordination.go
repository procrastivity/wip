package status

import (
	"context"
	"fmt"
	"sort"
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
	// OtherClone names the row's Clone (its label, else its ID) when that is
	// not the Clone status runs in; "" for the current Clone. `clone prune`
	// acts only on the Clone it runs in, so advice about another Clone's
	// worktree must name it.
	OtherClone string
	// Detached is true for a local row whose Worktree `clone prune` detached.
	Detached bool
	// Attached is true when the row attends an in-progress node, so the
	// digest shows it on that node's line instead of in the rows block.
	Attached bool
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
	// Attending lists, for every in-progress node of the Repo, who attends
	// it (attachAttending); an empty list is "nobody". Annotated names the
	// in-progress rows the human views annotate: those with no in-progress
	// ancestor — the Matters, in practice. Both are nil when status did not
	// compute attendance.
	Attending map[string][]attender
	Annotated map[string]bool
}

// attender is one worktree attending an in-progress node: through a
// classified attention row (Class here, active or awaiting-gates), through an
// open Matter dispatch on this host (Dispatch), or both.
type attender struct {
	Location store.Location
	Clone    string
	Worktree string
	Name     string
	Local    bool
	Here     bool
	// Class is the attention row's class; "" when only a dispatch attends.
	Class store.AttentionClass
	// Dispatch is the open Matter dispatch's ID; "" when none attends.
	Dispatch   string
	AgeSeconds *int64
}

// maxAttenders is how many attenders one in-progress line names before it
// folds the rest into "+N more".
const maxAttenders = 3

// attentionByRepo reads coordination for every Repo the view renders, and
// works out who attends each Repo's in-progress nodes. Only the Repo-scoped
// case passes a current worktree and runs git liveness: the host-wide case
// has no current Clone and stays cheap.
func attentionByRepo(ctx context.Context, v store.View, view tiers.StatusView, content map[string]readsurface.RepoContent, here hereContext, cursorNode string, now time.Time) (map[string]repoAttention, error) {
	out := map[string]repoAttention{}
	if view.HostWide {
		for _, rs := range view.Repos {
			dispatches, err := v.OpenMatterDispatches(ctx, rs.Repo.ID)
			if err != nil {
				return nil, err
			}
			a, err := loadAttention(ctx, v, rs.Repo.ID, store.CoordinationOptions{Now: now}, nil, hereContext{}, "")
			if err != nil {
				return nil, err
			}
			out[rs.Repo.ID] = attend(ctx, v, a, content[rs.Repo.ID].InProgress, dispatches, nil, nil, "")
		}
		return out, nil
	}
	repo := view.Repo.Repo.ID
	dispatches, err := v.OpenMatterDispatches(ctx, repo)
	if err != nil {
		return nil, err
	}
	gone, checked := liveness(ctx, v, repo, dispatches)
	opts := store.CoordinationOptions{Clone: here.Clone, Worktree: here.Worktree, Now: now, Gone: gone}
	a, err := loadAttention(ctx, v, repo, opts, checked, here, cursorNode)
	if err != nil {
		return nil, err
	}
	out[repo] = attend(ctx, v, a, content[repo].InProgress, dispatches, gone, checked, cursorNode)
	return out, nil
}

// liveness asks git, read-only, which of this host's recorded worktrees that
// carry an attention row or an open Matter dispatch in repo are deleted. It
// checks only Clones named by a row from this store's own location, or by a
// dispatch (dispatches never travel): the clones table carries no location,
// so a peer's clone path must never be probed here. It is best effort and
// never fails status: a Clone whose check cannot run, or fails, marks
// nothing gone and is left out of checked.
func liveness(ctx context.Context, v store.View, repo string, dispatches []store.OpenMatterDispatch) (gone, checked map[string]bool) {
	gone, checked = map[string]bool{}, map[string]bool{}
	var clones []string
	for _, d := range dispatches {
		clones = append(clones, d.Clone)
	}
	if reports, err := v.ReportedAttention(ctx, repo); err == nil && len(reports) > 0 {
		if loc, err := v.Location(ctx); err == nil {
			for _, r := range reports {
				if r.Location.ID == loc.ID {
					clones = append(clones, r.Clone)
				}
			}
		}
	}
	tried := map[string]bool{}
	for _, id := range clones {
		if tried[id] {
			continue
		}
		tried[id] = true
		clone, err := v.Clone(ctx, id)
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
	labels := map[string]string{}
	for _, d := range c.ReportedAttention {
		row := attentionRow{ReportedAttentionDetail: d, Checked: d.Local && checked[d.Clone]}
		if d.Local && d.Clone != here.Clone {
			label, ok := labels[d.Clone]
			if !ok {
				label = d.Clone
				if cl, err := v.Clone(ctx, d.Clone); err == nil && cl.Label != "" {
					label = cl.Label
				}
				labels[d.Clone] = label
			}
			row.OtherClone = label
		}
		if d.Node != "" {
			row.Target = nodeTarget(ctx, v, d.Node)
		}
		if d.Local {
			// Best effort, like every orientation read: an unreadable mark
			// leaves the row counted as before.
			row.Detached, _ = v.WorktreeDetached(ctx, d.Worktree)
		}
		a.Rows = append(a.Rows, row)
	}
	return a, nil
}

// attend fills a.Attending, a.Annotated and the rows' Attached marks for one
// Repo's in-progress nodes. It reads the node tree (ancestors of every
// attended node) and this store's location; the attachment rules are
// attachAttending's.
//
// An open Matter dispatch attends its Matter unless git liveness found the
// worktree deleted, or `clone prune` detached it and liveness cannot vouch
// that git still lists it (a detached name reused before `wip init` is live). cursorNode covers
// a current worktree whose cursor predates attention reports (no here row):
// it attends when its node is still live (planned or in progress). Like
// every orientation read here it is best effort and never fails status.
func attend(ctx context.Context, v store.View, a repoAttention, inProgress []store.Node, dispatches []store.OpenMatterDispatch, gone, checked map[string]bool, cursorNode string) repoAttention {
	if len(inProgress) == 0 {
		return a
	}
	// Only dispatch attenders carry loc, and they are local, so no line
	// prints its label: an unreadable location costs nothing visible.
	loc, _ := v.Location(ctx)
	live := liveDispatches(dispatches, gone, checked)
	hereCursor := ""
	if cursorNode != "" && a.Here.Worktree != "" && !hasHereRow(a) {
		if n, err := v.Node(ctx, cursorNode); err == nil && (n.Lifecycle == store.Planned || n.Lifecycle == store.InProgress) {
			hereCursor = cursorNode
		}
	}
	cache := map[string][]string{}
	chain := func(id string) []string {
		if c, ok := cache[id]; ok {
			return c
		}
		var c []string
		for cur := id; cur != ""; {
			n, err := v.Node(ctx, cur)
			if err != nil {
				break
			}
			c = append(c, n.ID)
			cur = n.Parent
		}
		cache[id] = c
		return c
	}
	return attachAttending(a, inProgress, live, loc, hereCursor, chain)
}

// liveDispatches keeps the dispatches that still attend: those whose
// worktree git has not lost. A detached worktree stays out unless liveness
// ran for its Clone and git still lists it (a name reused before `wip init`).
func liveDispatches(dispatches []store.OpenMatterDispatch, gone, checked map[string]bool) []store.OpenMatterDispatch {
	var live []store.OpenMatterDispatch
	for _, d := range dispatches {
		if !gone[d.Worktree] && (!d.Detached || checked[d.Clone]) {
			live = append(live, d)
		}
	}
	return live
}

func hasHereRow(a repoAttention) bool {
	for _, r := range a.Rows {
		if r.Class == store.AttentionHere {
			return true
		}
	}
	return false
}

// attends reports whether a row is attention on live work: another
// worktree's active or awaiting-gates row, or the here row with its cursor on
// a live or awaiting-gates node. Stale, ended, gone and unresolved rows never
// attend.
func attends(r attentionRow) bool {
	switch r.Class {
	case store.AttentionActive, store.AttentionAwaitingGates:
		return true
	case store.AttentionHere:
		return r.State == "reported" || r.State == "awaiting-gates"
	}
	return false
}

// attachAttending is the pure attachment of attention to in-progress work.
// A worktree attends an in-progress node when its attending row (attends)
// targets the node or a descendant of it — a cursor on a Step attends its
// Stage and its Matter — or when an open Matter dispatch in it names the
// node. One worktree attends a node once, whatever brought it. chain(id) is
// id followed by its ancestors, nearest first; loc is this store's location;
// hereCursor, when set, is the current worktree's cursor node standing in for
// a missing here row.
//
// Every in-progress node gets an Attending entry (empty: nobody attends).
// Annotated holds the in-progress nodes with no in-progress ancestor.
func attachAttending(a repoAttention, inProgress []store.Node, dispatches []store.OpenMatterDispatch, loc store.Location, hereCursor string, chain func(string) []string) repoAttention {
	ids := map[string]bool{}
	for _, n := range inProgress {
		ids[n.ID] = true
	}
	a.Attending = map[string][]attender{}
	a.Annotated = map[string]bool{}
	for _, n := range inProgress {
		a.Attending[n.ID] = []attender{}
		top := true
		for _, anc := range chain(n.ID) {
			if anc != n.ID && ids[anc] {
				top = false
				break
			}
		}
		if top {
			a.Annotated[n.ID] = true
		}
	}
	seen := map[string]map[string]int{} // node → attender key → index in Attending[node]
	add := func(node string, at attender) bool {
		if !ids[node] {
			return false
		}
		key := at.Location.ID + "/" + at.Clone + "/" + at.Worktree
		if seen[node] == nil {
			seen[node] = map[string]int{}
		}
		if i, ok := seen[node][key]; ok {
			prev := &a.Attending[node][i]
			if prev.Class == "" {
				prev.Class, prev.AgeSeconds = at.Class, at.AgeSeconds
			}
			if prev.Dispatch == "" {
				prev.Dispatch = at.Dispatch
			}
			return true
		}
		seen[node][key] = len(a.Attending[node])
		a.Attending[node] = append(a.Attending[node], at)
		return true
	}
	for i, r := range a.Rows {
		if !attends(r) || r.Node == "" {
			continue
		}
		at := attender{
			Location: r.Location, Clone: r.Clone, Worktree: r.Worktree, Name: r.Name,
			Local: r.Local, Here: r.Class == store.AttentionHere, Class: r.Class, AgeSeconds: r.AgeSeconds,
		}
		for _, node := range chain(r.Node) {
			if add(node, at) {
				a.Rows[i].Attached = true
			}
		}
	}
	if hereCursor != "" {
		at := attender{Location: loc, Clone: a.Here.Clone, Worktree: a.Here.Worktree, Name: a.Here.Name, Local: true, Here: true, Class: store.AttentionHere}
		for _, node := range chain(hereCursor) {
			add(node, at)
		}
	}
	for _, d := range dispatches {
		name := d.Name
		if name == "" {
			name = "main"
		}
		add(d.Matter, attender{
			Location: loc, Clone: d.Clone, Worktree: d.Worktree, Name: name, Local: true,
			Here: d.Clone == a.Here.Clone && d.Worktree == a.Here.Worktree, Dispatch: d.ID,
		})
	}
	for _, list := range a.Attending {
		sort.SliceStable(list, func(i, j int) bool { return attenderLess(list[i], list[j]) })
	}
	return a
}

// attenderLess orders attenders: here first, then this host's other
// worktrees, then other locations; by name, then location label.
func attenderLess(x, y attender) bool {
	rank := func(at attender) int {
		switch {
		case at.Here:
			return 0
		case at.Local:
			return 1
		}
		return 2
	}
	if rx, ry := rank(x), rank(y); rx != ry {
		return rx < ry
	}
	if x.Name != y.Name {
		return x.Name < y.Name
	}
	return x.Location.Label < y.Location.Label
}

// withAttending appends the attendance suffix to each annotated in-progress
// line. lines[i] renders nodes[i]. Lines of nodes status did not annotate are
// unchanged.
func withAttending(lines []string, nodes []store.Node, a repoAttention) []string {
	for i, n := range nodes {
		if a.Annotated[n.ID] && i < len(lines) {
			lines[i] += attendingText(a.Attending[n.ID])
		}
	}
	return lines
}

// attendingText is an in-progress line's attendance suffix:
// " · nobody attending", or up to maxAttenders attenders and "+N more".
func attendingText(list []attender) string {
	if len(list) == 0 {
		return " · nobody attending"
	}
	var parts []string
	for i, at := range list {
		if i == maxAttenders {
			parts = append(parts, fmt.Sprintf("+%d more", len(list)-maxAttenders))
			break
		}
		parts = append(parts, attenderText(at))
	}
	return " · " + strings.Join(parts, ", ")
}

// attenderText names one attender: "main (here)", "feature-x" for this
// host's other worktrees, "feature-x @ BSIMENSEN1 (3h ago)" for another
// location's, whose report is not live activity.
func attenderText(at attender) string {
	switch {
	case at.Here:
		return at.Name + " (here)"
	case at.Local:
		return at.Name
	}
	s := at.Name + " @ " + at.Location.Label
	if age := ago(at.AgeSeconds); age != "" {
		s += " (" + age + ")"
	}
	return s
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
// warning is not counted: the warning already shows it. A row Attached to an
// in-progress node is not listed: its node's line shows it. An ended row of
// a detached worktree is neither listed nor counted: `clone prune` already
// dealt with it, and counting it would grow the footer forever. Both views
// print the same warnings.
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
		case (r.Class == store.AttentionActive || r.Class == store.AttentionAwaitingGates) && !r.Attached:
			shown = append(shown, "    "+digestRowText(r))
		case r.Class == store.AttentionHere || w != "" || r.Attached:
			// The Here line, the warning, or an in-progress line already
			// shows this row.
		case r.Class == store.AttentionEnded && r.Detached:
			// Pruned: nothing left to do, and nothing to count.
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
		return fmt.Sprintf("  warning: %s%s: cursor on finished work (%s is %s) — wip plumbing next --set|--clear in that worktree", r.Name, inClone(r, " (clone %q)"), r.Target, r.State)
	case abandoned(r):
		return fmt.Sprintf("  warning: %s: worktree deleted with unfinished work (%s) — wip plumbing clone prune%s", r.Name, r.Target, inClone(r, " in clone %q"))
	}
	return ""
}

// inClone is format filled with the row's other Clone, or "" for a row of the
// current Clone.
func inClone(r attentionRow, format string) string {
	if r.OtherClone == "" {
		return ""
	}
	return fmt.Sprintf(format, r.OtherClone)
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
// target, pending gates, a detached mark (prune recorded the deletion) or
// else a gone mark (when the class does not already say it), age, and the
// reporter.
func fullRowText(r attentionRow) string {
	s := fmt.Sprintf("%s @ %s [%s] · %s · %s", r.Name, r.Location.Label, shortID(r.Location.ID), r.Class, r.State)
	if r.Target != "" {
		s += " → " + r.Target
	}
	if len(r.PendingGates) > 0 {
		s += " · pending gates: " + gateNames(r.PendingGates)
	}
	switch {
	case r.Detached:
		s += " · detached"
	case r.Gone && r.Class != store.AttentionGone:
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
	for _, class := range []store.AttentionClass{store.AttentionEnded, store.AttentionStale, store.AttentionUnresolved} {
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
