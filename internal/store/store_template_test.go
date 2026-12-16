package store

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/procrastivity/wip/internal/testenv"
)

// storeTemplate is an empty store at the latest schema version, built once per
// test binary. Building the schema and running every migration costs about one
// second per store under -race; opening a copy of a store that is already
// current costs a few tens of milliseconds.
//
// Only helpers that want a fresh, latest-version store use it: newHarness,
// newHarnessWithClock. A test about migrations, backups, fresh initialization
// or Open itself opens a real file through newHarnessAt, openAt or Open.
var storeTemplate = testenv.NewFileTemplate(func(path string) error {
	s, err := openAt(path, register, latestVersion(register), time.Now)
	if err != nil {
		return err
	}
	if err := checkTemplateStore(s); err != nil {
		_ = s.Close()
		return err
	}
	return s.Close()
})

// templateMetaKeys are the store_meta rows a fresh store holds. Of these, only
// location_id is random, and openTemplateCopy gives each copy its own.
var templateMetaKeys = []string{
	"location_id", "location_label", "location_revision",
	projectionVersionKey, repoCutoffKey,
}

// checkTemplateStore refuses a template that every copy could not safely
// share. Events carry identities and fix the id floor, so a copy of a store
// with events would share those identities, and a test with a pinned clock
// would find the floor ahead of it. A new store_meta row may be a new
// per-store identity: decide whether openTemplateCopy must re-mint it, then
// add it to templateMetaKeys.
func checkTemplateStore(s *Store) error {
	ctx := context.Background()
	var events int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events`).Scan(&events); err != nil {
		return err
	}
	if events != 0 {
		return fmt.Errorf("a fresh store holds %d events; a template must hold none", events)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM store_meta ORDER BY key`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	want := append([]string{}, templateMetaKeys...)
	sort.Strings(want)
	if !reflect.DeepEqual(keys, want) {
		return fmt.Errorf("a fresh store's store_meta keys are %v, want %v; see checkTemplateStore", keys, want)
	}
	return nil
}

// openTemplateCopy copies storeTemplate to path and opens the copy at the
// latest version with clock. The copy gets its own location identity, as a
// fresh store does (schema v17 mints location_id at random), so two stores in
// one test never share one.
func openTemplateCopy(t *testing.T, path string, clock func() time.Time) *Store {
	t.Helper()
	if err := storeTemplate.CopyTo(path); err != nil {
		t.Fatalf("copy the template store: %v", err)
	}
	s, err := openAt(path, register, latestVersion(register), clock)
	if err != nil {
		t.Fatalf("open the template copy: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	res, err := s.db.ExecContext(context.Background(),
		`UPDATE store_meta SET value = lower(hex(randomblob(16))) WHERE key = 'location_id'`)
	if err != nil {
		t.Fatalf("give the template copy its own location: %v", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("give the template copy its own location: %d rows changed (%v), want 1", n, err)
	}
	return s
}
