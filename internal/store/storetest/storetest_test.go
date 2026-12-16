package storetest_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/store/storetest"
)

func TestFreshStorePathGivesEachCopyItsOwnLocation(t *testing.T) {
	t.Parallel()
	a, b := storetest.FreshStorePath(t), storetest.FreshStorePath(t)
	if a == b {
		t.Fatalf("two calls returned one path %s", a)
	}
	la, lb := locationID(t, a), locationID(t, b)
	if len(la) != 32 || len(lb) != 32 {
		t.Fatalf("location ids %q and %q, want 32 hex digits each", la, lb)
	}
	if la == lb {
		t.Fatalf("two copies share location_id %s", la)
	}
}

func TestFreshStorePathOpensWithoutMigratingOrChanging(t *testing.T) {
	t.Parallel()
	path := storetest.FreshStorePath(t)
	before := locationID(t, path)
	s, err := store.Open(path)
	if err != nil {
		t.Fatalf("open the copy: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close the copy: %v", err)
	}
	if after := locationID(t, path); after != before {
		t.Fatalf("location_id changed across Open: %s, then %s", before, after)
	}
	db := openDB(t, path)
	var events int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("a fresh copy holds %d events, want 0", events)
	}
}

func locationID(t *testing.T, path string) string {
	t.Helper()
	var id string
	err := openDB(t, path).QueryRowContext(context.Background(),
		`SELECT value FROM store_meta WHERE key = 'location_id'`).Scan(&id)
	if err != nil {
		t.Fatalf("read location_id of %s: %v", path, err)
	}
	return id
}

// openDB opens a plain connection; internal/store's import of
// modernc.org/sqlite registers the driver.
func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
