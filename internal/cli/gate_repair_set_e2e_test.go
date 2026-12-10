package cli_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
)

func TestGateRepair_SetBreaksMutualPrerequisiteDeadlock(t *testing.T) {
	dbEnv := []string{"WIP_DB_PATH=" + filepath.Join(t.TempDir(), "wip.db")}
	dir := newGitRepo(t, "widget")
	if r := runIn(t, dir, dbEnv, "init"); r.exitCode != 0 {
		t.Fatalf("init: exit=%d stderr=%q", r.exitCode, r.stderr)
	}
	for _, gate := range []string{"reviewed-local", "verified"} {
		declareGateCLI(t, dir, dbEnv, gate, "matter")
	}
	missedMatter := func(title string) nodePayload {
		t.Helper()
		m := mustJSON[nodePayload](t, runIn(t, dir, dbEnv, "plumbing", "matter", "create", "--title", title, "--json").stdout)
		if r := runIn(t, dir, dbEnv, "plumbing", "start", m.Locator); r.exitCode != 0 {
			t.Fatalf("start: exit=%d stderr=%q", r.exitCode, r.stderr)
		}
		if r := runIn(t, dir, dbEnv, "plumbing", "finish", m.Locator); r.exitCode != 0 {
			t.Fatalf("finish: exit=%d stderr=%q", r.exitCode, r.stderr)
		}
		return m
	}
	countEvents := func() int {
		t.Helper()
		return len(gateEvents(t, dbEnvPath(dbEnv)))
	}
	m := missedMatter("Two missed exemptions")

	for _, gate := range []string{"reviewed-local", "verified"} {
		before := countEvents()
		r := runIn(t, dir, dbEnv, "plumbing", "gate", "repair", gate, m.Locator, "--json")
		if r.exitCode != 3 {
			t.Fatalf("repair %s alone: exit=%d stderr=%q, want 3", gate, r.exitCode, r.stderr)
		}
		var envelope struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(r.stderr), &envelope); err != nil {
			t.Fatalf("decode stderr %q: %v", r.stderr, err)
		}
		if envelope.Error.Code != "refusal.gate-repair-prerequisite" {
			t.Fatalf("repair %s alone: code=%q", gate, envelope.Error.Code)
		}
		if got := countEvents(); got != before {
			t.Fatalf("refused repair of %s changed event count from %d to %d", gate, before, got)
		}
	}

	before := countEvents()
	r := runIn(t, dir, dbEnv, "plumbing", "gate", "repair", "reviewed-local", "verified", m.Locator, "--json")
	if r.exitCode != 0 {
		t.Fatalf("set repair: exit=%d stderr=%q", r.exitCode, r.stderr)
	}
	var got struct {
		Gate  string   `json:"gate"`
		Gates []string `json:"gates"`
		Node  string   `json:"node"`
		Scale string   `json:"scale"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode stdout %q: %v", r.stdout, err)
	}
	if got.Gate != "reviewed-local" || !slices.Equal(got.Gates, []string{"reviewed-local", "verified"}) ||
		got.Node != m.ID || got.Scale != "matter" {
		t.Fatalf("set repair output = %+v", got)
	}
	if n := countEvents(); n != before+2 {
		t.Fatalf("set repair event count = %d, want %d", n, before+2)
	}

	s := openTestStore(t, dbEnvPath(dbEnv))
	repo := repoIDFromWorkingDir(t, s, dir)
	for _, gate := range []string{"reviewed-local", "verified"} {
		exempt, err := s.GateExempt(context.Background(), repo, m.ID, gate)
		if err != nil || !exempt {
			t.Fatalf("%s exempt = %v, err=%v", gate, exempt, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	m2 := missedMatter("Repeated gate names")
	before = countEvents()
	r = runIn(t, dir, dbEnv, "plumbing", "gate", "repair", "verified", "reviewed-local", "verified", m2.Locator)
	if r.exitCode != 0 || r.stdout != "repaired verified, reviewed-local exemptions on "+m2.Locator+"\n" {
		t.Fatalf("repeated names: exit=%d stdout=%q stderr=%q", r.exitCode, r.stdout, r.stderr)
	}
	if n := countEvents(); n != before+2 {
		t.Fatalf("repeated names event count = %d, want %d", n, before+2)
	}

	before = countEvents()
	r = runIn(t, dir, dbEnv, "plumbing", "gate", "repair", "verified", m2.Locator)
	if r.exitCode != 0 || r.stdout != "repaired verified exemption on "+m2.Locator+"\n" {
		t.Fatalf("single repeat: exit=%d stdout=%q stderr=%q", r.exitCode, r.stdout, r.stderr)
	}
	if n := countEvents(); n != before {
		t.Fatalf("single repeat changed event count from %d to %d", before, n)
	}

	if r := runIn(t, dir, dbEnv, "plumbing", "gate", "repair", m2.Locator); r.exitCode == 0 {
		t.Fatal("repair with only a locator succeeded; want an argument error")
	}
}
