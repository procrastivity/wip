package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/procrastivity/wip/internal/testenv"
)

func TestSyncRemoteRouting(t *testing.T) {
	const definitions = "sync:\n  connections:\n    personal: {server: 'https://personal.example.invalid'}\n    work: {server: 'https://work.example.invalid'}\n  routes:\n"
	const rules = "    - {repo: 'github.com/**', connection: personal}\n    - {repo: 'github.com/Employer/**', connection: work}\n    - {repo: 'github.com/Employer/Special', connection: personal}\n    - {repo: '**', connection: work}\n"
	for _, tc := range []struct {
		remote, rule, extra string
		fail                bool
	}{
		{"git@GitHub.COM:Me/Repo.git", "github.com/**", "", false},
		{"https://GitHub.COM:443/Me/Repo.git", "github.com/**", "", false},
		{"git@github.com:Employer/Repo.git", "github.com/Employer/**", "", false},
		{"git@github.com:Employer/Special.git", "github.com/Employer/Special", "", false},
		{"git@github.com:Employer-other/Repo.git", "github.com/**", "", false},
		{"git@github.com:employer/Repo.git", "github.com/**", "", false},
		{"https://github.com.evil.example/Me/Repo", "**", "", false},
		{"ssh://git@github.com:2222/Me/Repo", "**", "", false},
		{"ssh://git@github.com:2222/Me/Repo", "github.com:2222/**", "    - {repo: 'github.com:2222/**', connection: personal}\n", false},
		{"git@github.com:Me/Repo", "", "    - {repo: 'github.com/**', connection: work}\n", true},
		{"", "", "", true},
		{"git@github.com:Me/Repo", "", "    - {repo: 'github.com/*/bad', connection: work}\n", true},
		{"git@github.com:Me/Repo", "", "    - {repo: 'other.invalid/**', connection: missing}\n", true},
	} {
		name := tc.remote + tc.extra
		if name == "" {
			name = "remote-less-unadopted"
		}
		t.Run(name, func(t *testing.T) {
			dir := newGitRepo(t, "route")
			home := t.TempDir()
			env := append(syncConfigEnv(home), "WIP_DB_PATH="+filepath.Join(t.TempDir(), "local.db"))
			if tc.remote != "" {
				if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", tc.remote).CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			}
			if r := runInDir(t, dir, env, "init"); r.exitCode != 0 {
				t.Fatal(r)
			}
			if tc.remote == "" {
				// Merely adding a remote cannot make route adopt its identity.
				if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", "git@github.com:Me/Later.git").CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			}
			before, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, "wip", "config.yaml")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(definitions+rules+tc.extra), 0o600); err != nil {
				t.Fatal(err)
			}
			r := runInDir(t, dir, env, "--json", "plumbing", "sync", "route")
			if (r.exitCode != 0) != tc.fail {
				t.Fatal(r)
			}
			if !tc.fail {
				var out struct {
					Selection struct {
						Rule, Connection  string
						CredentialPresent bool
					}
				}
				if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Selection.Rule != tc.rule || out.Selection.CredentialPresent {
					t.Fatal(r, err)
				}
			}
			after, _ := os.ReadFile(filepath.Join(dir, ".git", "config"))
			if string(before) != string(after) {
				t.Fatal("route changed Git configuration")
			}
			if _, err := os.Stat(syncCredentialFile(home)); !os.IsNotExist(err) {
				t.Fatal("route wrote credential state", err)
			}
			if err := os.WriteFile(path, []byte(definitions+"    - {repo: 'unmatched.invalid/**', connection: work}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if r := runInDir(t, dir, env, "plumbing", "sync", "route"); r.exitCode != 1 || !strings.Contains(r.stderr, "no route") {
				t.Fatal("unmatched route guessed a destination", r)
			}
			// Bad routes cannot poison ordinary local work or explicit selection.
			if err := os.WriteFile(path, []byte(definitions+"    malformed: route\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if r := runInDir(t, dir, env, "plumbing", "matter", "create", "--title", "Still local"); r.exitCode != 0 {
				t.Fatal(r)
			}
			if r := runInDir(t, dir, env, "plumbing", "sync", "pair", "--connection", "work", "--org", "explicit", "--server-repo", "explicit", "--dry-run"); r.exitCode != 0 {
				t.Fatal(r)
			}
			if r := runInDir(t, dir, env, "plumbing", "sync", "pair", "--server", "https://unconfigured.example.invalid", "--org", "explicit", "--server-repo", "explicit", "--dry-run"); r.exitCode != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestSyncNamedCredentialConcurrency(t *testing.T) {
	testenv.SkipIfNoTCP(t)
	dir, home := newGitRepo(t, "named-auth"), t.TempDir()
	env := append(syncConfigEnv(home), "WIP_DB_PATH="+filepath.Join(t.TempDir(), "native.db"))
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("dummy-named-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	var tokens sync.Map
	var serial, issued, revoked atomic.Int32
	barrier := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sanctum/csrf-cookie", "/user/confirm-password", "/logout":
			w.WriteHeader(204)
		case "/login":
			var input struct{ Email string }
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				w.WriteHeader(422)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "account", Value: input.Email})
		case "/tokens":
			cookie, err := r.Cookie("account")
			if err != nil {
				w.WriteHeader(401)
				return
			}
			id := "11"
			if cookie.Value == "two@example.test" {
				id = "22"
			}
			token := fmt.Sprintf("dummy-token-%d", serial.Add(1))
			tokens.Store(token, id)
			if issued.Add(1) == 2 {
				close(barrier)
			}
			<-barrier
			_, _ = fmt.Fprintf(w, `{"token":%q}`, token)
		case "/api/me":
			id, ok := tokens.Load(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			if !ok {
				w.WriteHeader(401)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":%s}`, id)
		case "/api/token":
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if _, ok := tokens.LoadAndDelete(token); !ok {
				w.WriteHeader(401)
				return
			}
			revoked.Add(1)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	login := func(name, email string) result {
		return runInDir(t, dir, env, "--json", "plumbing", "sync", "login", "--connection", name, "--server", server.URL, "--email", email, "--password-file", password)
	}
	results := make(chan result, 2)
	for name, email := range map[string]string{"personal": "one@example.test", "work": "two@example.test"} {
		go func() { results <- login(name, email) }()
	}
	for range 2 {
		if r := <-results; r.exitCode != 0 {
			t.Fatal(r)
		}
	}
	read := func() map[string]struct{ Server, Account, Token string } {
		raw, err := os.ReadFile(syncCredentialFile(home))
		if err != nil {
			t.Fatal(err)
		}
		var r struct {
			Version     int
			Connections map[string]struct{ Server, Account, Token string }
		}
		if json.Unmarshal(raw, &r) != nil || r.Version != 1 {
			t.Fatal("invalid registry")
		}
		return r.Connections
	}
	initial := read()
	if len(initial) != 2 || initial["personal"].Account != "11" || initial["work"].Account != "22" || initial["personal"].Token == initial["work"].Token {
		t.Fatal("lost entry or account conflation")
	}
	if r := runInDir(t, dir, env, "--json", "plumbing", "sync", "connections"); r.exitCode != 0 || strings.Contains(r.stdout, "dummy-token-") {
		t.Fatal(r)
	}
	if r := runInDir(t, dir, env, "plumbing", "sync", "logout", "--connection", "work"); r.exitCode != 0 {
		t.Fatal(r)
	}
	if after := read(); after["work"].Token != "" || after["work"].Account != "22" || !reflect.DeepEqual(after["personal"], initial["personal"]) {
		t.Fatal("logout crossed connection boundary")
	}
	if r := runInDir(t, dir, env, "--json", "plumbing", "sync", "repos", "--connection", "work"); r.exitCode == 0 || !strings.Contains(r.stderr, `"code":"refusal.credentials"`) || !strings.Contains(r.stderr, "login required") {
		t.Fatal("logged-out credentials did not report an actionable refusal", r)
	}
	if r := login("work", "one@example.test"); r.exitCode != 1 || !strings.Contains(r.stderr, "account is immutable") {
		t.Fatal(r)
	}
	if revoked.Load() != 2 || read()["work"].Token != "" {
		t.Fatal("failed identity replacement did not revoke its newly issued token")
	}
	if r := login("work", "two@example.test"); r.exitCode != 0 {
		t.Fatal(r)
	}
	// A concurrent login cannot overwrite a newer winner for the same name.
	if r := runInDir(t, dir, env, "plumbing", "sync", "logout", "--connection", "work"); r.exitCode != 0 {
		t.Fatal(r)
	}
	for range 2 {
		go func() { results <- login("work", "two@example.test") }()
	}
	winners := 0
	for range 2 {
		r := <-results
		if r.exitCode == 0 {
			winners++
		}
	}
	if winners != 1 || read()["work"].Token == "" || !reflect.DeepEqual(read()["personal"], initial["personal"]) {
		t.Fatal("concurrent same-name login did not preserve one winner and other entries", winners)
	}
}

func fakeAmp(t *testing.T) (string, string) {
	t.Helper()
	dir, calls := t.TempDir(), filepath.Join(t.TempDir(), "amp-calls")
	script := `#!/bin/sh
printf 'called\n' >> "$AMP_TEST_CALLS"
if [ "$AMP_TEST_FAIL" = 1 ]; then
  printf 'synthetic-proof-must-not-leak\n' >&2
  exit 1
fi
[ "$#" = 4 ] && [ "$1" = orb ] && [ "$2" = id-token ] && [ "$3" = --audience ] && [ "$4" = urn:wip:test ] || exit 2
printf 'synthetic-proof-%s\n' "$$"
`
	if err := os.WriteFile(filepath.Join(dir, "amp"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), "AMP_TEST_CALLS=" + calls
}

func TestSyncAmpNamedLifecycle(t *testing.T) {
	testenv.SkipIfNoTCP(t)
	dir, home := newGitRepo(t, "amp-auth"), t.TempDir()
	path, calls := fakeAmp(t)
	env := append(syncConfigEnv(home), path, calls, "WIP_DB_PATH="+filepath.Join(t.TempDir(), "local.db"))
	var linked atomic.Bool
	var account, exchanges, revokes, links, polls, reads, deletes atomic.Int32
	account.Store(11)
	var tokens, proofs sync.Map
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if strings.HasPrefix(r.URL.Path, "/api/amp/") {
			if !strings.HasPrefix(auth, "synthetic-proof-") || r.Method != "POST" {
				w.WriteHeader(401)
				return
			}
			if _, used := proofs.LoadOrStore(auth, true); used {
				w.WriteHeader(409)
				return
			}
			switch r.URL.Path {
			case "/api/amp/link-requests":
				links.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "fixture-request", "comparison_code": "ABCD1234", "approval_url": "http://" + r.Host + "/account/connections/amp/authorize/fixture-request", "expires_at": time.Now().Add(time.Minute)})
			case "/api/amp/link-requests/fixture-request/status":
				if polls.Add(1) == 1 {
					_, _ = fmt.Fprint(w, `{"status":"pending"}`)
				} else {
					linked.Store(true)
					_, _ = fmt.Fprint(w, `{"status":"approved"}`)
				}
			case "/api/amp/token":
				if !linked.Load() {
					w.WriteHeader(403)
					_, _ = fmt.Fprint(w, `{"message":"Amp identity is not linked to a Wip account."}`)
					return
				}
				token := fmt.Sprintf("synthetic-wip-secret-%d", exchanges.Add(1))
				tokens.Store(token, account.Load())
				// Deliberately inside the renewal window, not a test-only limit
				// in the client. Every later request must obtain fresh proof.
				_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "token_type": "Bearer", "expires_at": time.Now().Add(15 * time.Second)})
			default:
				w.WriteHeader(404)
			}
			return
		}
		id, ok := tokens.Load(auth)
		if !ok || !linked.Load() {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			_, _ = fmt.Fprintf(w, `{"id":%d}`, id)
		case "/api/token":
			tokens.Delete(auth)
			revokes.Add(1)
			w.WriteHeader(204)
		case "/api/organizations":
			reads.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"org-one"}],"next_page_url":null}`)
		case "/api/organizations/org-one/repos":
			reads.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"repo-one"}],"next_page_url":null}`)
		case "/api/organizations/org-one/repos/repo-one/deletion":
			_, _ = fmt.Fprint(w, `{"repo":{"id":"repo-one","name":"Fixture"},"changes":0,"publisher_registrations":0}`)
		case "/api/organizations/org-one/repos/repo-one":
			if deletes.Add(1) == 1 {
				w.WriteHeader(401)
			} else {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	command := func(args ...string) result {
		return runInDir(t, dir, env, append([]string{"--json", "plumbing", "sync"}, args...)...)
	}
	login := []string{"login", "--auth", "amp", "--connection", "orb", "--server", server.URL, "--audience", "urn:wip:test"}
	if r := command(login...); r.exitCode == 0 || !strings.Contains(r.stderr, "not linked to a Wip account") || links.Load() != 0 {
		t.Fatal("ordinary login must not silently initiate consent", r)
	}
	if r := command(append(login, "--link")...); r.exitCode != 0 || !strings.Contains(r.stderr, "ABCD1234") || strings.Contains(r.stdout+r.stderr, "synthetic-") {
		t.Fatal(r)
	}
	read := func() []byte {
		raw, err := os.ReadFile(syncCredentialFile(home))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "synthetic-") || !strings.Contains(string(raw), `"Account":"11"`) || !strings.Contains(string(raw), `"Provider":"amp"`) {
			t.Fatal("provider metadata must pin account without persisting credentials")
		}
		return raw
	}
	initial := string(read())
	if revokes.Load() != 1 {
		t.Fatal("login verification token not revoked")
	}
	before := exchanges.Load()
	if r := command("repos", "--connection", "orb"); r.exitCode != 0 || !strings.Contains(r.stdout, "repo-one") {
		t.Fatal(r)
	}
	if exchanges.Load()-before < 3 || reads.Load() != 2 || string(read()) != initial {
		t.Fatal("JSON requests did not renew in memory without changing the registry")
	}
	for i, message := range []string{"deletion not confirmed", "remote_outcome_unknown"} {
		if r := command("repo", "delete", "--connection", "orb", "--org", "org-one", "--server-repo", "repo-one", "--yes"); r.exitCode == 0 || !strings.Contains(r.stderr, message) || deletes.Load() != int32(i+1) {
			t.Fatal("administrative request was replayed after refusal or lost response", r)
		}
	}
	// Offline reads/local work and logout do not even invoke a failing Amp.
	callsPath := strings.TrimPrefix(calls, "AMP_TEST_CALLS=")
	beforeCalls, _ := os.ReadFile(callsPath)
	env = append(env, "AMP_TEST_FAIL=1")
	if r := runInDir(t, dir, env, "init"); r.exitCode != 0 {
		t.Fatal(r)
	}
	if r := runInDir(t, dir, env, "plumbing", "matter", "create", "--title", "Still offline with Amp unavailable"); r.exitCode != 0 {
		t.Fatal(r)
	}
	for _, args := range [][]string{{"connections"}, {"status"}, {"run", "--dry-run"}, {"logout", "--connection", "orb"}} {
		if r := command(args...); r.exitCode != 0 || strings.Contains(r.stdout+r.stderr, "synthetic-") {
			t.Fatal(r)
		}
	}
	afterCalls, _ := os.ReadFile(callsPath)
	if string(beforeCalls) != string(afterCalls) {
		t.Fatal("offline operation or logout invoked Amp")
	}
	if r := command("repos", "--connection", "orb"); r.exitCode == 0 || !strings.Contains(r.stderr, `"code":"refusal.credentials"`) || !strings.Contains(r.stderr, "login required") {
		t.Fatal("Amp logout did not report an actionable refusal", r)
	}
	env = append(env, "AMP_TEST_FAIL=0")
	account.Store(22)
	if r := command(login...); r.exitCode == 0 || !strings.Contains(r.stderr, "differs from saved identity") {
		t.Fatal("login rebound account", r)
	}
	read()
	account.Store(11)
	if r := command(login...); r.exitCode != 0 || links.Load() != 1 {
		t.Fatal("new runtime should reuse association without consent", r)
	}
	account.Store(22)
	previousReads := reads.Load()
	if r := command("repos", "--connection", "orb"); r.exitCode == 0 || !strings.Contains(r.stderr, "differs from saved identity") || reads.Load() != previousReads {
		t.Fatal("renewal crossed account boundary", r)
	}
	account.Store(11)
	linked.Store(false)
	if r := command("repos", "--connection", "orb"); r.exitCode == 0 || links.Load() != 1 {
		t.Fatal("revocation was bypassed or re-link initiated automatically", r)
	}
	linked.Store(true)
	env = append(env, "AMP_TEST_FAIL=1")
	if r := command("repos", "--connection", "orb"); r.exitCode == 0 || !strings.Contains(r.stderr, "runtime Orb") || strings.Contains(r.stderr+r.stdout, "synthetic-proof") {
		t.Fatal("Amp failure leaked credential or fell back", r)
	}
}

func TestSyncAmpLogoutFencesActivePass(t *testing.T) {
	testenv.SkipIfNoTCP(t)
	for _, blockPath := range []string{"/api/amp/token", "/api/organizations"} {
		t.Run(blockPath, func(t *testing.T) {
			dir, home := newGitRepo(t, "amp-logout"), t.TempDir()
			path, calls := fakeAmp(t)
			env := append(syncConfigEnv(home), path, calls, "WIP_DB_PATH="+filepath.Join(t.TempDir(), "native.db"))
			entered, released := make(chan struct{}), make(chan struct{})
			var release sync.Once
			defer release.Do(func() { close(released) })
			var block atomic.Bool
			var serial, repoReads atomic.Int32
			var tokens sync.Map
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == blockPath && block.CompareAndSwap(true, false) {
					close(entered)
					<-released
				}
				if r.URL.Path == "/api/amp/token" {
					token := fmt.Sprintf("synthetic-token-%d", serial.Add(1))
					tokens.Store(token, true)
					_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "token_type": "Bearer", "expires_at": time.Now().Add(5 * time.Minute)})
					return
				}
				token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				if _, ok := tokens.Load(token); !ok {
					w.WriteHeader(401)
					return
				}
				switch r.URL.Path {
				case "/api/me":
					_, _ = fmt.Fprint(w, `{"id":11}`)
				case "/api/token":
					tokens.Delete(token)
					w.WriteHeader(204)
				case "/api/organizations":
					_, _ = fmt.Fprint(w, `{"data":[{"id":"org"}],"next_page_url":null}`)
				case "/api/organizations/org/repos":
					repoReads.Add(1)
					_, _ = fmt.Fprint(w, `{"data":[],"next_page_url":null}`)
				default:
					w.WriteHeader(404)
				}
			}))
			defer func() {
				release.Do(func() { close(released) })
				server.Close()
			}()
			command := func(args ...string) result {
				return runInDir(t, dir, env, append([]string{"--json", "plumbing", "sync"}, args...)...)
			}
			login := []string{"login", "--auth", "amp", "--connection", "orb", "--server", server.URL, "--audience", "urn:wip:test"}
			if r := command(login...); r.exitCode != 0 {
				t.Fatal(r)
			}
			block.Store(true)
			resultCh := make(chan result, 1)
			go func() { resultCh <- command("repos", "--connection", "orb") }()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("in-flight operation never reached barrier")
			}
			if r := command("logout", "--connection", "orb"); r.exitCode != 0 {
				t.Fatal(r)
			}
			// The new enabled metadata is otherwise identical. A login generation
			// is necessary to prevent an old pass reviving after logout/re-login.
			if r := command(login...); r.exitCode != 0 {
				t.Fatal(r)
			}
			release.Do(func() { close(released) })
			if r := <-resultCh; r.exitCode == 0 || repoReads.Load() != 0 {
				t.Fatal("old pass revived after logout/re-login", r)
			}
			if r := command("repos", "--connection", "orb"); r.exitCode != 0 || repoReads.Load() != 1 {
				t.Fatal("new login cannot make independent progress", r)
			}
		})
	}
}

