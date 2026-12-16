package linear

import (
	"context"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/store/storetest"
	"github.com/procrastivity/wip/internal/tracker"
	"github.com/procrastivity/wip/internal/writesurface"
)

func TestFlushPreservesRequiredLinearTransition(t *testing.T) {
	for _, test := range []struct {
		name          string
		target        store.TrackerDisposition
		alreadyTarget bool
		drift         bool
		recover       bool
	}{
		{name: "complete from backlog", target: store.TrackerCompleted},
		{name: "cancel from backlog", target: store.TrackerCanceled},
		{name: "already completed", target: store.TrackerCompleted, alreadyTarget: true},
		{name: "already canceled", target: store.TrackerCanceled, alreadyTarget: true},
		{name: "drift after active", target: store.TrackerCompleted, drift: true},
		{name: "recover historical backlog rows", target: store.TrackerCompleted, recover: true},
		{name: "recover historical withheld rows", target: store.TrackerCompleted, alreadyTarget: true, recover: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			s, err := store.Open(storetest.FreshStorePath(t))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			var repo string
			_, err = s.Commit(ctx, store.Request{Actor: store.ActorHuman}, func(_ context.Context, tx *store.Tx) ([]store.Draft, error) {
				repo = tx.NewID()
				return []store.Draft{{Type: store.TypeRepoAttached, Subject: repo, Env: &store.Env{Repo: repo}, Payload: store.RepoAttached{}}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, disposition := range []store.TrackerDisposition{store.TrackerActive, test.target} {
				entry, err := writesurface.ProposeTrackerState(ctx, s, store.ActorHuman, repo, "BDS-124", disposition)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := writesurface.OutboxApprove(ctx, s, store.ActorHuman, repo, entry.ID); err != nil {
					t.Fatal(err)
				}
				ids = append(ids, entry.ID)
			}
			state := workflowState{ID: startedState2, Name: "Backlog", Type: "backlog"}
			lease := "initial"
			if test.alreadyTarget {
				state = workflowState{ID: completeState, Name: "Done", Type: "completed"}
				if test.target == store.TrackerCanceled {
					state = workflowState{ID: canceledState, Name: "Canceled", Type: "canceled"}
				}
			}
			reads, writes := 0, 0
			adapter := newTestAdapter(t, func(t *testing.T, req gqlTestRequest) testResponse {
				switch req.OperationName {
				case "ReadIssue":
					reads++
					if test.drift && reads == 2 {
						lease = "external-edit"
					}
					return issueResponse(state, lease)
				case "WorkflowStates":
					return workflowResponse(
						workflowState{ID: startedState, Name: "Doing", Type: "started"},
						workflowState{ID: completeState, Name: "Done", Type: "completed"},
						workflowState{ID: canceledState, Name: "Canceled", Type: "canceled"})
				case "UpdateIssueState":
					writes++
					switch req.input(t)["stateId"] {
					case startedState:
						state = workflowState{ID: startedState, Name: "Doing", Type: "started"}
						lease = "active"
					case completeState:
						state = workflowState{ID: completeState, Name: "Done", Type: "completed"}
						lease = "terminal"
					case canceledState:
						state = workflowState{ID: canceledState, Name: "Canceled", Type: "canceled"}
						lease = "terminal"
					default:
						t.Fatalf("unexpected state input: %v", req.input(t))
					}
					return gqlData(map[string]any{"issueUpdate": map[string]any{"success": true, "issue": issueMap(state, lease)}})
				default:
					t.Fatalf("unexpected operation %s", req.OperationName)
					return testResponse{}
				}
			})
			if test.recover {
				for i, id := range ids {
					cause, reason := store.CauseSuperseded, "superseded by newer approved state entry "+ids[1]
					if i == 1 {
						cause, reason = store.CauseLeaseMismatch, "historical lease mismatch"
					}
					if err := writesurface.WithholdOutbox(ctx, s, store.ActorHuman, repo, id, reason, i == 1, cause); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := tracker.Flush(ctx, s, store.ActorHuman, repo, adapter); err != nil || reads != 0 {
					t.Fatalf("withheld entries delivered without retry: reads=%d err=%v", reads, err)
				}
				for _, id := range ids {
					if _, err := writesurface.OutboxRetry(ctx, s, store.ActorHuman, repo, id); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.Rebuild(ctx); err != nil {
					t.Fatal(err)
				}
			}
			report, err := tracker.Flush(ctx, s, store.ActorHuman, repo, adapter)
			if err != nil {
				t.Fatal(err)
			}
			wantWrites := 2
			if test.alreadyTarget {
				wantWrites = 0
			} else if test.drift {
				wantWrites = 1
			}
			if writes != wantWrites || reads != 2 {
				t.Fatalf("flush = %+v; state=%s reads=%d writes=%d; want writes=%d", report, state.Type, reads, writes, wantWrites)
			}
			for i, id := range ids {
				wantState, wantAttempts := "flushed", 1
				if (test.alreadyTarget && i == 0) || (test.drift && i == 1) {
					wantState = "withheld"
				}
				if test.recover && i == 1 {
					wantAttempts++
				}
				entry, err := s.OutboxEntry(ctx, repo, id)
				if err != nil || entry.State != wantState || entry.Attempts != wantAttempts {
					t.Fatalf("entry = %+v, %v", entry, err)
				}
			}
			if err := s.Rebuild(ctx); err != nil {
				t.Fatal(err)
			}
			record, err := s.TrackerPushRecord(ctx, "BDS-124")
			wantLease, wantDisposition := "terminal", test.target
			if test.alreadyTarget {
				wantLease = "initial"
			} else if test.drift {
				wantLease, wantDisposition = "active", store.TrackerActive
			}
			if err != nil || record.Lease != wantLease || record.Disposition != wantDisposition || (test.alreadyTarget && record.LastPushed != "") {
				t.Fatalf("reconstructed record = %+v, %v", record, err)
			}
		})
	}
}
