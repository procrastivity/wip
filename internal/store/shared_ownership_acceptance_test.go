//go:build sharedstoreexperiment

package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/writesurface"
)

func ownershipRequest(t *testing.T, s *store.Store, p labPair) store.Request {
	t.Helper()
	events := labEvents(t, s)
	for _, e := range events {
		if e.Type == store.TypeWorktreeAttached {
			w, err := s.Worktree(labCtx, e.Subject)
			if err != nil {
				t.Fatal(err)
			}
			return store.Request{Actor: store.ActorHuman, Env: store.Env{Repo: p.repo, Clone: w.Clone, Worktree: e.Subject}}
		}
	}
	t.Fatal("missing worktree")
	return store.Request{}
}

func TestLaravelAdvisoryOwnership(t *testing.T) {
	f := startLaravelFixture(t)
	a, sa := exchangeHost(t)
	b, sb := exchangeHost(t)
	c, sc := exchangeHost(t)
	la, _ := sa.Location(labCtx)
	lb, _ := sb.Location(labCtx)
	if la.ID == lb.ID {
		t.Fatal("independent stores share location")
	}
	ownerID := fmt.Sprint(fixtureMe(t, f, f.Owner))
	bind := func(s *store.Store, p labPair, alias, account string) store.ExchangeBinding {
		status, err := s.PairExchangeConnection(labCtx, p.repo, f.endpoint(), alias, account)
		if err != nil {
			t.Fatal(err)
		}
		return status.Binding
	}
	ba := bind(sa, a, "first-alias", ownerID)
	bb := bind(sb, b, "different-alias", ownerID)
	bc := bind(sc, c, "coworker", fmt.Sprint(f.MemberID))
	ca := store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Owner}
	cc := store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Member}
	m, err := writesurface.CreateMatter(labCtx, sa, store.ActorHuman, a.repo, "Ownership fixture", "ownership-fixture")
	if err != nil {
		t.Fatal(err)
	}
	exchangePass(t, sa, ca, ba, sourceGroup(t, sa, m.ID, store.TypeMatterCreated))
	exchangePass(t, sb, ca, bb)
	exchangePass(t, sc, cc, bc)
	ra := ownershipRequest(t, sa, a)
	rb := ownershipRequest(t, sb, b)
	rc := ownershipRequest(t, sc, c)
	da, err := sa.StartMatterDispatch(labCtx, ra, m.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sb.StartMatterDispatch(labCtx, rb, m.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Both offline starts are valid, and neither upload order elects an owner.
	exchangePass(t, sa, ca, ba, sourceGroup(t, sa, da.Claim, store.TypeOwnershipRecorded))
	exchangePass(t, sb, ca, bb, sourceGroup(t, sb, db.Claim, store.TypeOwnershipRecorded))
	exchangePass(t, sa, ca, ba)
	exchangePass(t, sc, cc, bc)
	for _, s := range []*store.Store{sa, sb, sc} {
		v, err := s.MatterCoordination(labCtx, m.ID)
		if err != nil || len(v.Claims) != 2 {
			t.Fatalf("competing claims: %+v %v", v, err)
		}
	}
	if err = sc.ReleaseOwnership(labCtx, rc, da.Claim); err == nil {
		t.Fatal("other participant directly released owner claim")
	}
	// Same person's other location can release offline using retained verified
	// receipts. Connection aliases deliberately differ.
	if err = sb.ReleaseOwnership(labCtx, rb, da.Claim); err != nil {
		t.Fatalf("personal remote release: %v", err)
	}
	status, err := sb.RunExchange(labCtx, ca, b.repo)
	if err != nil {
		t.Fatal(err)
	}
	_ = status
	exchangePass(t, sa, ca, ba)
	exchangePass(t, sc, cc, bc)
	claims, _ := sc.Ownership(labCtx, m.ID)
	if len(claims) != 1 || claims[0].ID != db.Claim {
		t.Fatalf("specific release changed successor: %+v", claims)
	}
	if _, err = sc.StartMatterDispatch(labCtx, rc, m.ID, "", nil); err == nil {
		t.Fatal("known different owner did not require takeover")
	}
	replacement, err := sc.TakeOwnership(labCtx, rc, m.ID, []string{db.Claim})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sc.RunExchange(labCtx, cc, c.repo); err != nil {
		t.Fatal(err)
	}
	exchangePass(t, sb, ca, bb)
	view, err := sb.MatterCoordination(labCtx, m.ID)
	if err != nil || len(view.DispatchWarnings) != 1 {
		t.Fatalf("existing dispatch warning: %+v %v", view, err)
	}
	if _, err = sb.CloseMatterDispatch(labCtx, rb, db.ID, true); err != nil {
		t.Fatal(err)
	}
	claims, _ = sb.Ownership(labCtx, m.ID)
	if len(claims) != 1 || claims[0].ID != replacement {
		t.Fatal("stale close released successor")
	}
	if err = sc.ReleaseOwnership(labCtx, rc, replacement); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*store.Store{sa, sb, sc} {
		if err = s.Rebuild(labCtx); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("real Laravel/PostgreSQL: independent offline starts competed; same-person cross-location release; other-person refusal; participant takeover; continuing-dispatch warning; stale close preserved successor; rebuild passed")
}

func fixtureMe(t *testing.T, f *laravelFixture, token string) int64 {
	t.Helper()
	// Fixture owner identity is authenticated by /api/me, not by a payload label.
	var me struct {
		ID   int64 `json:"id"`
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	raw := fixtureHTTP(t, "GET", f.base+"/api/me", token, nil, 200)
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatal(err)
	}
	if me.ID != 0 {
		return me.ID
	}
	return me.User.ID
}

func TestLaravelOwnershipAccountRePair(t *testing.T) {
	f := startLaravelFixture(t)
	a, sa := exchangeHost(t)
	m, err := writesurface.CreateMatter(labCtx, sa, store.ActorHuman, a.repo, "Pre-login", "pre-login")
	if err != nil {
		t.Fatal(err)
	}
	req := ownershipRequest(t, sa, a)
	claim, err := sa.TakeOwnership(labCtx, req, m.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	location, _ := sa.Location(labCtx)
	owner := fmt.Sprint(fixtureMe(t, f, f.Owner))
	old, err := sa.PairExchangeConnection(labCtx, a.repo, f.endpoint(), "old-alias", owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sa.RunExchange(labCtx, store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Owner}, a.repo); err != nil {
		t.Fatal(err)
	}
	if _, err = sa.ForgetExchangeConnection(labCtx, "old-alias", "ownership-reset", true); err != nil {
		t.Fatal(err)
	}
	if err = sa.FinishExchangeConnectionReset(labCtx, "old-alias", "ownership-reset"); err != nil {
		t.Fatal(err)
	}
	fresh, err := sa.PairExchangeConnection(labCtx, a.repo, f.endpoint(), "new-alias", fmt.Sprint(f.MemberID))
	if err != nil {
		t.Fatal(err)
	}
	retained, _ := sa.Location(labCtx)
	if retained != location || old.Binding.InstallationID == fresh.Binding.InstallationID {
		t.Fatal("reset confused location and origin")
	}
	if err = sa.ReleaseOwnership(labCtx, req, claim); err == nil {
		t.Fatal("new account inherited old personal claim")
	}
	if _, err = sa.RunExchange(labCtx, store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Member}, a.repo); err != nil {
		t.Fatal(err)
	}
	b, sb := exchangeHost(t)
	if _, err = sb.PairExchangeConnection(labCtx, b.repo, f.endpoint(), "receiver", fmt.Sprint(f.MemberID)); err != nil {
		t.Fatal(err)
	}
	if _, err = sb.RunExchange(labCtx, store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Member}, b.repo); err != nil {
		t.Fatal(err)
	}
	view, err := sb.MatterCoordination(labCtx, m.ID)
	if err != nil || len(view.Claims) != 1 || view.Claims[0].Personal || len(view.Claims[0].People) != 1 || view.Claims[0].People[0].Account != owner {
		t.Fatalf("historical reattribution: %+v %v", view, err)
	}
	if err = sb.ReleaseOwnership(labCtx, ownershipRequest(t, sb, b), claim); err == nil {
		t.Fatal("new receiver trusted re-uploader instead of original account")
	}
	if _, err = sb.ForgetExchangeConnection(labCtx, "receiver", "other-service", true); err != nil {
		t.Fatal(err)
	}
	if err = sb.FinishExchangeConnectionReset(labCtx, "receiver", "other-service"); err != nil {
		t.Fatal(err)
	}
	if _, err = sb.PairExchangeConnection(labCtx, b.repo, "https://another-cloud.invalid/api/organizations/o/repos/r", "receiver", owner); err != nil {
		t.Fatal(err)
	}
	if err = sb.ReleaseOwnership(labCtx, ownershipRequest(t, sb, b), claim); err == nil {
		t.Fatal("same numeric account ID on a different service granted release")
	}
	if _, err = sa.ForgetExchangeConnection(labCtx, "new-alias", "native-other-service", true); err != nil {
		t.Fatal(err)
	}
	if err = sa.FinishExchangeConnectionReset(labCtx, "new-alias", "native-other-service"); err != nil {
		t.Fatal(err)
	}
	if _, err = sa.PairExchangeConnection(labCtx, a.repo, "https://another-cloud.invalid/api/organizations/o/repos/r", "new-alias", owner); err != nil {
		t.Fatal(err)
	}
	if err = sa.ReleaseOwnership(labCtx, req, claim); err == nil {
		t.Fatal("native claim's established attribution was bypassed by changing service")
	}
	t.Log("pre-login author acquired authenticated attribution; account re-pair rotated origin without changing location; native echo/re-upload did not reattribute historical ownership")
}

// This optional acceptance uses binaries built from the unchanged baseline;
// the normal version-admission tests do not substitute for an actual old client.
func TestLaravelOwnershipLegacyCatchup(t *testing.T) {
	cli, driver := os.Getenv("WIP_LEGACY_BINARY"), os.Getenv("WIP_LEGACY_DRIVER")
	if cli == "" || driver == "" {
		t.Skip("set WIP_LEGACY_BINARY and WIP_LEGACY_DRIVER built from pre-ownership main")
	}
	f := startLaravelFixture(t)
	a, sa := exchangeHost(t)
	owner := fmt.Sprint(fixtureMe(t, f, f.Owner))
	_, err := sa.PairExchangeConnection(labCtx, a.repo, f.endpoint(), "new", owner)
	if err != nil {
		t.Fatal(err)
	}
	m, err := writesurface.CreateMatter(labCtx, sa, store.ActorHuman, a.repo, "Legacy catchup", "legacy-catchup")
	if err != nil {
		t.Fatal(err)
	}
	ra := ownershipRequest(t, sa, a)
	d, err := sa.StartMatterDispatch(labCtx, ra, m.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	saCursor := func() {
		_, err := sa.Commit(labCtx, ra, func(_ context.Context, _ *store.Tx) ([]store.Draft, error) {
			return []store.Draft{{Type: store.TypeCursorMoved, Subject: ra.Env.Worktree, Payload: store.CursorMoved{Node: m.ID}}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	saCursor()
	if _, err = writesurface.Start(labCtx, sa, store.ActorHuman, a.repo, m.Locator); err != nil {
		t.Fatal(err)
	}
	if _, err = sa.RunExchange(labCtx, store.ExchangeClient{HTTP: http.DefaultClient, Token: f.Owner}, a.repo); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "old.db")
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	cmd := exec.Command(cli, "init", "--json")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "WIP_DB_PATH="+db)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	cmd = exec.Command(driver, db, f.endpoint(), owner)
	cmd.Env = append(os.Environ(), "OWNERSHIP_FIXTURE_TOKEN="+f.Owner)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var decisions []store.ExperimentDecision
	if err = json.Unmarshal(out, &decisions); err != nil {
		t.Fatal(err, string(out))
	}
	unknown, ordinary := 0, 0
	for _, v := range decisions {
		for _, action := range v.Source.Actions {
			if action.Event.Type == store.TypeOwnershipRecorded || action.Event.Type == store.TypeAttentionReported {
				if v.Disposition != "conflict" || !strings.Contains(v.Reason, "unsupported family") {
					t.Fatalf("old admission: %+v", v)
				}
				unknown++
			}
			if action.Event.Type == store.TypeMatterStarted && v.Disposition == "integrated" {
				ordinary++
			}
		}
	}
	if unknown != 2 || ordinary != 1 {
		t.Fatalf("old retained=%d later lifecycle integrated=%d", unknown, ordinary)
	}
	upgraded := labOpen(t, db)
	events := labEvents(t, upgraded)
	repo := events[0].Repo
	status, err := upgraded.ExchangeStatus(labCtx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = upgraded.ApplyExchangeInbox(labCtx, status.Binding); err != nil {
		t.Fatal(err)
	}
	v, err := upgraded.MatterCoordination(labCtx, m.ID)
	if err != nil || len(v.Claims) != 1 || !v.Claims[0].Personal || v.Claims[0].ID != d.Claim {
		t.Fatalf("upgrade attribution: %+v %v", v, err)
	}
	n, err := upgraded.Node(labCtx, m.ID)
	if err != nil || n.Lifecycle != store.InProgress {
		t.Fatalf("later ordinary work: %+v %v", n, err)
	}
	coordination, err := upgraded.Coordination(labCtx, repo)
	if err != nil || len(coordination.ReportedAttention) != 1 {
		t.Fatalf("upgraded attention: %+v %v", coordination, err)
	}
	report := coordination.ReportedAttention[0]
	if report.Node != m.ID || report.ReceivedAt == "" || len(report.People) != 1 || report.People[0].Account != owner {
		t.Fatalf("attention provenance: %+v", report)
	}
	if err = upgraded.Rebuild(labCtx); err != nil {
		t.Fatal(err)
	}
	if err = upgraded.ReleaseOwnership(labCtx, store.Request{Actor: store.ActorHuman, Env: store.Env{Repo: repo}}, d.Claim); err != nil {
		t.Fatal(err)
	}
	t.Log("unchanged pre-ownership main retained unknown ownership/attention; later lifecycle caught up; upgrade recovered original authenticated attribution and personal release")
}
