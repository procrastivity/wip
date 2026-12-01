package sync

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/wiperr"
	"github.com/spf13/cobra"
)

type watchRetry struct {
	generation string
	failures   int
	next       time.Time
}

// Failures delay only their own Repo. Keep the user's interval as a floor,
// including intervals longer than the retry cap. Jitter avoids synchronized
// retries when several foreground clients lose the same server.
func watchRetryDelay(interval time.Duration, failures int) time.Duration {
	limit := max(interval, 5*time.Minute)
	delay := interval
	for n := 0; n < failures && delay < limit; n++ {
		if delay > limit/2 {
			delay = limit
		} else {
			delay *= 2
		}
	}
	return interval + time.Duration(rand.Float64()*float64(delay-interval))
}

func watchCommand(streams *iostreams.Streams, withRepo func(*cobra.Command, func(*store.Store, store.Repo) error) error, server, connection *string) *cobra.Command {
	var all bool
	var interval, timeout time.Duration
	cmd := &cobra.Command{
		Use: "watch", Short: "foreground catch-up until canceled; explicit active-use polling",
		Long: "Explicit foreground watch: catch up immediately, then wait --interval after each completed cycle. Uses retained bindings and existing exchange; no pairing, login prompts, daemon or timer changes. Each Repo has an independent deadline and bounded jittered retry backoff. Pauses and association changes are rechecked each cycle. Polling can keep Cloud compute awake; 60 seconds is not an end-to-end delivery guarantee. --json emits one JSON record per completed cycle and a final stopped record (NDJSON), not one JSON document. Stop with Ctrl+C or SIGTERM; committed partial progress is retained.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if interval <= 0 || timeout <= 0 {
				return fmt.Errorf("--interval and --repo-timeout must be positive")
			}
			selected := ""
			if all {
				for _, flag := range []string{"repo", "connection", "server"} {
					if cmd.Flags().Changed(flag) {
						return fmt.Errorf("watch --all uses retained destinations; --%s does not apply", flag)
					}
				}
			} else {
				if err := withRepo(cmd, func(s *store.Store, r store.Repo) error {
					status, err := s.ExchangeStatus(cmd.Context(), r.ID)
					if err != nil {
						return err
					}
					if _, err := bindingSelection(*connection, *server, status); err != nil {
						return err
					}
					selected = r.ID
					return nil
				}); err != nil {
					return err
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			jsonOutput := cliflags.FromContext(ctx).JSON
			if !jsonOutput {
				target := selected
				if all {
					target = "all retained bindings"
				}
				if _, err := fmt.Fprintf(streams.Out, "Watching %s; immediate catch-up, then %s after completion. Polling can keep Cloud awake.\n", target, interval); err != nil {
					return err
				}
			}
			retries := map[string]watchRetry{}
			for cycle := 1; ; cycle++ {
				result, err := runSelected(ctx, timeout, false, selected, func(id string, status store.ExchangeStatus) (bool, error) {
					r := retries[id]
					if r.generation != status.Generation {
						r = watchRetry{generation: status.Generation}
						retries[id] = r
					}
					if time.Now().Before(r.next) {
						return false, nil
					}
					if !all {
						if _, err := bindingSelection(*connection, *server, status); err != nil {
							return false, wiperr.New("refusal.binding", err.Error())
						}
					}
					return true, nil
				})
				if err != nil && ctx.Err() == nil {
					return err
				}
				for i := range result.Repos {
					r := &result.Repos[i]
					retry := retries[r.LocalRepo]
					switch r.Outcome {
					case "failed":
						retry.failures++
						retry.next = time.Now().Add(watchRetryDelay(interval, retry.failures))
					case "succeeded":
						if retry.failures != 0 {
							r.Reason = "recovered after previous failure"
						}
						retry.failures, retry.next = 0, time.Time{}
					}
					retries[r.LocalRepo] = retry
				}
				if jsonOutput {
					err = json.NewEncoder(streams.Out).Encode(struct {
						Type  string `json:"type"`
						Cycle int    `json:"cycle"`
						allRunResult
					}{"cycle", cycle, result})
				} else {
					_, err = fmt.Fprintf(streams.Out, "Sync watch cycle %d: %d attempted, %d failed, %d skipped\n", cycle, result.Attempted, result.Failed, result.Skipped)
					for _, r := range result.Repos {
						if err != nil {
							break
						}
						_, err = fmt.Fprintf(streams.Out, "  %s: %s; sent=%d received=%d applied=%d", r.LocalRepo, r.Outcome, r.Sent, r.Received, r.Applied)
						if err == nil && r.Remaining != nil {
							_, err = fmt.Fprintf(streams.Out, "; queued=%d waiting=%d conflicts=%d", r.Remaining.Queued, r.Remaining.Waiting, r.Remaining.Conflicts)
						}
						if err == nil {
							_, err = fmt.Fprintf(streams.Out, "; %s\n", r.Reason)
						}
					}
					if err == nil && ctx.Err() == nil {
						_, err = fmt.Fprintf(streams.Out, "Next cycle in %s (failed Repos may wait longer); Ctrl+C to stop\n", interval)
					}
				}
				if err != nil {
					return err
				}
				timer := time.NewTimer(interval)
				select {
				case <-ctx.Done():
					timer.Stop()
					if jsonOutput {
						return json.NewEncoder(streams.Out).Encode(map[string]string{"type": "stopped", "reason": "canceled; committed progress retained"})
					}
					_, err := fmt.Fprintln(streams.Out, "Sync watch stopped; committed progress retained (no final flush promised)")
					return err
				case <-timer.C:
				}
			}
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "watch all active retained bindings, without discovery or enrollment")
	cmd.Flags().DurationVar(&interval, "interval", time.Minute, "completion-to-next-cycle interval; must be positive")
	cmd.Flags().DurationVar(&timeout, "repo-timeout", 2*time.Minute, "per-Repo deadline, including authentication and catch-up")
	return cmd
}
