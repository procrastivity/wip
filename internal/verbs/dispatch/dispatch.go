// Package dispatch implements explicit execution and advisory Matter ownership
// controls. Neutral render brackets retain their deliberate close path (D59).
package dispatch

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/render"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/surface"
	"github.com/procrastivity/wip/internal/tiers"
	"github.com/procrastivity/wip/internal/writesurface"
)

// Command constructs the explicit dispatch and advisory ownership controls.
func Command(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dispatch",
		Short: "manage explicit dispatches and advisory Matter ownership",
	}
	cmd.AddCommand(closeCommand(streams), startCommand(streams), ownershipCommand(streams), releaseCommand(streams), takeoverCommand(streams), locationCommand(streams))
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func closeCommand(streams *iostreams.Streams) *cobra.Command {
	var dispatchID string
	var release bool
	cmd := &cobra.Command{
		Use:   "close",
		Short: "close this worktree's open dispatch with reason completed, and sweep its scratch dir",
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

			cur, err := render.ResolveCurrent(cmd.Context(), s, store.ActorFor(cliflags.FromContext(cmd.Context()).AsRole), dir)
			if err != nil {
				return err
			}
			var closed store.Dispatch
			if dispatchID != "" {
				closed, err = s.CloseMatterDispatch(cmd.Context(), store.Request{Actor: store.ActorFor(flags.AsRole), Env: cur.Env()}, dispatchID, release)
				if err == nil {
					err = os.RemoveAll(render.ScratchDir(cur.Root, closed.ID))
					if err != nil {
						err = fmt.Errorf("dispatch %s is durably closed; scratch cleanup failed (retry the same --dispatch): %w", closed.ID, err)
					}
				}
			} else if release {
				return fmt.Errorf("--release requires --dispatch: a neutral bracket cannot infer a claim from the cursor")
			} else {
				closed, err = render.CloseExplicit(cmd.Context(), s, cur, store.ActorFor(flags.AsRole))
			}
			if err != nil {
				return err
			}

			releasedClaim := ""
			if release {
				releasedClaim = closed.Claim
			}
			if flags.JSON {
				b, err := json.Marshal(struct {
					Dispatch      string `json:"dispatch"`
					Reason        string `json:"reason"`
					ReleasedClaim string `json:"released_claim,omitempty"`
				}{Dispatch: closed.ID, Reason: string(closed.CloseReason), ReleasedClaim: releasedClaim})
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(streams.Out, string(b))
				return err
			}
			if release {
				_, err = fmt.Fprintf(streams.Out, "closed dispatch %s (%s); released original claim %s; successor claims unchanged\n", closed.ID, closed.CloseReason, releasedClaim)
				return err
			}
			_, err = fmt.Fprintf(streams.Out, "closed dispatch %s (%s)\n", closed.ID, closed.CloseReason)
			return err
		},
	}
	cmd.Flags().StringVar(&dispatchID, "dispatch", "", "close this exact Matter dispatch (ULID)")
	cmd.Flags().BoolVar(&release, "release", false, "also release only this dispatch's original claim")
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func withCurrent(cmd *cobra.Command, fn func(*store.Store, render.Current, store.Request) error) error {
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
	cur, err := render.ResolveCurrent(cmd.Context(), s, actor, dir)
	if err != nil {
		return err
	}
	return fn(s, cur, store.Request{Actor: actor, Env: cur.Env()})
}

func output(streams *iostreams.Streams, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(streams.Out, string(b))
	return err
}

func startCommand(streams *iostreams.Streams) *cobra.Command {
	var observed []string
	cmd := &cobra.Command{Use: "start MATTER", Short: "explicitly start a Matter dispatch without changing lifecycle", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		return withCurrent(cmd, func(s *store.Store, cur render.Current, req store.Request) error {
			n, err := writesurface.ResolveMatter(cmd.Context(), s.View, req.Env.Repo, args[0])
			if err != nil {
				return err
			}
			d, err := s.StartMatterDispatch(cmd.Context(), req, n.ID, "", observed)
			if err != nil {
				return err
			}
			if err = os.MkdirAll(render.ScratchDir(cur.Root, d.ID), 0o755); err != nil {
				return fmt.Errorf("dispatch %s opened with claim %s; scratch creation failed (close this exact dispatch before restarting): %w", d.ID, d.Claim, err)
			}
			return output(streams, d)
		})
	}}
	cmd.Flags().StringSliceVar(&observed, "takeover", nil, "explicitly supersede exactly these observed claim IDs (comma-separated)")
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func ownershipCommand(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{Use: "ownership MATTER", Short: "inspect outstanding claims and immutable ownership history", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		return withCurrent(cmd, func(s *store.Store, _ render.Current, req store.Request) error {
			n, err := writesurface.ResolveMatter(cmd.Context(), s.View, req.Env.Repo, args[0])
			if err != nil {
				return err
			}
			v, err := s.MatterCoordination(cmd.Context(), n.ID)
			if err != nil {
				return err
			}
			return output(streams, v)
		})
	}}
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func releaseCommand(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{Use: "release CLAIM", Short: "release a specific personal claim, not its successors", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		return withCurrent(cmd, func(s *store.Store, _ render.Current, req store.Request) error {
			if err := s.ReleaseOwnership(cmd.Context(), req, args[0]); err != nil {
				return err
			}
			return output(streams, map[string]string{"released_claim": args[0]})
		})
	}}
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func takeoverCommand(streams *iostreams.Streams) *cobra.Command {
	var observed []string
	cmd := &cobra.Command{Use: "takeover MATTER", Short: "replace an exact observed claim set without stopping dispatches", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("observed") {
			return fmt.Errorf("--observed must name the claims you explicitly intend to supersede")
		}
		return withCurrent(cmd, func(s *store.Store, _ render.Current, req store.Request) error {
			n, err := writesurface.ResolveMatter(cmd.Context(), s.View, req.Env.Repo, args[0])
			if err != nil {
				return err
			}
			id, err := s.TakeOwnership(cmd.Context(), req, n.ID, observed)
			if err != nil {
				return err
			}
			return output(streams, map[string]string{"claim": id})
		})
	}}
	cmd.Flags().StringSliceVar(&observed, "observed", nil, "exact observed claims to supersede (comma-separated)")
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}

func locationCommand(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{Use: "location [LABEL]", Short: "inspect or rename this continuing store's location, offline", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		s, err := tiers.OpenStore()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		var l store.Location
		if len(args) == 1 {
			l, err = s.RenameLocation(cmd.Context(), args[0])
		} else {
			l, err = s.Location(cmd.Context())
		}
		if err != nil {
			return err
		}
		return output(streams, l)
	}}
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}
