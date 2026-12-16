package store

import (
	"context"
	"testing"
)

func TestOpenMatterDispatchesListsOpenMatterDispatchesOnly(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	feature := h.attachWorktree(h.Repo, WorktreeAttached{Clone: h.Clone, Name: "feature"})
	onFeature := Request{Actor: ActorHuman, Env: Env{Repo: h.Repo, Clone: h.Clone, Worktree: feature}}
	alpha := h.matter("alpha", "Alpha")
	beta := h.matter("beta", "Beta")
	gamma := h.matter("gamma", "Gamma")

	// A plain dispatch names no Matter: never listed.
	h.commit(Draft{Type: TypeDispatchOpened, Subject: h.NewID(), Payload: DispatchOpened{}})
	onMain, err := h.StartMatterDispatch(h.ctx, h.req(), alpha, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	onFeat, err := h.StartMatterDispatch(h.ctx, onFeature, beta, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := h.StartMatterDispatch(h.ctx, h.req(), gamma, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.CloseMatterDispatch(h.ctx, h.req(), closed.ID, false); err != nil {
		t.Fatal(err)
	}

	got, err := h.OpenMatterDispatches(h.ctx, h.Repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []OpenMatterDispatch{
		{ID: onMain.ID, Clone: h.Clone, Worktree: h.Worktree, Name: "", Matter: alpha},
		{ID: onFeat.ID, Clone: h.Clone, Worktree: feature, Name: "feature", Matter: beta},
	}
	if len(got) != len(want) {
		t.Fatalf("open Matter dispatches = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("dispatch %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	h.with(Env{Repo: h.Repo}).commit(h.detachDraft(feature))
	got, err = h.OpenMatterDispatches(h.ctx, h.Repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Detached || !got[1].Detached {
		t.Fatalf("after detaching feature = %+v, want only feature's dispatch detached", got)
	}

	if other, err := h.OpenMatterDispatches(context.Background(), h.NewID()); err != nil || len(other) != 0 {
		t.Fatalf("another repo = %+v, %v; want none", other, err)
	}
}