func TestSyncAmpForbiddenDiagnostics(t *testing.T) {
	testenv.SkipIfNoTCP(t)
	for _, tc := range []struct {
		name, body, cause string
	}{
		{"unlinked", `{"message":"Amp identity is not linked to a Wip account.","token":"synthetic-response-secret"}`, "Amp identity is not linked to a Wip account."},
		{"revoked", `{"message":"Amp access has been revoked.","token":"synthetic-response-secret"}`, "Amp access has been revoked."},
		// Cloud's unverified-email denial has no cause-specific message.
		{"generic", `{"message":"Forbidden","token":"synthetic-response-secret"}`, ""},
		{"empty", "", ""},
		{"upstream", `<html>Cloudflare error 1010 browser_signature_banned synthetic-response-secret</html>`, ""},
		{"unknown", `{"message":"synthetic-response-secret: access revoked; relink"}`, ""},
		{"malformed", `{"message":"Amp access has been revoked.","token":"synthetic-response-secret"`, ""},
		{"oversized", `{"message":"Amp access has been revoked.","token":"` + strings.Repeat("x", 4096) + `"}`, ""},
		{"oversized-valid-prefix", `{"message":"Amp access has been revoked."}` + strings.Repeat(" ", 4096), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, home := newGitRepo(t, "amp-forbidden"), t.TempDir()
			path, calls := fakeAmp(t)
			env := append(syncConfigEnv(home), path, calls)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "POST" || r.URL.Path != "/api/amp/token" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(http.StatusForbidden)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			r := runInDir(t, dir, env, "--json", "plumbing", "sync", "login", "--connection", "orb", "--server", server.URL, "--auth", "amp", "--audience", "urn:wip:test")
			if r.exitCode != 1 || requests.Load() != 1 || !strings.Contains(r.stderr, "HTTP 403 on /api/amp/token") {
				t.Fatal("exchange refusal lost HTTP context or retried", r)
			}
			if tc.cause != "" {
				if !strings.Contains(r.stderr, tc.cause) || !strings.Contains(r.stderr, "sync login --auth amp --link") {
					t.Fatal("explicit cause lost browser-approval guidance", r)
				}
			} else if !strings.Contains(r.stderr, "does not establish the cause") || strings.Contains(r.stderr, "--link") || strings.Contains(r.stderr, "revoked") || strings.Contains(r.stderr, "unlinked") {
				t.Fatal("ambiguous refusal asserted an account-link cause or repair", r)
			}
			if strings.Contains(r.stdout+r.stderr, "synthetic-") || strings.Contains(r.stdout+r.stderr, "browser_signature_banned") {
				t.Fatal("response body or credentials leaked", r)
			}
			if _, err := os.Stat(syncCredentialFile(home)); !os.IsNotExist(err) {
				t.Fatal("refusal saved a connection", err)
			}
		})
	}
}

