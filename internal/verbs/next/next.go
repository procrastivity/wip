// Package next implements `wip next` / `wip plumbing next` — read-surface's
// fusion of the personal cursor with the durable unblocked frontier (MODEL
// §1), producing vocabulary's five drafted outputs plus the choose-next
// case D67 makes first-class: forward-looking, never a defect, and answered
// by naming a target (`--set`) or explicitly leaving it open (`--clear`).
// The two spellings are D112's alias pair: one implementation, registered
// at both the top level and under the plumbing namespace.
package next

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/manifest"
	"github.com/procrastivity/wip/internal/readsurface"
	"github.com/procrastivity/wip/internal/render"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/surface"
	"github.com/procrastivity/wip/internal/tiers"
	waitingrender "github.com/procrastivity/wip/internal/verbs/waiting"
)

const canonicalCommandPath = "wip plumbing next"

// Command constructs `wip plumbing next` — the canonical member of the
// pair.
func Command(streams *iostreams.Streams) *cobra.Command { return command(streams, "") }

// AliasCommand constructs `wip next` — the same verb at its porcelain
// spelling (D112's alias pair): one implementation registered twice, with
// identical flags (--set/--clear), output, schema, and kind. The manifest
// records the porcelain member's `alias-of` pointing at the canonical
// plumbing name; projection keys on the plumbing tree, so only the
// canonical member reaches a skill table.
func AliasCommand(streams *iostreams.Streams) *cobra.Command { return command(streams, "next") }

func command(streams *iostreams.Streams, aliasOf string) *cobra.Command {
	var set string
	var clearCursor bool
	cmd := &cobra.Command{
		Use:   "next",
		Short: "the cursor fused with the unblocked frontier — what to work on next",
		Long: "Every node in the result carries its owning Matter's locator (matter) and " +
			"that Matter's generated directory (generatedDir, absolute) in JSON; the " +
			"current target's human output prints the same as a \"generated:\" line. A " +
			"printed Step address is not an accepted locator — pass the matter value " +
			"to other verbs. To read a Matter's record: wip plumbing refresh <matter>, " +
			"then read exactly the files it reports.",
		Args: canonicalNoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			flags := cliflags.FromContext(cmd.Context())

			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			s, err := tiers.OpenStore()
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()

			actor := store.ActorFor(cliflags.FromContext(cmd.Context()).AsRole)

			if set != "" {
				node, err := readsurface.SetCursor(cmd.Context(), s, actor, dir, set)
				if err != nil {
					return err
				}
				root, err := render.WorktreeRoot(cmd.Context(), dir)
				if err != nil {
					return err
				}
				return renderSet(cmd.Context(), streams, s.View, flags.JSON, node, root)
			}
			if clearCursor {
				previous, err := readsurface.ClearCursor(cmd.Context(), s, actor, dir)
				if err != nil {
					return err
				}
				return renderClear(streams, flags.JSON, previous)
			}

			// Root and the current Repo are resolved once per invocation
			// (§0 of the navigation contract) and threaded down to every
			// node-rendering site, rather than re-resolved per node.
			cur, err := render.ResolveCurrent(cmd.Context(), s, actor, dir)
			if err != nil {
				return err
			}

			// An open Run with a parallel frontier takes the display (the
			// ratified draft in parallelism-decisions.md): the full Ready
			// set, the cap, the available slots — never a selection, which
			// is the scheduler's alone. With one Ready node or no open Run,
			// the existing outputs stand unchanged.
			if handled, err := renderRunFrontier(cmd.Context(), streams, s, actor, dir, flags.JSON, cur.Root, cur.Repo.ID); handled || err != nil {
				return err
			}

			view, err := readsurface.Next(cmd.Context(), s, actor, dir)
			if err != nil {
				return err
			}
			if flags.JSON {
				return renderJSON(cmd.Context(), streams, s.View, view, cur.Repo.ID, cur.Root)
			}
			return renderHuman(cmd.Context(), streams, s.View, view, cur.Repo.ID, cur.Root)
		},
	}
	cmd.Flags().StringVar(&set, "set", "", "move the cursor to <locator>, emitting cursor.moved")
	cmd.Flags().BoolVar(&clearCursor, "clear", false, "clear the cursor — leave what's next undecided")
	cmd.MarkFlagsMutuallyExclusive("set", "clear")
	surface.Annotate(cmd, surface.Plumbing)
	if aliasOf != "" {
		manifest.SetAliasOf(cmd, "plumbing "+aliasOf)
	}
	return cmd
}

func canonicalNoArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unknown command %q for %q", args[0], canonicalCommandPath)
	}
	return nil
}

// SetCursor only returns a target in the current Repo, so both navigation fields apply.
func renderSet(ctx context.Context, streams *iostreams.Streams, v store.View, jsonMode bool, node store.Node, root string) error {
	address, _, err := readsurface.Address(ctx, v, node)
	if err != nil {
		return err
	}
	if jsonMode {
		matterLocator, err := ownerMatterLocator(ctx, v, node)
		if err != nil {
			return err
		}
		b, err := json.Marshal(struct {
			Node         string `json:"node"`
			Address      string `json:"address"`
			Matter       string `json:"matter"`
			GeneratedDir string `json:"generatedDir"`
		}{Node: node.ID, Address: address, Matter: matterLocator, GeneratedDir: generatedDirFor(root, matterLocator)})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(streams.Out, string(b))
		return err
	}
	_, err = fmt.Fprintf(streams.Out, "cursor set to %s\n", address)
	return err
}

// renderClear renders `wip next --clear` — the explicit "leave it open"
// write. previous is "" both when there was no cursor to clear (a no-op
// success, readsurface.ClearCursor's contract) and, in JSON mode, omitted
// entirely rather than printed as an empty string.
func renderClear(streams *iostreams.Streams, jsonMode bool, previous string) error {
	if jsonMode {
		b, err := json.Marshal(struct {
			Cleared  bool   `json:"cleared"`
			Previous string `json:"previous,omitempty"`
		}{Cleared: true, Previous: previous})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(streams.Out, string(b))
		return err
	}
	_, err := fmt.Fprintln(streams.Out, "cursor cleared — everything open")
	return err
}

// ---------------------------------------------------------------------------
// Human rendering — vocabulary's five drafted outputs, plus the choose-next case.
// ---------------------------------------------------------------------------

