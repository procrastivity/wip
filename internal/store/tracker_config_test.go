package store

import "testing"

func TestTrackerPushLevelResolutionAndValidation(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	want := func(expected TrackerPushLevel) {
		t.Helper()
		got, err := h.EffectiveTrackerPushLevel(h.ctx, h.Repo)
		if err != nil || got != expected {
			t.Fatalf("effective tracker level = %q, err=%v, want %q", got, err, expected)
		}
	}
	want(TrackerPushOff)
	if err := h.SetConfig(h.ctx, h.Repo, TrackerBackendKey, "configured"); err != nil {
		t.Fatal(err)
	}
	want(TrackerPushBoundary)
	if _, err := h.SetTrackerPushLevel(h.ctx, h.Repo, "off"); err != nil {
		t.Fatal(err)
	}
	want(TrackerPushOff)
	if _, err := h.SetTrackerPushLevel(h.ctx, h.Repo, "narrated"); err != nil {
		t.Fatal(err)
	}
	want(TrackerPushNarrated)
	if _, err := h.SetTrackerPushLevel(h.ctx, h.Repo, "loud"); err == nil {
		t.Fatal("invalid tracker push level succeeded")
	}
}

func TestTrackerPushLevelIsRepoTierConfigAndQueuesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SetTrackerPushLevel(h.ctx, h.Repo, "boundary"); err != nil {
		t.Fatal(err)
	}
	after, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// SetTrackerPushLevel delegates to SetConfig, an ordinary verb since v13:
	// exactly one config.set, and nothing beyond it (no candidate queued).
	if len(after) != len(before)+1 {
		t.Fatalf("config change appended %d event(s), want exactly one config.set", len(after)-len(before))
	}
	clone := h.attachClone(CloneAttached{Repo: h.Repo, GitCommonDir: "/tmp/other/.git", Label: "other"})
	_ = clone
	got, err := h.EffectiveTrackerPushLevel(h.ctx, h.Repo)
	if err != nil || got != TrackerPushBoundary {
		t.Fatalf("other clone's Repo level = %q, err=%v", got, err)
	}
	entries, err := h.Outbox(h.ctx, h.Repo)
	if err != nil || len(entries) != 0 {
		t.Fatalf("config change queued outbox = %+v, err=%v", entries, err)
	}
}

func TestTrackerTargetIsOpaqueRepoTierConfigAndQueuesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	const target = "  provider-owned target  "
	if err := h.SetConfig(h.ctx, h.Repo, TrackerTargetKey, target); err != nil {
		t.Fatal(err)
	}
	got, present, err := h.Config(h.ctx, h.Repo, TrackerTargetKey)
	if err != nil || !present || got != target {
		t.Fatalf("tracker target = %q, present=%v, err=%v, want %q", got, present, err, target)
	}
	after, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("target config appended %d event(s), want exactly one config.set", len(after)-len(before))
	}
	entries, err := h.Outbox(h.ctx, h.Repo)
	if err != nil || len(entries) != 0 {
		t.Fatalf("target config queued outbox = %+v, err=%v", entries, err)
	}
}

func TestTrackerProjectIsOpaqueRepoTierConfigAndQueuesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	const project = "  provider-owned project  "
	if err := h.SetConfig(h.ctx, h.Repo, TrackerProjectKey, project); err != nil {
		t.Fatal(err)
	}
	got, present, err := h.Config(h.ctx, h.Repo, TrackerProjectKey)
	if err != nil || !present || got != project {
		t.Fatalf("tracker project = %q, present=%v, err=%v, want %q", got, present, err, project)
	}
	after, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("project config appended %d event(s), want exactly one config.set", len(after)-len(before))
	}
	entries, err := h.Outbox(h.ctx, h.Repo)
	if err != nil || len(entries) != 0 {
		t.Fatalf("project config queued outbox = %+v, err=%v", entries, err)
	}
}

func TestTrackerCanceledLabelIsOpaqueRepoTierConfigAndQueuesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	before, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	const label = "  wf::canceled  "
	if err := h.SetConfig(h.ctx, h.Repo, TrackerCanceledLabelKey, label); err != nil {
		t.Fatal(err)
	}
	got, present, err := h.Config(h.ctx, h.Repo, TrackerCanceledLabelKey)
	if err != nil || !present || got != label {
		t.Fatalf("tracker canceled label = %q, present=%v, err=%v, want %q", got, present, err, label)
	}
	after, err := h.Events(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("canceled label config appended %d event(s), want exactly one config.set", len(after)-len(before))
	}
	entries, err := h.Outbox(h.ctx, h.Repo)
	if err != nil || len(entries) != 0 {
		t.Fatalf("canceled label config queued outbox = %+v, err=%v", entries, err)
	}
}
