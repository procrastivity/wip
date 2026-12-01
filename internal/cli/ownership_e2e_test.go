package cli_test

import (
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/store"
)

func TestAdvisoryOwnershipCommandsOffline(t *testing.T) {
	dir, env := setupRepo(t)
	invoke := func(args ...string) string {
		t.Helper()
		r := runIn(t, dir, env, args...)
		if r.exitCode != 0 {
			t.Fatalf("%v: %s %s", args, r.stdout, r.stderr)
		}
		return r.stdout
	}
	l := mustJSON[store.Location](t, invoke("plumbing", "dispatch", "location"))
	renamed := mustJSON[store.Location](t, invoke("plumbing", "dispatch", "location", "test location"))
	if renamed.ID != l.ID || renamed.Label != "test location" {
		t.Fatal("rename changed location")
	}
	m := mustJSON[nodePayload](t, invoke("plumbing", "matter", "create", "--title", "Owned", "--json"))
	invoke("plumbing", "next", "--set", m.ID, "--json")
	invoke("plumbing", "refresh", "--json")
	v := mustJSON[store.MatterCoordination](t, invoke("plumbing", "dispatch", "ownership", m.ID))
	if len(v.Claims) != 0 {
		t.Fatal("refresh or cursor claimed work")
	}
	d := mustJSON[store.Dispatch](t, invoke("plumbing", "dispatch", "start", m.ID))
	status := invoke("status")
	if !strings.Contains(status, "you · test location") || !strings.Contains(status, "Here:") {
		t.Fatalf("status missing ownership: %s", status)
	}
	// Rendering/closing the neutral bracket must not retarget the explicit
	// Matter dispatch or release its claim.
	invoke("plumbing", "dispatch", "close")
	invoke("plumbing", "dispatch", "close", "--dispatch", d.ID)
	v = mustJSON[store.MatterCoordination](t, invoke("plumbing", "dispatch", "ownership", m.ID))
	if len(v.Claims) != 1 || v.Claims[0].ID != d.Claim {
		t.Fatal("ordinary close released ownership")
	}
	invoke("plumbing", "dispatch", "takeover", m.ID, "--observed", d.Claim)
	if closed := invoke("plumbing", "dispatch", "close", "--dispatch", d.ID, "--release"); !strings.Contains(closed, d.Claim) || !strings.Contains(closed, "successor claims unchanged") {
		t.Fatalf("close did not report original-claim outcome: %s", closed)
	}
	v = mustJSON[store.MatterCoordination](t, invoke("plumbing", "dispatch", "ownership", m.ID))
	if len(v.Claims) != 1 || v.Claims[0].ID == d.Claim {
		t.Fatal("stale close cleared successor")
	}
	invoke("plumbing", "dispatch", "release", v.Claims[0].ID)
	v = mustJSON[store.MatterCoordination](t, invoke("plumbing", "dispatch", "ownership", m.ID))
	if v.State != "unowned" {
		t.Fatal("explicit release failed")
	}
}
