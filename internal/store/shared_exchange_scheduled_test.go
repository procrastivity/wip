//go:build sharedstoreexperiment

package store_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/procrastivity/wip/internal/store"
)

type sweepSummary struct {
	Attempted, Skipped, Failed int
	Canceled                   bool
	Repos                      []struct {
		LocalRepo               string `json:"local_repo"`
		Endpoint                string `json:"endpoint"`
		Outcome, Reason         string
		Sent, Received, Applied int
		Remaining               *store.ExchangeStatusCategories
	}
}

// Exercise the binary as a timer would: no checkout, terminal, inherited auth,
// shell startup or ambient Wip configuration. Fixtures supply saved credentials.
func scheduledCommand(t *testing.T, c syncCLI, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(cliBinary(t), append([]string{"plumbing", "sync", "run", "--all", "--json"}, args...)...)
	cmd.Dir = filepath.Dir(c.host.db)
	cmd.Env = []string{"HOME=" + c.config, "XDG_CONFIG_HOME=" + c.config, "WIP_DB_PATH=" + c.host.db, "PATH=" + os.Getenv("PATH")}
	return cmd
}

func scheduledRun(t *testing.T, c syncCLI, ok bool, args ...string) sweepSummary {
	t.Helper()
	cmd := scheduledCommand(t, c, args...)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if (err == nil) != ok {
		t.Fatalf("sweep: %v stdout=%s stderr=%s", err, out, diagnostics.String())
	}
	var result sweepSummary
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("summary: %v stdout=%s stderr=%s", err, out, diagnostics.String())
	}
	if bytes.Contains(out, []byte("schedule-test-token")) || strings.Contains(diagnostics.String(), "schedule-test-token") {
		t.Fatal("credential leak")
	}
	return result
}

