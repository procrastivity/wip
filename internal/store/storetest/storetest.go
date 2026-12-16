// Package storetest gives tests outside internal/store a fresh, empty store
// at the latest schema version without a migration per test.
//
// A full migration costs about one second per store under -race. This
// package builds one migrated store per test binary (testenv.FileTemplate)
// and gives each caller a byte copy with its own location identity, which is
// what a fresh store looks like. Only _test.go files import this package;
// the wip binary must never import it.
//
// A test whose subject is store creation, migration, or what a command does
// when no database file exists yet must not use it: give such a test a path
// that does not exist, and let store.Open or the wip binary create the store.
//
// internal/store's own tests cannot import this package (import cycle); they
// use store_template_test.go, which keeps the same guards.
package storetest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/testenv"
)

// templateMetaKeys are the store_meta rows a fresh store holds. Of these,
// only location_id is random, and FreshStorePath gives each copy its own.
// internal/store's store_template_test.go keeps the same list.
var templateMetaKeys = []string{
	"location_id", "location_label", "location_revision",
	"projection_version", "repo_validation_v1_legacy_through",
}

var storeTemplate = testenv.NewFileTemplate(func(path string) error {
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	if err := s.Close(); err != nil {
		return err
	}
	return withDB(path, checkTemplate)
})

// FreshStorePath writes a fresh, empty store at the latest schema version to
// a new tb.TempDir()/wip.db and returns that path. Use it where a test used
// filepath.Join(t.TempDir(), "wip.db") to get a new store: pass it to
// store.Open or store.OpenWithClock, or to the wip binary as WIP_DB_PATH.
//
// The copy has its own random location_id, as schema v17 gives a fresh
// store. It holds no events, so a clock passed to OpenWithClock governs every
// id the store mints, as it does for a fresh store.
func FreshStorePath(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "wip.db")
	if err := storeTemplate.CopyTo(path); err != nil {
		tb.Fatalf("storetest: copy the template store: %v", err)
	}
	if err := withDB(path, remintLocation); err != nil {
		tb.Fatalf("storetest: give %s its own location: %v", path, err)
	}
	return path
}

// remintLocation gives a copy its own location_id, with the expression
// schema v17 uses for a fresh store.
func remintLocation(ctx context.Context, db *sql.DB) error {
	res, err := db.ExecContext(ctx,
		`UPDATE store_meta SET value = lower(hex(randomblob(16))) WHERE key = 'location_id'`)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%d rows changed, want 1", n)
	}
	return nil
}

// checkTemplate refuses a template that a copy cannot stand in for: a fresh
// store with events, or with a store_meta row this package does not know,
// can carry identity that every copy would share.
func checkTemplate(ctx context.Context, db *sql.DB) error {
	var events int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events`).Scan(&events); err != nil {
		return fmt.Errorf("count template events: %w", err)
	}
	if events != 0 {
		return fmt.Errorf("a fresh store holds %d events; decide whether copies must re-mint them, then update storetest", events)
	}
	rows, err := db.QueryContext(ctx, `SELECT key FROM store_meta ORDER BY key`)
	if err != nil {
		return fmt.Errorf("read template store_meta: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return fmt.Errorf("read template store_meta: %w", err)
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read template store_meta: %w", err)
	}
	want := slices.Clone(templateMetaKeys)
	slices.Sort(want)
	if !slices.Equal(keys, want) {
		return fmt.Errorf("a fresh store's store_meta keys are %v, want %v; decide whether copies must re-mint a new key, then update templateMetaKeys", keys, want)
	}
	return nil
}

// withDB runs fn on one plain connection to the database at path, then
// closes it. Closing the only connection checkpoints the WAL and removes the
// -wal and -shm files, so the file is complete for the next open.
func withDB(path string, fn func(context.Context, *sql.DB) error) error {
	// internal/store's import of modernc.org/sqlite registers the driver.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if err := fn(context.Background(), db); err != nil {
		_ = db.Close()
		return err
	}
	return db.Close()
}
