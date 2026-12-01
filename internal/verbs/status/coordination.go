package status

import (
	"context"
	"fmt"

	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/store"
)

func renderCoordination(ctx context.Context, streams *iostreams.Streams, v store.View, repo, cursor string) error {
	c, err := v.Coordination(ctx, repo)
	if err != nil {
		return err
	}
	// Leave stores with no coordination history's established digest unchanged.
	if len(c.Matters) == 0 && len(c.ReportedAttention) == 0 {
		return nil
	}
	here := cursor
	if here == "" {
		here = "not selected"
	}
	if _, err = fmt.Fprintf(streams.Out, "  Here: %s (this worktree)\n", here); err != nil {
		return err
	}
	for _, m := range c.Matters {
		if _, err = fmt.Fprintf(streams.Out, "  Ownership %s: %s\n", m.Matter, m.State); err != nil {
			return err
		}
		for _, claim := range m.Claims {
			if _, err = fmt.Fprintf(streams.Out, "    %s\n", claim.Display()); err != nil {
				return err
			}
		}
		for _, w := range m.DispatchWarnings {
			if _, err = fmt.Fprintf(streams.Out, "    warning: dispatch %s: %s\n", w.Dispatch, w.Warning); err != nil {
				return err
			}
		}
	}
	if len(c.ReportedAttention) == 0 {
		_, err = fmt.Fprintln(streams.Out, "  No attention report received")
		return err
	}
	if _, err = fmt.Fprintln(streams.Out, "  Reported attention (not live activity):"); err != nil {
		return err
	}
	for _, r := range c.ReportedAttention {
		person := "unverified reporter"
		if len(r.People) > 0 {
			person = fmt.Sprintf("account %s at %s", r.People[0].Account, r.People[0].Service)
		}
		if _, err = fmt.Fprintf(streams.Out, "    %s · %s [%s] · %s [%s/%s]: %s (%s)\n", person, r.Location.Label, r.Location.ID, r.Name, r.Clone, r.Worktree, r.Node, r.State); err != nil {
			return err
		}
	}
	return nil
}
