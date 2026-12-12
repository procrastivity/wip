package linear

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/tracker"
)

func TestCreateSelectsStateForItsIntent(t *testing.T) {
	const backlogID = "66666666-6666-4666-8666-666666666666"
	const todoID = "77777777-7777-4777-8777-777777777777"
	for _, test := range []struct {
		name    string
		key     string
		backlog string
		states  []workflowState
		wantID  string
	}{
		{
			name:    "delegation prefers backlog on a later page over lower-position todo",
			key:     "custom-delegation-key",
			backlog: "01ABC",
			states: []workflowState{
				{ID: todoID, Name: "Todo", Type: "unstarted", Position: -10},
				{ID: backlogID, Name: "Queue", Type: "backlog", Position: 10},
			},
			wantID: backlogID,
		},
		{
			name:    "delegation falls back to todo when backlog is archived or invalid",
			key:     "backlog:01ABC",
			backlog: "01ABC",
			states: []workflowState{
				{ID: backlogID, Name: "Archived", Type: "backlog", ArchivedAt: "2026-10-01"},
				{ID: "invalid", Name: "Invalid", Type: "backlog"},
				{ID: todoID, Name: "Ready", Type: "unstarted"},
			},
			wantID: todoID,
		},
		{name: "delegation never starts when no unstarted state exists", key: "backlog:01ABC", backlog: "01ABC"},
		{
			name: "ad hoc creation stays started even with backlog available",
			key:  "tracker:01EVENT:create:",
			states: []workflowState{
				{ID: backlogID, Name: "Queue", Type: "backlog", Position: -10},
			},
			wantID: startedState,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			creates := 0
			adapter := newTestAdapter(t, func(t *testing.T, request gqlTestRequest) testResponse {
				switch request.OperationName {
				case "FindIssueByClientID":
					return gqlData(map[string]any{"issues": map[string]any{"nodes": []any{}}})
				case "WorkflowStates":
					states := test.states
					first := []workflowState{{ID: startedState, Name: "Doing", Type: "started", Position: -20}}
					if len(states) > 0 {
						first = append(first, states[0])
						states = states[1:]
					}
					if request.stringVariable("after") == "" {
						return gqlPage(true, "next", first...)
					}
					return gqlPage(false, "", states...)
				case "CreateIssue":
					creates++
					if got := request.input(t)["stateId"]; got != test.wantID {
						t.Fatalf("stateId = %v, want %s", got, test.wantID)
					}
					return gqlData(map[string]any{"issueCreate": map[string]any{"success": true, "issue": map[string]any{"identifier": "BDS-124"}}})
				default:
					t.Fatalf("unexpected operation %s", request.OperationName)
					return testResponse{}
				}
			})
			payload, err := json.Marshal(map[string]string{"backlog": test.backlog, "title": "Title", "provenance": "adhoc"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := adapter.Deliver(context.Background(), store.OutboxEntry{
				Kind: "create", IdempotencyKey: test.key,
				Payload: payload,
			})
			want, wantCreates := tracker.Delivered, 1
			if test.wantID == "" {
				want, wantCreates = tracker.PermanentRefusal, 0
			}
			if err != nil || result.Outcome != want || creates != wantCreates {
				t.Fatalf("result = %+v, err = %v, creates = %d; want %s, %d", result, err, creates, want, wantCreates)
			}
		})
	}
}

func TestDelegationRetryKeepsIdentityAndDoesNotResetStartedWork(t *testing.T) {
	var clientID string
	lookups, creates := 0, 0
	adapter := newTestAdapter(t, func(t *testing.T, request gqlTestRequest) testResponse {
		switch request.OperationName {
		case "FindIssueByClientID":
			lookups++
			id := request.stringVariable("id")
			if clientID == "" {
				clientID = id
			} else if id != clientID {
				t.Fatalf("retry changed identity from %s to %s", clientID, id)
			}
			if lookups > 1 {
				// The issue may already have advanced before reconciliation.
				return foundIssueResponse(id)
			}
			return gqlData(map[string]any{"issues": map[string]any{"nodes": []any{}}})
		case "WorkflowStates":
			return workflowResponse(workflowState{ID: startedState2, Name: "Queue", Type: "backlog"})
		case "CreateIssue":
			creates++
			if input := request.input(t); input["id"] != clientID || input["stateId"] != startedState2 {
				t.Fatalf("create input = %#v", input)
			}
			return testResponse{status: http.StatusServiceUnavailable, body: `{}`}
		default:
			t.Fatalf("retry must not mutate existing issue: %s", request.OperationName)
			return testResponse{}
		}
	})
	for attempt := 0; attempt < 2; attempt++ {
		result, err := adapter.Deliver(context.Background(), store.OutboxEntry{
			Kind: "create", IdempotencyKey: "backlog:01ABC", Payload: json.RawMessage(`{"backlog":"01ABC","title":"Title"}`),
		})
		if err != nil || result.Outcome != tracker.Converged || result.Ref != "BDS-124" {
			t.Fatalf("attempt %d = %+v, %v", attempt, result, err)
		}
	}
	if creates != 1 {
		t.Fatalf("creates = %d, want 1", creates)
	}
}
