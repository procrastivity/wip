package clone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/guards"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/surface"
	"github.com/procrastivity/wip/internal/tiers"
	"github.com/procrastivity/wip/internal/wiperr"
)

// PrunableWorktreeCode is doctor's advisory for a recorded worktree git no
// longer has, which `wip plumbing clone prune` would act on.
const PrunableWorktreeCode = "advisory.prunable-worktree"

// PruneEntry is one worktree prune acts on (or, under --dry-run, would).
type PruneEntry struct {
	Worktree      string `json:"worktree"`
	Name          string `json:"name"`
	Detach        bool   `json:"detach"`                  // a worktree.detached is (would be) recorded
	ClearedCursor string `json:"clearedCursor,omitempty"` // the node its cursor pointed at
}

// PruneResult is prune's whole output.
type PruneResult struct {
	Repo       string       `json:"repo"`
	Clone      string       `json:"clone"`
	CloneLabel string       `json:"cloneLabel"`
	DryRun     bool         `json:"dryRun"`
	Worktrees  []PruneEntry `json:"worktrees"` // never nil
}

// worktreeLiveness is step-02's git liveness read, held in a var so tests can
// substitute it.
var worktreeLiveness = tiers.GoneWorktrees

// PlanPrune lists what prune would do for clone, reading only. Detached rows
// stay in WorktreesOfClone, so a row already detached is skipped unless its
// cursor is set again (a reused name used before `wip init`). The main
// worktree is never a candidate. Unknown liveness plans nothing.
func PlanPrune(ctx context.Context, v store.View, clone store.Clone) ([]PruneEntry, tiers.WorktreeLiveness, error) {
	live, err := worktreeLiveness(ctx, v, clone)
	if err != nil {
		return nil, live, err
	}
	entries := []PruneEntry{}
	if !live.Known {
		return entries, live, nil
	}
	wts, err := v.WorktreesOfClone(ctx, clone.ID)
	if err != nil {
		return nil, live, err
	}
	for _, wt := range wts {
		if wt.Name == "" || !live.IsGone(wt.ID) {
			continue
		}
		detached, err := v.WorktreeDetached(ctx, wt.ID)
		if err != nil {
			return nil, live, err
		}
		node, set, err := v.Cursor(ctx, clone.ID, wt.ID)
		if err != nil {
			return nil, live, err
		}
		if detached && !set {
			continue
		}
		e := PruneEntry{Worktree: wt.ID, Name: wt.Name, Detach: !detached}
		if set {
			e.ClearedCursor = node
		}
		entries = append(entries, e)
	}
	return entries, live, nil
}

// Prune implements `wip plumbing clone prune` for one clone of this host.
func Prune(ctx context.Context, s *store.Store, actor store.Actor, clone store.Clone, dryRun bool) (PruneResult, error) {
	entries, live, err := PlanPrune(ctx, s.View, clone)
	if err != nil {
		return PruneResult{}, err
	}
	if !live.Known {
		return PruneResult{}, wiperr.New("refusal.worktree-liveness-unknown",
			fmt.Sprintf("refused — wip could not read git's worktree list for clone %q (%s); nothing was pruned", clone.Label, live.Reason))
	}
	repo, err := s.Repo(ctx, clone.Repo)
	if err != nil {
		return PruneResult{}, err
	}
	res := PruneResult{Repo: repo.ID, Clone: clone.ID, CloneLabel: clone.Label, DryRun: dryRun, Worktrees: entries}
	if dryRun || len(entries) == 0 {
		return res, nil
	}

	req := store.Request{Actor: actor, Env: store.Env{Repo: repo.ID, Clone: clone.ID}}
	applied := []PruneEntry{}
	_, err = s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		applied = applied[:0]
		var drafts []store.Draft
		for _, e := range entries {
			// Re-read inside the transaction: idempotent under a racing prune.
			detached, err := tx.WorktreeDetached(ctx, e.Worktree)
			if err != nil {
				return nil, err
			}
			node, set, err := tx.Cursor(ctx, clone.ID, e.Worktree)
			if err != nil {
				return nil, err
			}
			if detached && !set {
				continue
			}
			out := PruneEntry{Worktree: e.Worktree, Name: e.Name}
			// Cause 0 is the command's origin, the store's form for events with
			// no causal relation to an earlier draft. An already-detached entry
			// has no detach of its own to point at, so its cursor.moved stays at
			// the origin; only an entry with its own detach draft chains to it.
			cause := 0
			if !detached {
				cause = len(drafts)
				drafts = append(drafts, store.Draft{
					Type: store.TypeWorktreeDetached, Subject: e.Worktree,
					Payload: store.WorktreeDetached{Clone: clone.ID},
				})
				out.Detach = true
			}
			if set {
				// Env names the detached worktree, so the attention.reported that
				// Commit appends for this cursor.moved clears *its* report — the
				// fact that syncs to peers.
				env := store.Env{Repo: repo.ID, Clone: clone.ID, Worktree: e.Worktree}
				drafts = append(drafts, store.Draft{
					Type: store.TypeCursorMoved, Subject: e.Worktree, Env: &env,
					Cause: cause, Payload: store.CursorMoved{Node: "", Previous: node},
				})
				out.ClearedCursor = node
			}
			applied = append(applied, out)
		}
		return drafts, nil
	})
	if errors.Is(err, store.ErrNoEvent) {
		applied, err = []PruneEntry{}, nil
	}
	if err != nil {
		return PruneResult{}, err
	}
	res.Worktrees = applied
	return res, nil
}

