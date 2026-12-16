package cli_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/store/storetest"
	"github.com/procrastivity/wip/internal/tracker"
	lineartracker "github.com/procrastivity/wip/internal/tracker/linear"
)

const (
	linearCLITeam         = "11111111-1111-4111-8111-111111111111"
	linearCLIStartedState = "22222222-2222-4222-8222-222222222222"
	linearCLIProject      = "33333333-3333-4333-8333-333333333333"
	linearCLIBacklogState = "44444444-4444-4444-8444-444444444444"
)

type linearCLIRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn linearCLIRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestLinearCreateConvergesThroughCLIAndPersistsBindingAndConfig(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) { linearDelegationReadback(t, format) })
	}
}

func linearDelegationReadback(t *testing.T, format string) {
	t.Helper()
	dir := newGitRepo(t, "linear-tracker")
	previousDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previousDir) })
	dbPath := storetest.FreshStorePath(t)
	t.Setenv("WIP_DB_PATH", dbPath)

	var operations []string
	lookups := 0
	mutations := 0
	updates := 0
	var providerIssue map[string]any
	client := &http.Client{Transport: linearCLIRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.String() != "https://api.linear.test/graphql" {
			t.Fatalf("Linear request = %s %s", request.Method, request.URL.String())
		}
		if request.Header.Get("Authorization") != "test-token" {
			t.Fatalf("Linear Authorization = %q", request.Header.Get("Authorization"))
		}
		var body struct {
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		operations = append(operations, body.OperationName)

		status := http.StatusOK
		response := map[string]any{}
		switch body.OperationName {
		case "FindIssueByClientID":
			lookups++
			nodes := []any{}
			if providerIssue != nil && body.Variables["id"] == providerIssue["id"] {
				nodes = append(nodes, providerIssue)
			}
			response["data"] = map[string]any{"issues": map[string]any{"nodes": nodes}}
		case "WorkflowStates":
			if body.Variables["teamId"] != linearCLITeam {
				t.Fatalf("WorkflowStates variables = %#v", body.Variables)
			}
			response["data"] = map[string]any{"team": map[string]any{"states": map[string]any{"nodes": []any{
				map[string]any{"id": linearCLIStartedState, "name": "In Progress", "type": "started", "position": 1},
				map[string]any{"id": linearCLIBacklogState, "name": "Backlog", "type": "backlog", "position": 0},
			}}}}
		case "CreateIssue":
			mutations++
			input, ok := body.Variables["input"].(map[string]any)
			if !ok || input["teamId"] != linearCLITeam || input["stateId"] != linearCLIBacklogState || input["title"] != "Reconcile CLI create" || input["projectId"] != linearCLIProject {
				t.Fatalf("CreateIssue variables = %#v", body.Variables)
			}
			providerIssue = map[string]any{
				"id": input["id"], "identifier": "BDS-240", "title": input["title"], "description": input["description"],
				"team": map[string]any{"id": linearCLITeam}, "updatedAt": "2026-12-12T07:00:00Z",
				"state": map[string]any{"id": input["stateId"], "name": "Backlog", "type": "backlog"},
			}
			// Model an ambiguous server response after Linear accepted the write.
			// The adapter must find the issue on its post-failure read.
			status = http.StatusServiceUnavailable
		case "ReadIssueContent", "ReadIssue":
			if mutations != 1 || body.Variables["ref"] != "BDS-240" {
				t.Fatalf("readback before creation or with wrong reference: %#v", body.Variables)
			}
			response["data"] = map[string]any{"issue": providerIssue}
		case "UpdateIssueState":
			updates++
			input, ok := body.Variables["input"].(map[string]any)
			if !ok || input["stateId"] != linearCLIStartedState || body.Variables["ref"] != "BDS-240" {
				t.Fatalf("UpdateIssueState variables = %#v", body.Variables)
			}
			providerIssue["state"] = map[string]any{"id": linearCLIStartedState, "name": "In Progress", "type": "started"}
			providerIssue["updatedAt"] = "2026-12-12T08:00:00Z"
			response["data"] = map[string]any{"issueUpdate": map[string]any{"success": true, "issue": providerIssue}}
		default:
			t.Fatalf("unexpected Linear operation %q", body.OperationName)
		}
		encoded, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(string(encoded))),
			Request:    request,
		}, nil
	})}

	providers := tracker.NewRegistry()
	providers.Register("linear", lineartracker.Factory(lineartracker.Options{
		BaseURL: "https://api.linear.test/graphql",
		Token:   "test-token",
		Client:  client,
	}))
	for _, args := range [][]string{
		{"init", "--json"},
		{"plumbing", "outbox", "backend", "linear"},
		{"plumbing", "outbox", "target", linearCLITeam},
		{"plumbing", "outbox", "project", linearCLIProject},
	} {
		if result := runWithProviders(t, providers, args...); result.exitCode != 0 {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, result.exitCode, result.stdout, result.stderr)
		}
	}

	added := mustJSON[struct {
		ID string `json:"id"`
	}](t, runWithProviders(t, providers, "plumbing", "backlog", "add", "--title", "Reconcile CLI create", "--provenance", "intake", "--json").stdout)
	delegated := mustJSON[struct {
		Outbox string `json:"outbox"`
	}](t, runWithProviders(t, providers, "plumbing", "backlog", "delegate", added.ID, "--json").stdout)
	if delegated.Outbox == "" {
		t.Fatal("delegation returned no outbox identity")
	}
	if result := runWithProviders(t, providers, "plumbing", "outbox", "approve", delegated.Outbox); result.exitCode != 0 {
		t.Fatalf("approve: exit=%d stdout=%q stderr=%q", result.exitCode, result.stdout, result.stderr)
	}
	flushArgs := []string{"plumbing", "outbox", "flush"}
	if format == "json" {
		flushArgs = append(flushArgs, "--json")
	}
	flushResult := mustRunStartTransition(t, providers, flushArgs...)
	if format == "json" {
		flushed := mustJSON[tracker.Report](t, flushResult.stdout)
		if len(flushed.Entries) != 1 || flushed.Entries[0].ID != delegated.Outbox || flushed.Entries[0].State != "converged" || flushed.Entries[0].Reference != "BDS-240" {
			t.Fatalf("flush report = %+v", flushed)
		}
	} else if !strings.Contains(flushResult.stdout, "created BDS-240 for outbox "+delegated.Outbox) {
		t.Fatalf("flush text = %q", flushResult.stdout)
	}

	wantOperations := []string{"FindIssueByClientID", "WorkflowStates", "CreateIssue", "FindIssueByClientID"}
	if !reflect.DeepEqual(operations, wantOperations) || lookups != 2 || mutations != 1 {
		t.Fatalf("Linear calls = %v, lookups=%d mutations=%d", operations, lookups, mutations)
	}
	if result := runWithProviders(t, providers, "plumbing", "outbox", "backend"); result.exitCode != 0 || result.stdout != "linear\n" {
		t.Fatalf("durable backend = exit %d, stdout %q, stderr %q", result.exitCode, result.stdout, result.stderr)
	}
	if result := runWithProviders(t, providers, "plumbing", "outbox", "target"); result.exitCode != 0 || result.stdout != linearCLITeam+"\n" {
		t.Fatalf("durable target = exit %d, stdout %q, stderr %q", result.exitCode, result.stdout, result.stderr)
	}
	if result := runWithProviders(t, providers, "plumbing", "outbox", "project"); result.exitCode != 0 || result.stdout != linearCLIProject+"\n" {
		t.Fatalf("durable project = exit %d, stdout %q, stderr %q", result.exitCode, result.stdout, result.stderr)
	}

	s := openTestStore(t, dbPath)
	repos, err := s.Repos(context.Background())
	if err != nil || len(repos) != 1 {
		t.Fatalf("repos = %+v (err %v)", repos, err)
	}
	backend, _, err := s.Config(context.Background(), repos[0].ID, store.TrackerBackendKey)
	if err != nil || backend != "linear" {
		t.Fatalf("stored backend = %q (err %v)", backend, err)
	}
	target, _, err := s.Config(context.Background(), repos[0].ID, store.TrackerTargetKey)
	if err != nil || target != linearCLITeam {
		t.Fatalf("stored target = %q (err %v)", target, err)
	}
	project, _, err := s.Config(context.Background(), repos[0].ID, store.TrackerProjectKey)
	if err != nil || project != linearCLIProject {
		t.Fatalf("stored project = %q (err %v)", project, err)
	}
	entry, err := s.OutboxEntry(context.Background(), repos[0].ID, delegated.Outbox)
	if err != nil || entry.State != "flushed" || entry.Attempts != 1 || entry.Reason != "" || entry.Ref != "BDS-240" {
		t.Fatalf("durable create entry = %+v (err %v)", entry, err)
	}
	events, err := s.EventsOfSubject(context.Background(), delegated.Outbox)
	if err != nil || len(events) != 2 || events[1].Type != store.TypeTrackerItemCreated {
		t.Fatalf("binding events = %+v (err %v)", events, err)
	}
	var binding store.TrackerItemCreated
	if err := json.Unmarshal(events[1].Payload, &binding); err != nil || binding.Ref != "BDS-240" {
		t.Fatalf("durable binding = %+v (err %v)", binding, err)
	}
	active, err := s.ActiveBacklog(context.Background(), repos[0].ID)
	if err != nil || len(active) != 0 {
		t.Fatalf("active backlog after binding = %+v (err %v)", active, err)
	}
	for _, replay := range []bool{false, true} {
		if replay {
			if err := s.Rebuild(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		for _, args := range [][]string{
			{"plumbing", "outbox", "list"},
			{"plumbing", "outbox", "list", "--json"},
			{"plumbing", "backlog", "show", added.ID},
			{"plumbing", "backlog", "show", added.ID, "--json"},
		} {
			result := mustRunStartTransition(t, providers, args...)
			if !strings.Contains(result.stdout, "BDS-240") {
				t.Fatalf("%v lost reference (replay %v): %q", args, replay, result.stdout)
			}
		}
		refs, err := s.RepoTrackerReferences(context.Background(), repos[0].ID)
		if err != nil || len(refs) != 0 {
			t.Fatalf("delegation invented Matter bindings: %+v (err %v)", refs, err)
		}
		read := mustRunStartTransition(t, providers, "plumbing", "tracker", "read", entry.Ref, "--json")
		if !strings.Contains(read.stdout, `"title":"Reconcile CLI create"`) || !strings.Contains(read.stdout, `"class":"backlog"`) || !strings.Contains(read.stdout, `"display":"Backlog"`) {
			t.Fatalf("tracker read = %q", read.stdout)
		}
		second := mustJSON[tracker.Report](t, mustRunStartTransition(t, providers, "plumbing", "outbox", "flush", "--json").stdout)
		if len(second.Entries) != 0 || mutations != 1 || updates != 0 {
			t.Fatalf("repeat flush duplicated creation: %+v, mutations %d", second, mutations)
		}
	}
	// Only an explicit Matter binding and start may advance delegated work.
	matter := mustJSON[nodePayload](t, mustRunStartTransition(t, providers,
		"plumbing", "matter", "create", "--title", "Begin delegated work", "--locator", "begin-delegated", "--json").stdout)
	mustRunStartTransition(t, providers, "plumbing", "bind", matter.Locator, entry.Ref, "--json")
	if entries := startTransitionOutbox(t, providers); len(entries) != 1 || updates != 0 {
		t.Fatalf("binding started work or added delivery: %+v, updates %d", entries, updates)
	}
	mustRunStartTransition(t, providers, "plumbing", "start", matter.Locator, "--json")
	entries := startTransitionOutbox(t, providers)
	if len(entries) != 2 || entries[1].Kind != "state" || entries[1].State != "queued" {
		t.Fatalf("Matter start outbox = %+v", entries)
	}
	mustRunStartTransition(t, providers, "plumbing", "outbox", "approve", entries[1].ID, "--json")
	started := mustJSON[tracker.Report](t, mustRunStartTransition(t, providers, "plumbing", "outbox", "flush", "--json").stdout)
	if len(started.Entries) != 1 || started.Entries[0].State != "flushed" || updates != 1 || mutations != 1 {
		t.Fatalf("start delivery = %+v, updates %d, creates %d", started, updates, mutations)
	}
	read := mustRunStartTransition(t, providers, "plumbing", "tracker", "read", entry.Ref, "--json")
	if !strings.Contains(read.stdout, `"class":"active"`) || !strings.Contains(read.stdout, `"display":"In Progress"`) {
		t.Fatalf("started tracker read = %q", read.stdout)
	}
}
