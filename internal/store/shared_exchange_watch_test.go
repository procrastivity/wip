//go:build sharedstoreexperiment

package store_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/procrastivity/wip/internal/store"
)

type watchRecord struct {
	Type  string
	Cycle int
	sweepSummary
	observed time.Time
}

type watchProcess struct {
	cmd     *exec.Cmd
	records chan watchRecord
	stderr  bytes.Buffer
}

func startWatch(t *testing.T, c syncCLI, args ...string) *watchProcess {
	t.Helper()
	w := &watchProcess{cmd: scheduledCommand(t, c), records: make(chan watchRecord, 32)}
	w.cmd.Args = append([]string{w.cmd.Path, "plumbing", "sync", "watch", "--json"}, args...)
	w.cmd.Stderr = &w.stderr
	stdout, err := w.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		if w.cmd.ProcessState == nil {
			_ = w.cmd.Process.Kill()
			_ = w.cmd.Wait()
		}
	})
	go func() {
		defer close(w.records)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			var record watchRecord
			if json.Unmarshal(scanner.Bytes(), &record) != nil {
				return
			}
			record.observed = time.Now()
			select {
			case w.records <- record:
			case <-done:
				return
			}
		}
	}()
	return w
}

func (w *watchProcess) next(t *testing.T) watchRecord {
	t.Helper()
	select {
	case r, ok := <-w.records:
		if !ok {
			t.Fatal("watch output ended unexpectedly")
		}
		return r
	case <-time.After(15 * time.Second):
		t.Fatal("watch did not complete a cycle")
		return watchRecord{}
	}
}

func (w *watchProcess) until(t *testing.T, predicate func(watchRecord) bool) watchRecord {
	t.Helper()
	for n := 0; n < 50; n++ {
		r := w.next(t)
		if predicate(r) {
			return r
		}
	}
	t.Fatal("watch did not reach expected state")
	return watchRecord{}
}

func (w *watchProcess) stop(t *testing.T) {
	t.Helper()
	if err := w.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	w.until(t, func(r watchRecord) bool { return r.Type == "stopped" })
	if err := w.cmd.Wait(); err != nil {
		t.Fatal("watch exit", err, w.stderr.String())
	}
}