func renderHuman(ctx context.Context, streams *iostreams.Streams, v store.View, view readsurface.View, repo, root string) error {
	switch view.Kind {
	case readsurface.BareMatter:
		if _, err := fmt.Fprintf(streams.Out, "%-34s %s · %s\n  no plan — work it directly\n",
			view.Address, view.Node.Kind, view.Node.Lifecycle); err != nil {
			return err
		}
		if err := renderPendingHuman(ctx, streams, v, view.Pending); err != nil {
			return err
		}
		return renderGeneratedLine(ctx, streams, v, view.Node, repo, root)

	case readsurface.Positioned:
		if _, err := fmt.Fprintf(streams.Out, "%-34s %s · %s\n", view.Address, view.Node.Kind, view.Node.Lifecycle); err != nil {
			return err
		}
		if view.Stage != nil {
			if _, err := fmt.Fprintf(streams.Out, "  Stage: %s (%d of %d)\n", view.Stage.StageLocator, view.Stage.Index, view.Stage.Total); err != nil {
				return err
			}
		}
		bb, err := blockedBySummary(ctx, v, view.Unmet, view.Met)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(streams.Out, "  blocked-by: %s\n", bb); err != nil {
			return err
		}
		if err := renderPendingHuman(ctx, streams, v, view.Pending); err != nil {
			return err
		}
		return renderGeneratedLine(ctx, streams, v, view.Node, repo, root)

	case readsurface.NothingUnblocked:
		if _, err := fmt.Fprintln(streams.Out, "nothing unblocked"); err != nil {
			return err
		}
		if err := renderWaiting(ctx, streams, v, view.Waiting); err != nil {
			return err
		}
		_, err := fmt.Fprintln(streams.Out, "run `wip status` for the full working set")
		return err

	case readsurface.NoCursor:
		if _, err := fmt.Fprintf(streams.Out, "no cursor set for this clone — %d unblocked:\n", len(view.Candidates)); err != nil {
			return err
		}
		if err := printCandidates(ctx, streams, v, view.Candidates); err != nil {
			return err
		}
		_, err := fmt.Fprintln(streams.Out, "pick one: wip next --set <locator>")
		return err

	case readsurface.InProgressNoCursor:
		if _, err := fmt.Fprintf(streams.Out, "no cursor set for this clone — nothing planned, %d in progress:\n", len(view.InProgress)); err != nil {
			return err
		}
		if err := printCandidates(ctx, streams, v, view.InProgress); err != nil {
			return err
		}
		_, err := fmt.Fprintln(streams.Out, "pick one: wip next --set <locator>")
		return err

	case readsurface.EverythingSealed:
		if _, err := fmt.Fprintln(streams.Out, "nothing in progress or planned — every Matter sealed"); err != nil {
			return err
		}
		if view.BacklogCount > 0 {
			_, err := fmt.Fprintf(streams.Out, "Backlog holds %d unprocessed entries: wip plumbing backlog list\n", view.BacklogCount)
			return err
		}
		return nil

	case readsurface.ChooseNext:
		if view.EndedReason == "removed" {
			if _, err := fmt.Fprintln(streams.Out, "the cursor's target is removed — choose what's next"); err != nil {
				return err
			}
		} else {
			addr, _, err := readsurface.Address(ctx, v, view.Node)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(streams.Out, "%s is %s — choose what's next\n", addr, view.EndedReason); err != nil {
				return err
			}
			if err := renderGeneratedLine(ctx, streams, v, view.Node, repo, root); err != nil {
				return err
			}
		}
		if len(view.Candidates) == 0 {
			if _, err := fmt.Fprintln(streams.Out, "  nothing unblocked"); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(streams.Out, "%d unblocked:\n", len(view.Candidates)); err != nil {
				return err
			}
			if err := printCandidates(ctx, streams, v, view.Candidates); err != nil {
				return err
			}
		}
		if len(view.InProgress) > 0 {
			if _, err := fmt.Fprintf(streams.Out, "%d in progress:\n", len(view.InProgress)); err != nil {
				return err
			}
			if err := printCandidates(ctx, streams, v, view.InProgress); err != nil {
				return err
			}
		}
		if err := renderWaiting(ctx, streams, v, view.Waiting); err != nil {
			return err
		}
		_, err := fmt.Fprintln(streams.Out, "set the cursor: wip next --set <locator> — or leave it open: wip next --clear")
		return err

	default:
		return fmt.Errorf("next: unhandled view kind %d", view.Kind)
	}
}

func renderWaiting(ctx context.Context, streams *iostreams.Streams, v store.View, groups []readsurface.WaitingMatter) error {
	if len(groups) == 0 {
		return nil
	}
	lines, err := waitingrender.Lines(ctx, v, groups)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(streams.Out, "waiting:"); err != nil {
		return err
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(streams.Out, line); err != nil {
			return err
		}
	}
	return nil
}

func printCandidates(ctx context.Context, streams *iostreams.Streams, v store.View, nodes []store.Node) error {
	for _, n := range nodes {
		addr, _, err := readsurface.Address(ctx, v, n)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(streams.Out, "  %-22s %s · %s\n", addr, n.Kind, n.Lifecycle); err != nil {
			return err
		}
	}
	return nil
}

func blockedBySummary(ctx context.Context, v store.View, unmet, met []store.Node) (string, error) {
	if len(unmet) > 0 {
		names, err := addresses(ctx, v, unmet)
		if err != nil {
			return "", err
		}
		return joinComma(names), nil
	}
	if len(met) == 0 {
		return "none", nil
	}
	names, err := addresses(ctx, v, met)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("none (%s locally complete)", joinComma(names)), nil
}

func addresses(ctx context.Context, v store.View, nodes []store.Node) ([]string, error) {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		addr, _, err := readsurface.Address(ctx, v, n)
		if err != nil {
			return nil, err
		}
		out = append(out, addr)
	}
	return out, nil
}