func TestSyncAmpRefusals(t *testing.T) {
	testenv.SkipIfNoTCP(t)
	for _, scenario := range []string{"old-server", "redirect", "invalid-metadata", "wrong-browser-origin", "denied", "expired", "insecure-origin"} {
		t.Run(scenario, func(t *testing.T) {
			dir, home := newGitRepo(t, "amp-refusal"), t.TempDir()
			path, calls := fakeAmp(t)
			env := append(syncConfigEnv(home), path, calls)
			var forwarded atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
			defer target.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch scenario {
				case "old-server":
					w.WriteHeader(404)
				case "redirect":
					http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
				case "invalid-metadata":
					_, _ = fmt.Fprint(w, `{"token":"synthetic-response-secret","token_type":"Bearer","expires_at":"synthetic-response-secret"}`)
				default:
					if strings.HasSuffix(r.URL.Path, "/status") {
						_, _ = fmt.Fprintf(w, `{"status":%q}`, scenario)
						return
					}
					origin := "http://" + r.Host
					if scenario == "wrong-browser-origin" {
						origin = target.URL
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "fixture", "comparison_code": "TESTCODE", "approval_url": origin + "/account/connections/amp/authorize/fixture", "expires_at": time.Now().Add(time.Minute)})
				}
			}))
			defer server.Close()
			origin := server.URL
			if scenario == "insecure-origin" {
				origin = "http://not-loopback.invalid"
			}
			args := []string{"--json", "plumbing", "sync", "login", "--connection", "orb", "--server", origin, "--auth", "amp", "--audience", "urn:wip:test"}
			if scenario == "denied" || scenario == "expired" || scenario == "wrong-browser-origin" {
				args = append(args, "--link")
			}
			r := runInDir(t, dir, env, args...)
			if r.exitCode == 0 || forwarded.Load() != 0 || strings.Contains(r.stdout+r.stderr, "synthetic-") {
				t.Fatal("refusal leaked credentials, followed redirect or enabled a connection", r)
			}
			if scenario == "old-server" && !strings.Contains(r.stderr, "does not support Amp") {
				t.Fatal("old-server error was not actionable", r)
			}
			if scenario == "wrong-browser-origin" && strings.Contains(r.stderr, target.URL) {
				t.Fatal("untrusted browser approval URL was displayed", r)
			}
			if scenario == "insecure-origin" {
				_, err := os.Stat(strings.TrimPrefix(calls, "AMP_TEST_CALLS="))
				if !os.IsNotExist(err) || !strings.Contains(r.stderr, "require HTTPS") {
					t.Fatal("insecure origin reached proof acquisition", r, err)
				}
			}
			if _, err := os.Stat(syncCredentialFile(home)); !os.IsNotExist(err) {
				t.Fatal("refusal saved a connection", err)
			}
		})
	}
}