// The actual binary watches actual stores through Laravel/PostgreSQL. Only
// transport faults are injected; feed, blobs, receipts and application are real.
func TestLaravelForegroundWatchCLI(t *testing.T) {
	f := startLaravelFixture(t)
	u, _ := url.Parse(f.base)
	proxy := httputil.NewSingleHostReverseProxy(u)
	var lose atomic.Bool
	proxy.ModifyResponse = func(resp *http.Response) error {
		if resp.Request.Method == "POST" && strings.HasSuffix(resp.Request.URL.Path, "/changes") && resp.StatusCode < 300 && lose.Swap(false) {
			return fmt.Errorf("injected loss after real commit")
		}
		return nil
	}
	var block atomic.Bool
	blocked := make(chan struct{}, 8)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/changes") && block.Load() {
			select {
			case blocked <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer func() { close(release); server.Close() }()
	a, sa := exchangeHost(t)
	b, sb := exchangeHost(t)
	ca, cb := syncCLI{a, t.TempDir()}, syncCLI{b, t.TempDir()}
	for i, c := range []syncCLI{ca, cb} {
		scheduledCredentials(t, c, map[string]map[string]any{"default": {"Server": server.URL, "Token": []string{f.Owner, f.Member}[i]}})
		c.sync(t, true, "pair", "--org", f.Org, "--server-repo", f.Repo)
	}
	na, nb := ca.matter(t, "Foreground A"), cb.matter(t, "Foreground B")
	data := [][]byte{labFillBytes(store.SpillThreshold+319, 'w'), labFillBytes(store.SpillThreshold+937, 'x')}
	for i, c := range []syncCLI{ca, cb} {
		path := filepath.Join(t.TempDir(), "brief")
		if err := os.WriteFile(path, data[i], 0o600); err != nil {
			t.Fatal(err)
		}
		c.command(t, true, "plumbing", "brief", []string{na.Locator, nb.Locator}[i], "--file", path)
	}
	// First pass is immediate, despite a long configured interval.
	wa := startWatch(t, ca, "--all", "--interval", "1h")
	if first := wa.next(t); first.Cycle != 1 || first.Failed != 0 || first.Repos[0].Sent != 2 {
		t.Fatal("first catch-up", first)
	}
	if err := wa.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	wa.until(t, func(r watchRecord) bool { return r.Type == "stopped" })
	if err := wa.cmd.Wait(); err != nil {
		t.Fatal("Ctrl+C exit", err)
	}
	wb := startWatch(t, cb, "--repo", b.repo, "--interval", "80ms")
	wb.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 && r.Repos[0].Received >= 2 })
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	wa.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 && r.Repos[0].Received >= 2 })
	for i, s := range []*store.Store{sb, sa} {
		got, err := s.Content(labCtx, []store.Node{na, nb}[i].ID, store.KindBrief)
		if err != nil || !bytes.Equal(got, data[i]) {
			t.Fatal("exact bidirectional bytes", i, len(got), err)
		}
	}
	wa.stop(t)
	wb.stop(t)
	// A lost committed upload is retried by this same watch, not a new run.
	ca.matter(t, "Lost upload reply")
	lose.Store(true)
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	if r := wa.next(t); r.Failed != 1 || r.Repos[0].Remaining.Queued == 0 {
		t.Fatal("lost reply", r)
	}
	wa.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 && r.Repos[0].Remaining.Queued == 0 })
	f.stop()
	wa.until(t, func(r watchRecord) bool { return r.Failed == 1 })
	f.start(t)
	recovered := wa.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 })
	if !strings.Contains(recovered.Repos[0].Reason, "recovered") {
		t.Fatal("outage recovery not reported", recovered)
	}
	wa.stop(t)
	// Cancel while receiving, AFTER an upload has been acknowledged. New
	// local writes remain usable and are caught by restart; no lifetime lock.
	ca.matter(t, "Acknowledged before cancellation")
	block.Store(true)
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	select {
	case <-blocked:
	case <-time.After(10 * time.Second):
		t.Fatal("no blocked download")
	}
	status, err := sa.ExchangeStatus(labCtx, a.repo)
	if err != nil || status.Categories.Queued != 0 {
		t.Fatal("upload not committed before block", status, err)
	}
	late := ca.matter(t, "Written during blocked receive")
	wa.stop(t)
	block.Store(false)
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	wa.until(t, func(r watchRecord) bool { return r.Failed == 0 && r.Attempted == 1 && r.Repos[0].Sent == 1 })
	// Another watch and manual pass may overlap the same store safely.
	other := startWatch(t, ca, "--all", "--interval", "80ms")
	other.next(t)
	scheduledRun(t, ca, true)
	other.stop(t)
	wb = startWatch(t, cb, "--all", "--interval", "80ms")
	wb.until(t, func(r watchRecord) bool { return r.Failed == 0 && r.Attempted == 1 && r.Repos[0].Received >= 3 })
	if _, err := sb.Node(labCtx, late.ID); err != nil {
		t.Fatal("restart lost late work", err)
	}
	wa.stop(t)
	wb.stop(t)
	beforeA, beforeB := labEvents(t, sa), labEvents(t, sb)
	for _, c := range []syncCLI{ca, cb} {
		w := startWatch(t, c, "--all", "--interval", "80ms")
		for n := 0; n < 3; n++ {
			if r := w.next(t); r.Failed != 0 || r.Repos[0].Sent != 0 || r.Repos[0].Received != 0 || r.Repos[0].Applied != 0 {
				t.Fatal("idle duplicate effects", r)
			}
		}
		w.stop(t)
	}
	if !reflect.DeepEqual(beforeA, labEvents(t, sa)) || !reflect.DeepEqual(beforeB, labEvents(t, sb)) {
		t.Fatal("watch duplicated events")
	}
	// Coordination uses the same live watch, not a direct exchange call.
	var dispatch store.Dispatch
	if err := json.Unmarshal([]byte(ca.command(t, true, "plumbing", "dispatch", "start", na.Locator)), &dispatch); err != nil || dispatch.Claim == "" {
		t.Fatal("start ownership", dispatch, err)
	}
	ca.command(t, true, "next", "--set", na.Locator)
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	wa.until(t, func(r watchRecord) bool { return r.Failed == 0 && r.Attempted == 1 && r.Repos[0].Sent >= 2 })
	wb = startWatch(t, cb, "--all", "--interval", "80ms")
	wb.until(t, func(r watchRecord) bool { return r.Failed == 0 && r.Attempted == 1 && r.Repos[0].Applied >= 2 })
	claims, err := sb.Ownership(labCtx, na.ID)
	if err != nil || len(claims) != 1 || claims[0].ID != dispatch.Claim {
		t.Fatal("watch ownership", claims, err)
	}
	reports, err := sb.ReportedAttention(labCtx, b.repo)
	if err != nil || len(reports) != 1 || reports[0].Node != na.ID {
		t.Fatal("watch attention", reports, err)
	}
	previousRevision := reports[0].Revision
	if err := json.Unmarshal([]byte(cb.command(t, true, "plumbing", "dispatch", "ownership", na.Locator)), new(store.MatterCoordination)); err != nil {
		t.Fatal(err)
	}
	cb.command(t, false, "plumbing", "dispatch", "start", na.Locator)
	ca.command(t, true, "next", "--clear")
	ca.command(t, true, "plumbing", "dispatch", "release", dispatch.Claim)
	// These separate local commands can cross different upload/receive cycles.
	// Wait for both exact domain effects, not an incidental per-cycle count.
	wb.until(t, func(r watchRecord) bool {
		claims, claimErr := sb.Ownership(labCtx, na.ID)
		reports, reportErr := sb.ReportedAttention(labCtx, b.repo)
		return r.Failed == 0 && claimErr == nil && reportErr == nil && len(claims) == 0 && len(reports) == 1 && reports[0].Node == "" && reports[0].Revision == previousRevision+1
	})
	claims, err = sb.Ownership(labCtx, na.ID)
	if err != nil || len(claims) != 0 {
		t.Fatal("watch release", claims, err)
	}
	reports, err = sb.ReportedAttention(labCtx, b.repo)
	if err != nil || len(reports) != 1 || reports[0].Node != "" || reports[0].Revision != previousRevision+1 {
		t.Fatal("watch attention clear", reports, err)
	}
	wa.stop(t)
	wb.stop(t)
	// One failing retained Repo must not prevent a different Repo's actual
	// Laravel upload. The failed destination is disposable synthetic HTTP.
	unavailable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer unavailable.Close()
	p := a
	p.dir = newGitRepoForSchedule(t)
	var extra struct{ Repo string }
	if err := json.Unmarshal([]byte(labCLICommand(t, p, true, "init", "--json")), &extra); err != nil {
		t.Fatal(err)
	}
	account := fmt.Sprint(fixtureMe(t, f, f.Owner))
	scheduledCredentials(t, ca, map[string]map[string]any{
		"default":     {"Server": server.URL, "Account": account, "Token": f.Owner},
		"unavailable": {"Server": unavailable.URL, "Account": account, "Token": "schedule-test-token"},
	})
	if _, err := sa.PairExchangeConnection(labCtx, extra.Repo, unavailable.URL+"/api/organizations/org/repos/unavailable", "unavailable", account); err != nil {
		t.Fatal(err)
	}
	isolated := ca.matter(t, "Healthy Repo during other Repo outage")
	wa = startWatch(t, ca, "--all", "--interval", "80ms")
	wa.until(t, func(r watchRecord) bool { return r.Attempted == 2 && r.Failed == 1 })
	wb = startWatch(t, cb, "--all", "--interval", "80ms")
	wb.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 && r.Repos[0].Applied >= 1 })
	if _, err := sb.Node(labCtx, isolated.ID); err != nil {
		t.Fatal("failed Repo blocked real Laravel delivery", err)
	}
	wa.stop(t)
	wb.stop(t)
	t.Logf("real Laravel/PostgreSQL watch: immediate first pass, %d/%d exact bytes, lost committed reply recovery, in-flight cancellation/restart, live local write, concurrent watch/manual run, idle dedup", len(data[0]), len(data[1]))
	t.Log("combined ownership/watch: exact claim and attention target propagated; remote start refused; named release and attention clear propagated")
	t.Log("actual Laravel process stop/start recovered in same watcher; separate synthetic failed destination did not block real Laravel delivery")
}