func joinComma(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// ---------------------------------------------------------------------------
// JSON rendering
// ---------------------------------------------------------------------------

// nodeJSON is the shared per-node JSON shape — emitted at every render site
// in this package and in runfrontier.go's Run-frontier payload (the
// navigation contract's §2 convergence). matter and generatedDir are
// omitted together, and only for a node whose Repo differs from the
// resolved current Repo (for example, through an existing dependency
// or a cursor saved by an older binary):
// a foreign Matter's locator is ambiguous in this repo, and its
// generatedDir under this Root would be false.
type nodeJSON struct {
	ID           string `json:"id"`
	Address      string `json:"address"`
	Kind         string `json:"kind"`
	Lifecycle    string `json:"lifecycle"`
	Matter       string `json:"matter,omitempty"`
	GeneratedDir string `json:"generatedDir,omitempty"`
}

// ownerMatterLocator is the navigation contract's §0 "owning Matter" rule:
// n itself when n is a Matter, else the Matter n.Matter names.
func ownerMatterLocator(ctx context.Context, v store.View, n store.Node) (string, error) {
	if n.Kind == store.ScaleMatter {
		return n.Locator, nil
	}
	m, err := v.Node(ctx, n.Matter)
	if err != nil {
		return "", err
	}
	return m.Locator, nil
}

// generatedDirFor is the navigation contract's §0 generatedDir rule:
// <Root>/.wip/generated/<owning-matter-locator>, absolute (§1).
func generatedDirFor(root, matterLocator string) string {
	return filepath.Join(render.GeneratedDir(root), matterLocator)
}

// Older cursors can point outside this Repo. Like toNodeJSON, omit local
// navigation for those targets without hiding the cursor itself.
func renderGeneratedLine(ctx context.Context, streams *iostreams.Streams, v store.View, n store.Node, repo, root string) error {
	if n.Repo != repo {
		return nil
	}
	matterLocator, err := ownerMatterLocator(ctx, v, n)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(streams.Out, "  generated: %s (refresh: wip plumbing refresh %s)\n", generatedDirFor(root, matterLocator), matterLocator)
	return err
}

type pendingGateJSON struct {
	Name           string `json:"name"`
	Scale          string `json:"scale"`
	Relationship   string `json:"relationship"`
	Subject        string `json:"subject"`
	SubjectAddress string `json:"subjectAddress"`
}

func pendingGatesJSON(ctx context.Context, v store.View, pending []store.GateRequirement) ([]pendingGateJSON, error) {
	out := make([]pendingGateJSON, 0, len(pending))
	for _, requirement := range pending {
		address, _, err := readsurface.Address(ctx, v, requirement.Subject)
		if err != nil {
			return nil, err
		}
		out = append(out, pendingGateJSON{
			Name: requirement.Gate, Scale: string(requirement.Scale),
			Relationship: string(requirement.Relationship), Subject: requirement.Subject.ID,
			SubjectAddress: address,
		})
	}
	return out, nil
}

// toNodeJSON builds the shared node shape for n, populating matter and
// generatedDir when n belongs to repo (the resolved current Repo) and
// omitting both together otherwise (the foreign-repo carve-out on
// nodeJSON above).
func toNodeJSON(ctx context.Context, v store.View, n store.Node, repo, root string) (nodeJSON, error) {
	addr, _, err := readsurface.Address(ctx, v, n)
	if err != nil {
		return nodeJSON{}, err
	}
	j := nodeJSON{ID: n.ID, Address: addr, Kind: string(n.Kind), Lifecycle: string(n.Lifecycle)}
	if n.Repo != repo {
		return j, nil
	}
	matterLocator, err := ownerMatterLocator(ctx, v, n)
	if err != nil {
		return nodeJSON{}, err
	}
	j.Matter = matterLocator
	j.GeneratedDir = generatedDirFor(root, matterLocator)
	return j, nil
}

func toNodeJSONs(ctx context.Context, v store.View, nodes []store.Node, repo, root string) ([]nodeJSON, error) {
	out := make([]nodeJSON, 0, len(nodes))
	for _, n := range nodes {
		j, err := toNodeJSON(ctx, v, n, repo, root)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func renderJSON(ctx context.Context, streams *iostreams.Streams, v store.View, view readsurface.View, repo, root string) error {
	kind := map[readsurface.Kind]string{
		readsurface.BareMatter:         "bare-matter",
		readsurface.Positioned:         "positioned",
		readsurface.NothingUnblocked:   "nothing-unblocked",
		readsurface.NoCursor:           "no-cursor",
		readsurface.EverythingSealed:   "everything-sealed",
		readsurface.InProgressNoCursor: "in-progress-no-cursor",
		readsurface.ChooseNext:         "choose-next",
	}[view.Kind]

	payload := struct {
		Kind    string            `json:"kind"`
		Node    *nodeJSON         `json:"node,omitempty"`
		Stage   *stageJSON        `json:"stage,omitempty"`
		Unmet   []nodeJSON        `json:"unmet,omitempty"`
		Met     []nodeJSON        `json:"met,omitempty"`
		Reason  string            `json:"reason,omitempty"`
		Cand    []nodeJSON        `json:"candidates,omitempty"`
		Blocked []blockedJ        `json:"blocked,omitempty"`
		Backlog int               `json:"backlogUnprocessed,omitempty"`
		InProg  []nodeJSON        `json:"inProgress,omitempty"`
		Pending []pendingGateJSON `json:"pendingGates,omitempty"`
	}{Kind: kind, Reason: view.EndedReason, Backlog: view.BacklogCount}

	if view.Kind == readsurface.BareMatter || view.Kind == readsurface.Positioned ||
		(view.Kind == readsurface.ChooseNext && view.Node.ID != "") {
		n, err := toNodeJSON(ctx, v, view.Node, repo, root)
		if err != nil {
			return err
		}
		payload.Node = &n
	}
	if view.Stage != nil {
		payload.Stage = &stageJSON{Locator: view.Stage.StageLocator, Index: view.Stage.Index, Total: view.Stage.Total}
	}
	if view.Kind == readsurface.BareMatter || view.Kind == readsurface.Positioned {
		pending, err := pendingGatesJSON(ctx, v, view.Pending)
		if err != nil {
			return err
		}
		if len(pending) > 0 {
			payload.Pending = pending
		}
	}
	if view.Unmet != nil {
		u, err := toNodeJSONs(ctx, v, view.Unmet, repo, root)
		if err != nil {
			return err
		}
		payload.Unmet = u
	}
	if view.Met != nil {
		m, err := toNodeJSONs(ctx, v, view.Met, repo, root)
		if err != nil {
			return err
		}
		payload.Met = m
	}
	if view.Candidates != nil {
		c, err := toNodeJSONs(ctx, v, view.Candidates, repo, root)
		if err != nil {
			return err
		}
		payload.Cand = c
	}
	if view.InProgress != nil {
		p, err := toNodeJSONs(ctx, v, view.InProgress, repo, root)
		if err != nil {
			return err
		}
		payload.InProg = p
	}
	for _, b := range view.Blocked {
		n, err := toNodeJSON(ctx, v, b.Node, repo, root)
		if err != nil {
			return err
		}
		blockers, err := toNodeJSONs(ctx, v, b.Blockers, repo, root)
		if err != nil {
			return err
		}
		payload.Blocked = append(payload.Blocked, blockedJ{Node: n, BlockedBy: blockers})
	}

	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(streams.Out, string(b))
	return err
}

func renderPendingHuman(ctx context.Context, streams *iostreams.Streams, v store.View, pending []store.GateRequirement) error {
	if len(pending) == 0 {
		return nil
	}
	lines, err := pendingGateLines(ctx, v, pending)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(streams.Out, "  pending gates: "+joinComma(lines))
	return err
}

func pendingGateLines(ctx context.Context, v store.View, pending []store.GateRequirement) ([]string, error) {
	out := make([]string, 0, len(pending))
	for _, requirement := range pending {
		address, _, err := readsurface.Address(ctx, v, requirement.Subject)
		if err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s (%s on %s)", requirement.Gate, requirement.Relationship, address))
	}
	return out, nil
}

type stageJSON struct {
	Locator string `json:"locator"`
	Index   int    `json:"index"`
	Total   int    `json:"total"`
}

type blockedJ struct {
	Node      nodeJSON   `json:"node"`
	BlockedBy []nodeJSON `json:"blockedBy"`
}
