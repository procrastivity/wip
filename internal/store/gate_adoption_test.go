package store

import (
	"path/filepath"
	"testing"
)

// Upgrade must reconstruct evidence, not narrow eligibility to native births
// or bless today's derived seals from imported history. Both Matters originate
// elsewhere; only one is sealed by a local command before the upgrade.
func TestGateAdoptionReconstructsHistoricalLocalSeals(t *testing.T) {
	t.Parallel()

	src := newHarnessAt(t, filepath.Join(t.TempDir(), "source.db"), register, 17)
	dst := newHarnessAt(t, filepath.Join(t.TempDir(), "receiver.db"), register, 17)
	for _, h := range []*harness{src, dst} {
		if err := h.EnableSharedStoreExperiment(h.ctx); err != nil {
			t.Fatal(err)
		}
		h.declareGate("known", ScaleMatter)
	}
	localSeal := src.matter("local-seal", "Locally sealed imported work")
	remoteDone := src.matter("remote-done", "Only remotely completed work")
	for _, node := range []string{localSeal, remoteDone} {
		src.start(node)
		src.finish(node)
	}
	src.closeGate(remoteDone, "known", ScaleMatter)
	events, err := src.Events(src.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Type != TypeMatterCreated && ev.Type != TypeMatterStarted && ev.Type != TypeMatterFinished && ev.Type != TypeGateClosed {
			continue
		}
		source, err := src.ExperimentExport(src.ctx, "source", ev.Correlation)
		if err != nil {
			t.Fatal(err)
		}
		decision, err := dst.ExperimentImportBound(dst.ctx, source, dst.Repo)
		if err != nil || decision.Disposition != "integrated" {
			t.Fatalf("legacy import: %+v, %v", decision, err)
		}
	}
	dst.closeGate(localSeal, "known", ScaleMatter)
	dst, err = dst.reopen(register, latestVersion(register))
	if err != nil {
		t.Fatal(err)
	}
	if err := dst.EnableSharedStoreExperiment(dst.ctx); err != nil {
		t.Fatal(err)
	}
	// New declaration originates in a third, empty environment: its original
	// exemption list cannot accidentally satisfy this test's expectations.
	gates := newHarness(t)
	if err := gates.EnableSharedStoreExperiment(gates.ctx); err != nil {
		t.Fatal(err)
	}
	ev := gates.declareGate("new", ScaleMatter)
	source, err := gates.ExperimentExport(gates.ctx, "gates", ev.Correlation)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := dst.ExperimentImportBound(dst.ctx, source, dst.Repo)
	if err != nil || decision.Disposition != "integrated" {
		t.Fatalf("new declaration: %+v, %v", decision, err)
	}
	for _, rebuild := range []bool{false, true} {
		if rebuild {
			if err := dst.Rebuild(dst.ctx); err != nil {
				t.Fatal(err)
			}
		}
		for node, want := range map[string]bool{localSeal: true, remoteDone: false} {
			n, err := dst.Node(dst.ctx, node)
			if err != nil {
				t.Fatal(err)
			}
			c, err := dst.NodeCompletion(dst.ctx, n)
			if err != nil || c.Sealed != want {
				t.Fatalf("after rebuild=%v: %s sealed=%v, want %v: %v", rebuild, node, c.Sealed, want, err)
			}
		}
	}
}
