// Package refresh implements `wip plumbing refresh [locator]` — render-scratch's
// dual-purpose dispatch-open/re-render verb (step-02). With no locator it
// runs the eager path (step-05); with one, the on-demand path a sealed
// Matter needs to render at all.
package refresh

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/guards/trackedwip"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/readsurface"
	"github.com/procrastivity/wip/internal/render"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/surface"
	"github.com/procrastivity/wip/internal/tiers"
)

// Command constructs `wip plumbing refresh [locator]`.
func Command(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refresh [locator]",
		Short: "open or continue this worktree's dispatch, and (re-)render .wip/generated/",
		Long: "With no locator: open or continue this worktree's dispatch and re-render " +
			"every not-sealed Matter. With a locator: render that node's owning Matter " +
			"alone — the only way a sealed Matter renders. Either way the result names " +
			"the files actually written: generatedFiles in JSON (absolute paths, in " +
			"write order, beside the retained rendered locators); the human locator " +
			"form lists each file, the bare form prints \"wrote N file(s)\". Read those " +
			"files — never wip's database — for Matter content." +
			" When a bare refresh opens a new dispatch, it also reports this worktree's " +
			"attention: with no cursor row, it sets the cursor to the unfinished Matter " +
			"whose locator is this worktree's name, if there is one; with a cursor, it " +
			"re-sends that cursor's attention report; a cursor cleared with next --clear " +
			"stays cleared. The locator form never changes attention.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flags := cliflags.FromContext(cmd.Context())
			actor := store.ActorFor(flags.AsRole)

			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			s, err := tiers.OpenStore()
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()

			cur, err := render.ResolveCurrent(cmd.Context(), s, actor, dir)
			if err != nil {
				return err
			}

			out, err := run(cmd.Context(), s, cur, actor, args, trackedwip.RenderPrecondition)
			if err != nil {
				return err
			}
			return finish(streams, flags.JSON, len(args) == 1, out)
		},
	}
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

// outcome is one refresh: the render pass, plus what a bare refresh that
// opened a new dispatch did to this worktree's attention.
type outcome struct {
	render.Result
	// CursorSet is the locator of the Matter the cursor was set to; empty
	// when the cursor did not move.
	CursorSet string
	// Reasserted reports that the existing cursor's attention report was
	// re-sent, at Revision.
	Reasserted bool
	Revision   int64
	// AttentionError is why the attention step failed after the render
	// succeeded; empty when it ran clean.
	AttentionError string
}

// reportAttentionStep is the attention step run, a seam for tests.
var reportAttentionStep = reportAttention

// finish prints the outcome, then the attention warning on stderr when the
// attention step failed: attention is best effort, so refresh still exits 0.
func finish(streams *iostreams.Streams, jsonOut, located bool, out outcome) error {
	if err := write(streams.Out, jsonOut, located, out); err != nil {
		return err
	}
	if out.AttentionError != "" {
		_, err := fmt.Fprintf(streams.Err, "warning: attention not reported: %s\n", out.AttentionError)
		return err
	}
	return nil
}

// run is RunE without process setup (working directory, store path), so
// tests can drive it against a resolved Current.
func run(ctx context.Context, s *store.Store, cur render.Current, actor store.Actor, args []string, precondition render.Precondition) (outcome, error) {
	if len(args) == 1 {
		// The locator form is the read path for one Matter's record, sealed
		// included: reading a Matter is not attending to it.
		result, err := render.Render(ctx, s, cur, actor, args[0], precondition)
		return outcome{Result: result}, err
	}
	result, err := render.Refresh(ctx, s, cur, actor, precondition)
	if err != nil {
		return outcome{}, err
	}
	out := outcome{Result: result}
	if !result.Opened {
		return out, nil
	}
	// Best effort: the render succeeded and its files are on disk, so a
	// failed attention write is reported, not returned.
	reported, err := reportAttentionStep(ctx, s, cur, actor, out)
	if err != nil {
		out.AttentionError = err.Error()
		return out, nil
	}
	return reported, nil
}

