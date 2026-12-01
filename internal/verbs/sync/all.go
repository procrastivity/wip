package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/tiers"
	"github.com/procrastivity/wip/internal/wiperr"
)

type repoRunResult struct {
	store.ExchangeBindingInfo
	Outcome   string                          `json:"outcome"`
	Reason    string                          `json:"reason,omitempty"`
	Sent      int                             `json:"sent"`
	Received  int                             `json:"received"`
	Applied   int                             `json:"applied"`
	Remaining *store.ExchangeStatusCategories `json:"remaining"`
}

type allRunResult struct {
	DryRun    bool            `json:"dry_run"`
	Attempted int             `json:"attempted"`
	Skipped   int             `json:"skipped"`
	Failed    int             `json:"failed"`
	Canceled  bool            `json:"canceled"`
	Repos     []repoRunResult `json:"repos"`
}

// One store, one inventory, and sequential independent deadlines. No routing,
// discovery or credential setup: runBound enforces the retained pins and holds.
func runAll(ctx context.Context, timeout time.Duration, dry bool) (allRunResult, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runSelected(ctx, timeout, dry, "", nil)
}

func runSelected(ctx context.Context, timeout time.Duration, dry bool, repo string, ready func(string, store.ExchangeStatus) (bool, error)) (allRunResult, error) {
	out := allRunResult{DryRun: dry, Repos: make([]repoRunResult, 0)}
	s, err := tiers.OpenStore()
	if err != nil {
		return out, err
	}
	defer func() { _ = s.Close() }()
	bindings, err := s.ExchangeBindings(ctx)
	if err != nil {
		return out, err
	}
	for _, binding := range bindings {
		if repo != "" && binding.LocalRepo != repo {
			continue
		}
		r := repoRunResult{ExchangeBindingInfo: binding, Outcome: "skipped"}
		switch {
		case !binding.Active:
			r.Reason = "paused"
		case ctx.Err() != nil:
			r.Reason = "canceled before attempt"
		default:
			repoCtx, cancel := context.WithTimeout(ctx, timeout)
			before, runErr := s.ExchangeStatus(repoCtx, binding.LocalRepo)
			beforeKnown := runErr == nil
			if beforeKnown {
				// An earlier Repo may have stalled while this one was explicitly
				// re-paired. Label the association actually selected for this attempt.
				r.ExchangeBindingInfo = store.ExchangeBindingInfo{
					LocalRepo: binding.LocalRepo, Active: before.Active,
					Connection: before.Binding.Connection, Account: before.Binding.Account,
					Endpoint: before.Binding.Endpoint,
				}
			}
			eligible := true
			if beforeKnown && ready != nil {
				eligible, runErr = ready(binding.LocalRepo, before)
			}
			if dry {
				r.Reason = "dry run; no authentication or exchange"
			} else if !eligible && runErr == nil {
				r.Reason = "retry backoff; no authentication or exchange"
			} else {
				out.Attempted++
				r.Outcome = "succeeded"
				if runErr == nil {
					_, runErr = runBound(repoCtx, s, binding.LocalRepo, &before)
				}
			}
			cancel()
			// Failed passes may have committed partial progress. Read it afresh
			// even after a deadline/cancellation; never label stale state current.
			inspectCtx, inspectCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			after, inspectErr := s.ExchangeStatus(inspectCtx, binding.LocalRepo)
			inspectCancel()
			if inspectErr == nil && beforeKnown && after.Generation != before.Generation {
				// Reset/re-pair starts different counters. Do not attribute its
				// remaining state or deltas to the retired attempt.
				inspectErr = fmt.Errorf("sync: association changed during attempt; current state not attributed")
			}
			if inspectErr == nil && beforeKnown {
				r.Remaining = &after.Categories
				if !dry {
					r.Sent = max(0, after.Categories.Acknowledged-before.Categories.Acknowledged)
					r.Received = max(0, after.Categories.Received-before.Categories.Received)
					r.Applied = max(0, after.Categories.Applied-before.Categories.Applied)
				}
			} else if runErr == nil {
				runErr = inspectErr
			}
			if runErr != nil {
				r.Outcome, r.Reason = "failed", runErr.Error()
				var status *httpStatusError
				var exchange store.ExchangeHTTPError
				var blob store.ExchangeBlobError
				var refusal *wiperr.Error
				var code int
				switch {
				case errors.As(runErr, &status):
					code = status.status
				case errors.As(runErr, &exchange):
					code = exchange.Status
				case errors.As(runErr, &blob):
					code = blob.Status
				}
				if code == 401 || code == 403 || errors.As(runErr, &refusal) {
					r.Reason = "action required (check login, access or binding): " + r.Reason
				}
				out.Failed++
			}
		}
		if r.Outcome == "skipped" {
			out.Skipped++
		}
		out.Repos = append(out.Repos, r)
	}
	out.Canceled = ctx.Err() != nil
	return out, nil
}