func scheduledCredentials(t *testing.T, c syncCLI, connections map[string]map[string]any) {
	t.Helper()
	path := filepath.Join(c.config, "wip", "sync", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"Version": 1, "Connections": connections})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledSyncCLIExchange(t *testing.T) {
	feed, endpoint := newLabExchangeFeed(t)
	u, _ := url.Parse(endpoint)
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: u.Scheme, Host: u.Host})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/me" {
			_, _ = fmt.Fprint(w, `{"id":11}`)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/organizations/org/repos/repo" {
			_, _ = fmt.Fprint(w, `{"id":"repo"}`)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	a, sa := exchangeHost(t)
	b, sb := exchangeHost(t)
	ca, cb := syncCLI{a, t.TempDir()}, syncCLI{b, t.TempDir()}
	for _, c := range []syncCLI{ca, cb} {
		scheduledCredentials(t, c, map[string]map[string]any{"default": {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"}})
		c.sync(t, true, "pair", "--org", "org", "--server-repo", "repo")
	}
	na, nb := ca.matter(t, "Asymmetric A"), cb.matter(t, "Independent B")
	briefA, briefB := labFillBytes(store.SpillThreshold+313, 'a'), labFillBytes(store.SpillThreshold+779, 'b')
	for i, c := range []syncCLI{ca, cb} {
		path := filepath.Join(t.TempDir(), "brief")
		if err := os.WriteFile(path, [][]byte{briefA, briefB}[i], 0o600); err != nil {
			t.Fatal(err)
		}
		c.command(t, true, "plumbing", "brief", []string{na.Locator, nb.Locator}[i], "--file", path)
	}
	// A committed upload with a lost success response must remain retryable.
	feed.mu.Lock()
	feed.failNextChangesPost = true
	feed.mu.Unlock()
	failed := scheduledRun(t, ca, false)
	if failed.Failed != 1 || failed.Repos[0].Remaining.Queued != 2 {
		t.Fatal("lost response hid queued originals", failed)
	}
	scheduledRun(t, ca, true)
	// Missing bytes are a successful transport with honest waiting, not applied.
	feed.mu.Lock()
	feed.blobGetStatus = 404
	feed.mu.Unlock()
	waiting := scheduledRun(t, cb, true)
	if waiting.Repos[0].Remaining.WaitingBytes != 1 || waiting.Failed != 0 {
		t.Fatal("missing bytes were not reported", waiting)
	}
	feed.mu.Lock()
	feed.blobGetStatus = 0
	feed.mu.Unlock()
	for _, c := range []syncCLI{cb, ca} {
		got := scheduledRun(t, c, true)
		if got.Attempted != 1 || got.Repos[0].Remaining.Waiting != 0 || got.Repos[0].Remaining.Queued != 0 {
			t.Fatal("single invocation did not catch up newly discovered blobs", got)
		}
	}
	for i, s := range []*store.Store{sb, sa} {
		n := []store.Node{na, nb}[i]
		got, err := s.Content(labCtx, n.ID, store.KindBrief)
		if err != nil || !bytes.Equal(got, [][]byte{briefA, briefB}[i]) {
			t.Fatal("asymmetric spilled bytes differ", i, len(got), err)
		}
	}
	beforeA, beforeB := labEvents(t, sa), labEvents(t, sb)
	for _, c := range []syncCLI{ca, cb} {
		got := scheduledRun(t, c, true)
		if got.Repos[0].Sent != 0 || got.Repos[0].Received != 0 || got.Repos[0].Applied != 0 {
			t.Fatal("idle run claims work", got)
		}
	}
	if !reflect.DeepEqual(beforeA, labEvents(t, sa)) || !reflect.DeepEqual(beforeB, labEvents(t, sb)) || feed.changeCount() != 4 {
		t.Fatal("retry/idle sweep duplicated effects")
	}
	// A competing create-once Brief stays a conflict, not a failed transport.
	n := ca.matter(t, "Competing")
	scheduledRun(t, ca, true)
	scheduledRun(t, cb, true)
	for i, c := range []syncCLI{ca, cb} {
		path := filepath.Join(t.TempDir(), "competing")
		if err := os.WriteFile(path, []byte(fmt.Sprint("different-", i)), 0o600); err != nil {
			t.Fatal(err)
		}
		c.command(t, true, "plumbing", "brief", n.Locator, "--file", path)
		scheduledRun(t, c, true)
	}
	conflict := scheduledRun(t, ca, true)
	if conflict.Failed != 0 || conflict.Repos[0].Remaining.Conflicts != 1 {
		t.Fatal("conflict summary is dishonest", conflict)
	}
}

func TestScheduledSyncCLIIsolationAndCancellation(t *testing.T) {
	feed, endpoint := newLabExchangeFeed(t)
	u, _ := url.Parse(endpoint)
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: u.Scheme, Host: u.Host})
	blocked := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/me" {
			_, _ = fmt.Fprint(w, `{"id":11}`)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case blocked <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() { close(release); slow.Close() }()
	a, s := exchangeHost(t)
	c := syncCLI{a, t.TempDir()}
	connections := map[string]map[string]any{
		"default": {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"},
		"slow":    {"Server": slow.URL, "Account": "11", "Token": "schedule-test-token"},
		"out":     {"Server": server.URL, "Account": "11", "Provider": "amp", "Audience": "unused", "LoggedOut": true},
	}
	scheduledCredentials(t, c, connections)
	if got := scheduledRun(t, c, true); got.Attempted != 0 || got.Repos == nil {
		t.Fatal("empty selection", got)
	}
	// Create separate native Repos in one selected store; unavailable first,
	// healthy later, then paused and locally logged out. No checkout at run time.
	for _, name := range []string{"slow", "healthy", "paused", "out"} {
		dir := newGitRepoForSchedule(t)
		p := a
		p.dir = dir
		raw := labCLICommand(t, p, true, "init", "--json")
		var clone struct{ Repo string }
		if err := json.Unmarshal([]byte(raw), &clone); err != nil || clone.Repo == "" {
			t.Fatal("clone", raw, err)
		}
		connection, origin := "default", server.URL
		if name == "out" {
			connection = "out"
		}
		if name == "slow" {
			connection, origin = "slow", slow.URL
		}
		if _, err := s.PairExchangeConnection(labCtx, clone.Repo, origin+"/api/organizations/org/repos/"+name, connection, "11"); err != nil {
			t.Fatal(err)
		}
		if name == "paused" {
			if err := s.UnpairExchange(labCtx, clone.Repo); err != nil {
				t.Fatal(err)
			}
		}
	}
	preview := scheduledRun(t, c, true, "--dry-run")
	if preview.Attempted != 0 || preview.Skipped != 4 || feed.changeCount() != 0 {
		t.Fatal(preview)
	}
	for _, args := range [][]string{{"--repo", a.repo}, {"--server", server.URL}, {"--connection", "default"}, {"--repo-timeout", "0s"}} {
		if out, err := scheduledCommand(t, c, args...).CombinedOutput(); err == nil || !bytes.Contains(out, []byte("refusal.selection")) {
			t.Fatal("invalid all-bindings selection was accepted", args, string(out), err)
		}
	}
	got := scheduledRun(t, c, false, "--repo-timeout", "1s")
	if got.Attempted != 3 || got.Skipped != 1 || got.Failed != 2 {
		t.Fatal(got)
	}
	if got.Repos[0].Outcome != "failed" || !strings.Contains(got.Repos[0].Reason, "deadline exceeded") || got.Repos[1].Outcome != "succeeded" || !strings.Contains(got.Repos[3].Reason, "login required") {
		t.Fatal(got)
	}
	// Drain the deadline request notification before testing a real SIGTERM.
	<-blocked
	cmd := scheduledCommand(t, c)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocked:
	case <-time.After(10 * time.Second):
		t.Fatal("request never started")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("canceled process succeeded")
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || !got.Canceled || got.Attempted != 1 || got.Failed != 1 || got.Skipped != 3 {
		t.Fatal("cancellation summary", got, stdout.String(), stderr.String(), err)
	}
}

func newGitRepoForSchedule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return dir
}