// reportAttention runs after a bare refresh opened a new dispatch. It is its
// own commit, after dispatch.opened: render.OpenOrReuse owns that commit, and
// a refresh already spans several (dispatch.opened, render.performed). Each
// write below is atomic in itself; if it fails, the dispatch stays open with
// no attention reported. run treats the failure as best effort: it warns and
// still returns the render result.
func reportAttention(ctx context.Context, s *store.Store, cur render.Current, actor store.Actor, out outcome) (outcome, error) {
	rs := readsurface.Current{Repo: cur.Repo, Clone: cur.Clone, Worktree: cur.Worktree}
	node, exists, err := s.CursorRow(ctx, cur.Clone.ID, cur.Worktree.ID)
	if err != nil {
		return out, err
	}
	if exists && node == "" {
		// An explicit `next --clear`: respect it. No cursor, no attention.
		return out, nil
	}
	if exists {
		report, ok, err := s.ReassertAttention(ctx, store.Request{Actor: actor, Env: cur.Env()})
		if err != nil {
			return out, err
		}
		out.Reasserted, out.Revision = ok, report.Revision
		return out, nil
	}
	matter, found, err := worktreeMatter(ctx, s, cur)
	if err != nil || !found {
		return out, err
	}
	moved, err := readsurface.SetCursorIfAbsent(ctx, s, actor, rs, matter.ID)
	if err != nil {
		return out, err
	}
	if moved {
		out.CursorSet = matter.Locator
	}
	return out, nil
}

// worktreeMatter names the Matter this worktree is for: the live Matter in
// this Repo whose locator is the worktree's git name. The main worktree has
// no name and so no Matter. A Done or Canceled Matter never matches, so
// refresh never points the cursor at ended work.
func worktreeMatter(ctx context.Context, s *store.Store, cur render.Current) (store.Node, bool, error) {
	if cur.Worktree.Name == "" {
		return store.Node{}, false, nil
	}
	matters, err := s.Matters(ctx, cur.Repo.ID)
	if err != nil {
		return store.Node{}, false, err
	}
	for _, m := range matters {
		if m.Locator == cur.Worktree.Name && m.Lifecycle != store.Done && m.Lifecycle != store.Canceled {
			return m, true, nil
		}
	}
	return store.Node{}, false, nil
}

// write prints one refresh outcome. located is true for the locator form.
func write(w io.Writer, jsonOut, located bool, out outcome) error {
	result := out.Result
	if jsonOut {
		b, err := json.Marshal(struct {
			Dispatch            string   `json:"dispatch"`
			ScratchDir          string   `json:"scratchDir"`
			Opened              bool     `json:"opened"`
			Superseded          string   `json:"superseded,omitempty"`
			Rendered            []string `json:"rendered"`
			GeneratedFiles      []string `json:"generatedFiles"`
			CursorSet           string   `json:"cursorSet,omitempty"`
			AttentionReasserted bool     `json:"attentionReasserted,omitempty"`
			AttentionError      string   `json:"attentionError,omitempty"`
		}{
			Dispatch: result.DispatchID, ScratchDir: result.ScratchDir,
			Opened: result.Opened, Superseded: result.Superseded, Rendered: result.Rendered,
			GeneratedFiles: nonNil(result.GeneratedFiles),
			CursorSet:      out.CursorSet, AttentionReasserted: out.Reasserted,
			AttentionError: out.AttentionError,
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, string(b))
		return err
	}

	if result.Opened {
		if _, err := fmt.Fprintf(w, "opened dispatch %s (scratch dir %s)\n", result.DispatchID, result.ScratchDir); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "continuing dispatch %s (scratch dir %s)\n", result.DispatchID, result.ScratchDir); err != nil {
			return err
		}
	}
	// The attention line sits directly under the dispatch line, so the
	// summary lines below keep their place at the end of the output.
	if out.CursorSet != "" {
		if _, err := fmt.Fprintf(w, "set cursor to %s (this worktree had no cursor)\n", out.CursorSet); err != nil {
			return err
		}
	}
	if out.Reasserted {
		if _, err := fmt.Fprintf(w, "re-sent attention report for the cursor (revision %d)\n", out.Revision); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "rendered %d matter(s)\n", len(result.Rendered)); err != nil {
		return err
	}

	// Human output diverges here (navigation contract §4.3): the
	// on-demand path (a locator was given) lists each written file;
	// the eager (bare) path prints only a summary count, so a
	// hundred-plus-file eager pass does not bury `status`. JSON
	// carries the full list on both paths, unconditionally.
	if located {
		for _, path := range result.GeneratedFiles {
			if _, err := fmt.Fprintf(w, "  %s\n", path); err != nil {
				return err
			}
		}
		return nil
	}
	_, err := fmt.Fprintf(w, "wrote %d file(s)\n", len(result.GeneratedFiles))
	return err
}

// nonNil turns a nil slice into an empty, non-nil one so it marshals as
// `[]` rather than `null` (navigation contract §4.1: generatedFiles is
// always present, never null, matching rendered's own convention).
func nonNil(paths []string) []string {
	if paths == nil {
		return []string{}
	}
	return paths
}
