package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/procrastivity/wip/internal/localtransfer"
	"github.com/procrastivity/wip/internal/store"
)

func TestRecoveryAfterOrphanCleanup(t *testing.T) {
	ctx := context.Background()
	f := makeTransferFixture(t, "retained", true)
	root := t.TempDir()
	env := []string{"WIP_DB_PATH=" + filepath.Join(root, "unused.db"), "HOME=" + root}
	snapshot, restored := filepath.Join(root, "retained"), filepath.Join(root, "restored")
	s, err := store.Open(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	// Leave a committed inline segment in the WAL alongside the older spill.
	inline := []byte("committed after the spill\n")
	_, err = s.Commit(ctx, store.Request{Actor: store.ActorHuman, Env: store.Env{Repo: f.Repo}}, func(_ context.Context, tx *store.Tx) ([]store.Draft, error) {
		d, err := tx.ContentDraft(f.Step, store.KindBody, inline)
		return []store.Draft{d}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(f.Path + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("expected committed WAL: %v", err)
	}
	segments, err := s.ContentSegments(ctx, f.Entry, store.KindFindings)
	if err != nil || len(segments) != 1 || !segments[0].Spilled {
		t.Fatalf("expected spilled finding: %v %v", segments, err)
	}
	ref := segments[0].ID
	before, err := localtransfer.Fingerprint(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]string
	transferJSON(t, env, &result, "plumbing", "recovery", "backup", "--source-db", f.Path, "--out", snapshot)
	if after, err := localtransfer.Fingerprint(f.Path); err != nil || after != before {
		t.Fatalf("backup changed original: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Model replacing only the disposable DB. The original segment is now an
	// orphan in the live directory. No supported verb tombstones content today.
	if err := os.Remove(f.Path); err != nil {
		t.Fatal(err)
	}
	replacement, err := store.Open(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	reaped, err := replacement.ReapOrphanBlobs(ctx, time.Now().Add(time.Minute))
	_ = replacement.Close()
	if err != nil || len(reaped) != 1 || reaped[0] != ref {
		t.Fatalf("reaped %v, want %s: %v", reaped, ref, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.Path), "blobs", ref)); !os.IsNotExist(err) {
		t.Fatalf("original spill still present: %v", err)
	}
	transferJSON(t, env, &result, "plumbing", "recovery", "restore", "--snapshot", snapshot, "--out", restored)
	if result["database"] != filepath.Join(restored, "wip.db") {
		t.Fatalf("unexpected restore location: %v", result)
	}
	if err := os.RemoveAll(snapshot); err != nil {
		t.Fatal(err)
	}
	r, err := store.Open(result["database"])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if entry, ok, err := r.BacklogEntry(ctx, f.Repo, f.Entry); err != nil || !ok || entry.Matter != f.Matter {
		t.Fatalf("lost planned backlog link: %+v %v", entry, err)
	}
	if got, err := r.Content(ctx, f.Step, store.KindBody); err != nil || !bytes.Equal(got, inline) {
		t.Fatalf("lost WAL content: %q %v", got, err)
	}
	if got, err := r.Content(ctx, f.Entry, store.KindFindings); err != nil || !bytes.Equal(got, f.Findings) {
		t.Fatalf("restored %d finding bytes, want exact %d bytes: %v", len(got), len(f.Findings), err)
	}
}

func TestRecoveryWithoutSpillsChecksDatabase(t *testing.T) {
	f := makeTransferFixture(t, "no blobs", false)
	root := t.TempDir()
	snapshot := filepath.Join(root, "snapshot")
	if err := localtransfer.Backup(context.Background(), f.Path, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := localtransfer.Restore(snapshot, filepath.Join(root, "working")); err != nil {
		t.Fatal(err)
	}
	if err := localtransfer.Restore(snapshot, filepath.Join(snapshot, "nested")); err == nil {
		t.Fatal("restored inside the retained snapshot")
	}
	if err := os.WriteFile(filepath.Join(snapshot, "wip.db"), []byte("truncated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := localtransfer.Restore(snapshot, filepath.Join(root, "damaged")); err == nil {
		t.Fatal("restored a damaged database")
	}
}

func TestRecoveryRefusesDamagedStoresAndOverwrite(t *testing.T) {
	f := makeTransferFixture(t, "frozen", true)
	root := t.TempDir()
	snapshot, out := filepath.Join(root, "snapshot"), filepath.Join(root, "out")
	ctx := context.Background()
	if err := localtransfer.Backup(ctx, f.Path, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := localtransfer.Restore(snapshot, root); err == nil {
		t.Fatal("accepted existing destination")
	}
	for _, dir := range []string{filepath.Dir(f.Path), snapshot} {
		blobs := filepath.Join(dir, "blobs")
		files, err := os.ReadDir(blobs)
		if err != nil || len(files) != 1 {
			t.Fatalf("expected one blob: %v", err)
		}
		path := filepath.Join(blobs, files[0].Name())
		for _, damage := range []string{"same-length corruption", "missing"} {
			if damage == "missing" {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, make([]byte, len(f.Findings)), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if dir == snapshot {
				err = localtransfer.Restore(snapshot, out)
			} else {
				err = localtransfer.Backup(ctx, f.Path, out)
			}
			if err == nil {
				t.Fatalf("accepted %s in %s", damage, dir)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("left incomplete output: %v", err)
			}
		}
	}
}