func TestScheduledSyncCLIConcurrentBindingChanges(t *testing.T) {
	for _, phase := range []string{"pause-during-auth", "replace-before-attempt", "replace-during-attempt", "replace-during-download"} {
		t.Run(phase, func(t *testing.T) {
			a, s := exchangeHost(t)
			c := syncCLI{a, t.TempDir()}
			target := a.repo
			if phase == "replace-before-attempt" {
				p := a
				p.dir = newGitRepoForSchedule(t)
				var initialized struct{ Repo string }
				if err := json.Unmarshal([]byte(labCLICommand(t, p, true, "init", "--json")), &initialized); err != nil || initialized.Repo == "" {
					t.Fatal("init", initialized, err)
				}
				target = initialized.Repo
			}
			blocked, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			var requestsMu sync.Mutex
			var exchangePaths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Only the sweep's credential blocks; replacement pairing uses
				// another saved connection and can complete independently.
				block := r.URL.Path == "/api/me"
				if phase == "replace-during-download" {
					block = r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/changes")
				}
				if block && r.Header.Get("Authorization") == "Bearer gate-token" {
					once.Do(func() {
						close(blocked)
						select {
						case <-release:
						case <-r.Context().Done():
						}
					})
				}
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/api/me":
					_, _ = fmt.Fprint(w, `{"id":11}`)
				case strings.HasSuffix(r.URL.Path, "/changes"):
					requestsMu.Lock()
					exchangePaths = append(exchangePaths, r.URL.Path)
					requestsMu.Unlock()
					_, _ = fmt.Fprint(w, `{"changes":[],"cursor":0}`)
				default:
					_, _ = fmt.Fprint(w, `{"id":"replacement"}`)
				}
			}))
			var released sync.Once
			defer func() { released.Do(func() { close(release) }); server.Close() }()
			scheduledCredentials(t, c, map[string]map[string]any{
				"gate": {"Server": server.URL, "Account": "11", "Token": "gate-token"},
				"old":  {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"},
				"new":  {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"},
			})
			oldEndpoint := server.URL + "/api/organizations/org/repos/old"
			if phase == "replace-before-attempt" {
				if _, err := s.PairExchangeConnection(labCtx, a.repo, server.URL+"/api/organizations/org/repos/gate", "gate", "11"); err != nil {
					t.Fatal(err)
				}
			}
			connection := "gate"
			if phase == "replace-before-attempt" {
				connection = "old"
			}
			if _, err := s.PairExchangeConnection(labCtx, target, oldEndpoint, connection, "11"); err != nil {
				t.Fatal(err)
			}
			cmd := scheduledCommand(t, c)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			select {
			case <-blocked:
			case <-time.After(10 * time.Second):
				t.Fatal("sweep did not reach blocked request")
			}
			if phase == "pause-during-auth" {
				c.sync(t, true, "unpair", "--repo", target)
			} else {
				c.sync(t, true, "connection", "forget", connection, "--yes")
				c.sync(t, true, "pair", "--repo", target, "--connection", "new", "--org", "org", "--server-repo", "replacement")
			}
			released.Do(func() { close(release) })
			err := cmd.Wait()
			var got sweepSummary
			if e := json.Unmarshal(stdout.Bytes(), &got); e != nil {
				t.Fatal("summary", e, stdout.String(), stderr.String())
			}
			row := got.Repos[len(got.Repos)-1]
			switch phase {
			case "pause-during-auth":
				if err == nil || got.Failed != 1 {
					t.Fatal("paused attempt succeeded", got, stderr.String())
				}
				status, e := s.ExchangeStatus(labCtx, target)
				if e != nil || status.Active {
					t.Fatal("scheduled attempt reactivated paused binding", status, e)
				}
				if next := scheduledRun(t, c, true); next.Attempted != 0 || next.Skipped != 1 {
					t.Fatal("later sweep did not preserve pause", next)
				}
				requestsMu.Lock()
				exchanged := len(exchangePaths)
				requestsMu.Unlock()
				if exchanged != 0 {
					t.Fatal("paused binding exchanged work", exchanged)
				}
				// Explicit pairing still resumes, and ordinary single-Repo runs
				// retain their existing pass behavior.
				c.sync(t, true, "pair", "--repo", target, "--connection", "gate", "--org", "org", "--server-repo", "old")
				c.sync(t, true, "run", "--repo", target)
			case "replace-before-attempt":
				if err != nil || got.Failed != 0 || row.Outcome != "succeeded" || row.Endpoint != server.URL+"/api/organizations/org/repos/replacement" || row.Remaining == nil {
					t.Fatal("replacement attributed to stale destination", got, err, stderr.String())
				}
			case "replace-during-attempt", "replace-during-download":
				if err == nil || got.Failed != 1 || row.Outcome != "failed" || row.Endpoint != oldEndpoint || row.Remaining != nil || row.Sent != 0 || row.Received != 0 || row.Applied != 0 {
					t.Fatal("retired attempt reported replacement state", got, err, stderr.String())
				}
				if next := scheduledRun(t, c, true); next.Attempted != 1 || next.Repos[0].Endpoint != server.URL+"/api/organizations/org/repos/replacement" {
					t.Fatal("replacement did not remain usable", next)
				}
			}
		})
	}
}