// PrunableFindings is doctor's read: one advisory per worktree prune would act
// on. Unknown liveness reports nothing (doctor never guesses).
func PrunableFindings(ctx context.Context, v store.View, clone store.Clone) ([]guards.Finding, error) {
	entries, live, err := PlanPrune(ctx, v, clone)
	if err != nil {
		return nil, err
	}
	if !live.Known {
		return nil, nil
	}
	var out []guards.Finding
	for _, e := range entries {
		var msg string
		if e.Detach {
			suffix := ""
			if e.ClearedCursor != "" {
				suffix = " and clear its cursor"
			}
			msg = fmt.Sprintf("worktree %q (%s) of clone %q is gone from git; run `wip plumbing clone prune` to detach it%s", e.Name, e.Worktree, clone.Label, suffix)
		} else {
			msg = fmt.Sprintf("worktree %q (%s) of clone %q is detached but still has a cursor; run `wip plumbing clone prune` to clear it", e.Name, e.Worktree, clone.Label)
		}
		out = append(out, guards.Finding{Code: PrunableWorktreeCode, Message: msg})
	}
	return out, nil
}

func pruneCommand(streams *iostreams.Streams) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "detach this clone's worktrees that git no longer has, and clear their cursors",
		Args:  cobra.NoArgs,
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

			actor := store.ActorFor(flags.AsRole)
			// --dry-run writes nothing: ResolveCurrentClone may commit
			// repo.key-adopted, so a dry run uses the read-only lookup.
			resolve := tiers.ResolveCurrentClone
			if dryRun {
				resolve = func(ctx context.Context, s *store.Store, _ store.Actor, dir string) (store.Clone, bool, error) {
					return tiers.LookupCurrentClone(ctx, s.View, dir)
				}
			}
			clone, found, err := resolve(cmd.Context(), s, actor, dir)
			if err != nil {
				return err
			}
			if !found {
				return wiperr.New("refusal.unknown-clone",
					"refused — this clone is unknown to wip; run `wip init` here first (a write; if you cannot run it, ask the user)")
			}
			res, err := Prune(cmd.Context(), s, actor, clone, dryRun)
			if err != nil {
				return err
			}

			if flags.JSON {
				b, err := json.Marshal(res)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(streams.Out, string(b))
				return err
			}

			if len(res.Worktrees) == 0 {
				_, err = fmt.Fprintf(streams.Out, "nothing to prune in clone %q: no deleted worktree is left to detach\n", res.CloneLabel)
				return err
			}
			for _, e := range res.Worktrees {
				var verb string
				switch {
				case e.Detach && dryRun:
					verb = "would detach"
				case e.Detach:
					verb = "detached"
				case dryRun:
					verb = "would clear the cursor of"
				default:
					verb = "cleared the cursor of"
				}
				line := fmt.Sprintf("%s worktree %q (%s)", verb, e.Name, e.Worktree)
				switch {
				case e.Detach && e.ClearedCursor != "" && dryRun:
					line += fmt.Sprintf("; would clear cursor (was %s)", e.ClearedCursor)
				case e.Detach && e.ClearedCursor != "":
					line += fmt.Sprintf("; cleared cursor (was %s)", e.ClearedCursor)
				case !e.Detach:
					line += fmt.Sprintf(" (was %s)", e.ClearedCursor)
				}
				if _, err := fmt.Fprintln(streams.Out, line); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what prune would do; write nothing")
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}