func TestForegroundWatchSelectionAndHolds(t *testing.T) {
	a, s := exchangeHost(t)
	c := syncCLI{a, t.TempDir()}
	var gate atomic.Int32
	entered := []chan struct{}{make(chan struct{}), make(chan struct{})}
	release := []chan struct{}{make(chan struct{}), make(chan struct{})}
	var released [2]atomic.Bool
	unblock := func(i int) {
		if released[i].CompareAndSwap(false, true) {
			close(release[i])
		}
	}
	var requests, active, peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		phase := int32(0)
		if r.URL.Path == "/api/me" {
			phase = 1
		}
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/changes") {
			phase = 2
		}
		if phase != 0 && gate.CompareAndSwap(phase, 0) {
			close(entered[phase-1])
			select {
			case <-release[phase-1]:
			case <-r.Context().Done():
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/me":
			_, _ = fmt.Fprint(w, `{"id":11}`)
		case r.URL.Path == "/api/token":
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/changes"):
			_, _ = fmt.Fprint(w, `{"changes":[],"cursor":0}`)
		default:
			_, _ = fmt.Fprint(w, `{"id":"repo"}`)
		}
	}))
	defer func() { unblock(0); unblock(1); server.Close() }()
	var failing atomic.Bool
	failing.Store(true)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(503)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":11,"changes":[],"cursor":0}`)
	}))
	defer broken.Close()
	credentials := map[string]map[string]any{
		"default": {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"},
		"broken":  {"Server": broken.URL, "Account": "11", "Token": "schedule-test-token"},
	}
	scheduledCredentials(t, c, credentials)
	for _, args := range [][]string{
		{"--all", "--interval", "0s"},
		{"--all", "--interval", "-1s"},
		{"--all", "--repo-timeout", "0s"},
		{"--all", "--repo", a.repo},
		{"--all", "--connection", "default"},
		{"--all", "--server", server.URL},
	} {
		c.sync(t, false, append([]string{"watch"}, args...)...)
	}
	w := startWatch(t, c, "--all", "--interval", "100ms", "--repo-timeout", "1s")
	if r := w.next(t); r.Attempted != 0 || len(r.Repos) != 0 || requests.Load() != 0 {
		t.Fatal("empty inventory", r)
	}
	// Bindings created AFTER startup are selected without restarting watch.
	if _, err := s.PairExchangeConnection(labCtx, a.repo, server.URL+"/api/organizations/org/repos/repo", "default", "11"); err != nil {
		t.Fatal(err)
	}
	p := a
	p.dir = newGitRepoForSchedule(t)
	var clone struct{ Repo string }
	if err := json.Unmarshal([]byte(labCLICommand(t, p, true, "init", "--json")), &clone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PairExchangeConnection(labCtx, clone.Repo, broken.URL+"/api/organizations/org/repos/repo", "broken", "11"); err != nil {
		t.Fatal(err)
	}
	w.until(t, func(r watchRecord) bool { return r.Attempted == 2 && r.Failed == 1 })
	w.until(t, func(r watchRecord) bool { return r.Attempted == 1 && r.Failed == 0 && r.Skipped == 1 })
	failing.Store(false)
	completed := w.until(t, func(r watchRecord) bool { return r.Attempted == 2 && r.Failed == 0 }).observed
	if elapsed := w.next(t).observed.Sub(completed); elapsed < 90*time.Millisecond {
		t.Fatal("cycle did not wait after completion", elapsed)
	}
	// A pause while authentication is admitted may not be undone by its reply.
	gate.Store(1)
	select {
	case <-entered[0]:
	case <-time.After(5 * time.Second):
		t.Fatal("auth barrier")
	}
	beforeRequests := requests.Load()
	time.Sleep(250 * time.Millisecond) // More than two intervals, with one pass held open.
	if requests.Load() != beforeRequests || peak.Load() != 1 {
		t.Fatal("watch overlapped or accumulated cycles during slow authentication", requests.Load(), beforeRequests, peak.Load())
	}
	c.sync(t, true, "unpair", "--repo", a.repo)
	unblock(0)
	w.until(t, func(r watchRecord) bool { return r.Failed == 1 })
	w.until(t, func(r watchRecord) bool { return r.Skipped == 1 && r.Attempted == 1 && r.Failed == 0 })
	status, err := s.ExchangeStatus(labCtx, a.repo)
	if err != nil || status.Active {
		t.Fatal("watch undid pause", status, err)
	}
	c.sync(t, true, "pair", "--repo", a.repo, "--connection", "default", "--org", "org", "--server-repo", "repo")
	gate.Store(2)
	select {
	case <-entered[1]:
	case <-time.After(5 * time.Second):
		t.Fatal("download barrier")
	}
	c.sync(t, true, "connection", "forget", "default", "--yes")
	scheduledCredentials(t, c, credentials)
	c.sync(t, true, "pair", "--repo", a.repo, "--connection", "default", "--org", "org", "--server-repo", "repo")
	unblock(1)
	retired := w.until(t, func(r watchRecord) bool { return r.Failed == 1 })
	for _, row := range retired.Repos {
		if row.LocalRepo == a.repo && (row.Remaining != nil || row.Sent != 0 || row.Received != 0 || row.Applied != 0) {
			t.Fatal("old attempt attributed new association", row)
		}
	}
	w.until(t, func(r watchRecord) bool { return r.Attempted == 2 && r.Failed == 0 })
	c.sync(t, true, "logout")
	r := w.until(t, func(r watchRecord) bool { return r.Failed == 1 })
	found := false
	for _, row := range r.Repos {
		if row.LocalRepo == a.repo {
			found = strings.Contains(row.Reason, "action required")
		}
	}
	if !found {
		t.Fatal("logout did not report action required", r)
	}
	scheduledCredentials(t, c, credentials)
	w.until(t, func(r watchRecord) bool { return r.Attempted == 2 && r.Failed == 0 })
	w.stop(t)
	// Pair/logout commands overlap intentionally, so peak is observational;
	// the cadence assertion above isolates the watch's nonoverlapping cycles.
	t.Logf("real CLI/store with synthetic HTTP: new bindings selected; independent retry/recovery; completion cadence; pause/auth and forget/download fences; logout/action-required/re-login; peak HTTP concurrency including manual commands=%d", peak.Load())
}

func TestForegroundWatchExchangeRefusals(t *testing.T) {
	for _, route := range []string{"/publisher-registrations", "/changes", "/blobs/"} {
		for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable} {
			t.Run(fmt.Sprintf("%s/%d", route, status), func(t *testing.T) {
				a, s := exchangeHost(t)
				c := syncCLI{a, t.TempDir()}
				var denied atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch {
					case r.URL.Path == "/api/me":
						_, _ = fmt.Fprint(w, `{"id":11}`)
					case strings.Contains(r.URL.Path, route):
						denied.Add(1)
						w.WriteHeader(status)
					default:
						_, _ = fmt.Fprint(w, `{"changes":[],"cursor":0}`)
					}
				}))
				defer server.Close()
				scheduledCredentials(t, c, map[string]map[string]any{
					"default": {"Server": server.URL, "Account": "11", "Token": "schedule-test-token"},
				})
				if _, err := s.PairExchangeConnection(labCtx, a.repo, server.URL+"/api/organizations/org/repos/repo", "default", "11"); err != nil {
					t.Fatal(err)
				}
				if route == "/blobs/" {
					n := c.matter(t, "Spilled brief")
					path := filepath.Join(t.TempDir(), "brief")
					if err := os.WriteFile(path, labFillBytes(store.SpillThreshold+13, 'r'), 0o600); err != nil {
						t.Fatal(err)
					}
					c.command(t, true, "plumbing", "brief", n.Locator, "--file", path)
				}
				w := startWatch(t, c, "--all", "--interval", "1h")
				r := w.next(t)
				w.stop(t)
				if denied.Load() != 1 || r.Failed != 1 || len(r.Repos) != 1 {
					t.Fatal("expected exchange-phase failure after successful authentication", denied.Load(), r)
				}
				wantAction := status == http.StatusUnauthorized || status == http.StatusForbidden
				if strings.Contains(r.Repos[0].Reason, "action required") != wantAction || !strings.Contains(r.Repos[0].Reason, fmt.Sprint(status)) {
					t.Fatalf("exchange HTTP %d action required=%v: %+v", status, wantAction, r)
				}
			})
		}
	}
}