func TestLaravelScheduledSyncCLI(t *testing.T) {
	f := startLaravelFixture(t)
	a, sa := exchangeHost(t)
	b, sb := exchangeHost(t)
	ca, cb := syncCLI{a, t.TempDir()}, syncCLI{b, t.TempDir()}
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-password-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i, c := range []syncCLI{ca, cb} {
		c.sync(t, true, "login", "--server", f.base, "--email", []string{"owner@example.test", "member@example.test"}[i], "--password-file", password)
		c.sync(t, true, "pair", "--org", f.Org, "--server-repo", f.Repo)
	}
	na, nb := ca.matter(t, "Laravel scheduled A"), cb.matter(t, "Laravel scheduled B")
	data := [][]byte{labFillBytes(store.SpillThreshold+317, 'q'), labFillBytes(store.SpillThreshold+911, 'z')}
	for i, c := range []syncCLI{ca, cb} {
		path := filepath.Join(t.TempDir(), "brief")
		if err := os.WriteFile(path, data[i], 0o600); err != nil {
			t.Fatal(err)
		}
		c.command(t, true, "plumbing", "brief", []string{na.Locator, nb.Locator}[i], "--file", path)
	}
	for _, c := range []syncCLI{ca, cb, ca} {
		got := scheduledRun(t, c, true)
		if got.Attempted != 1 || got.Repos[0].Remaining.Waiting != 0 || got.Repos[0].Remaining.Queued != 0 {
			t.Fatal("scheduled exchange did not complete catch-up", got)
		}
	}
	for i, s := range []*store.Store{sb, sa} {
		got, err := s.Content(labCtx, []store.Node{na, nb}[i].ID, store.KindBrief)
		if err != nil || !bytes.Equal(got, data[i]) {
			t.Fatal("Laravel scheduled exact bytes", len(got), err)
		}
	}
	beforeA, beforeB := labEvents(t, sa), labEvents(t, sb)
	for _, c := range []syncCLI{ca, cb} {
		got := scheduledRun(t, c, true)
		if got.Repos[0].Sent != 0 || got.Repos[0].Received != 0 || got.Repos[0].Applied != 0 {
			t.Fatal("idle Laravel run claimed effects", got)
		}
	}
	if !reflect.DeepEqual(beforeA, labEvents(t, sa)) || !reflect.DeepEqual(beforeB, labEvents(t, sb)) {
		t.Fatal("idle Laravel runs duplicated effects")
	}
	t.Logf("independent unattended CLI processes exchanged %d and %d exact blob bytes through Laravel/PostgreSQL; repeat runs added no effects", len(data[0]), len(data[1]))
}
