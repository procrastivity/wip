package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Tier events added by v19. A Worktree whose git worktree is gone is
// detached rather than deleted (worktrees is a projection: rows are
// tombstoned, never deleted, D44); a later `wip init` in a git worktree that
// reuses the name re-attaches the same row, because the natural key
// (clone, name) is unique. Both are local-only: tier rows describe this host's
// checkouts and never travel. What peers learn travels separately — the
// prune clears the detached worktree's cursor, and that clear's
// attention.reported is portable.
const (
	TypeWorktreeDetached   = "worktree.detached"
	TypeWorktreeReattached = "worktree.reattached"
)

// V19Taxonomy is seeded by the v19 migration. Frozen once shipped.
var V19Taxonomy = []EventType{
	durable(TypeWorktreeDetached, FamilyTier),
	durable(TypeWorktreeReattached, FamilyTier),
}

// WorktreeDetached reports whether a Worktree row carries a detach mark.
// Stores below v19 have no such column and no such fact: always false.
func (v View) WorktreeDetached(ctx context.Context, id string) (bool, error) {
	if v.schemaVersion < 19 {
		return false, nil
	}
	var detached sql.NullString
	err := v.q.QueryRowContext(ctx, `SELECT detached_event FROM worktrees WHERE id = ?`, id).Scan(&detached)
	if err == sql.ErrNoRows {
		return false, fmt.Errorf("store: no worktree %s", id)
	}
	if err != nil {
		return false, fmt.Errorf("store: read worktree %s: %w", id, err)
	}
	return detached.Valid, nil
}

// detachWorktree folds worktree.detached: the named linked Worktree of the
// named Clone gains a detach mark. The main worktree is never detached, and a
// row is detached at most once between re-attaches.
func detachWorktree(ctx context.Context, tx *sql.Tx, ev Event) error {
	var p WorktreeDetached
	if err := decodeStrict(ev, &p); err != nil {
		return err
	}
	clone, name, detached, err := worktreeTombstoneRow(ctx, tx, ev)
	if err != nil {
		return err
	}
	if clone != p.Clone {
		return fmt.Errorf("store: %s names clone %s, but worktree %s belongs to clone %s", ev.Type, p.Clone, ev.Subject, clone)
	}
	if !name.Valid {
		return fmt.Errorf("store: %s cannot detach the main worktree of clone %s", ev.Type, clone)
	}
	if detached.Valid {
		return fmt.Errorf("store: %s: worktree %s is already detached", ev.Type, ev.Subject)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE worktrees SET detached_event = ?, last_event = ? WHERE id = ?`, ev.ID, ev.ID, ev.Subject)
	if err != nil {
		return fmt.Errorf("store: project %s: %w", ev.Type, err)
	}
	return exactlyRows(res, 1, ev)
}

// reattachWorktree folds worktree.reattached: a detached row is live again.
func reattachWorktree(ctx context.Context, tx *sql.Tx, ev Event) error {
	var p WorktreeReattached
	if err := decodeStrict(ev, &p); err != nil {
		return err
	}
	clone, _, detached, err := worktreeTombstoneRow(ctx, tx, ev)
	if err != nil {
		return err
	}
	if clone != p.Clone {
		return fmt.Errorf("store: %s names clone %s, but worktree %s belongs to clone %s", ev.Type, p.Clone, ev.Subject, clone)
	}
	if !detached.Valid {
		return fmt.Errorf("store: %s: worktree %s is not detached", ev.Type, ev.Subject)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE worktrees SET detached_event = NULL, last_event = ? WHERE id = ?`, ev.ID, ev.Subject)
	if err != nil {
		return fmt.Errorf("store: project %s: %w", ev.Type, err)
	}
	return exactlyRows(res, 1, ev)
}

func worktreeTombstoneRow(ctx context.Context, tx *sql.Tx, ev Event) (clone string, name, detached sql.NullString, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT clone, name, detached_event FROM worktrees WHERE id = ?`, ev.Subject).Scan(&clone, &name, &detached)
	if err == sql.ErrNoRows {
		return "", name, detached, fmt.Errorf("store: %s names no worktree %s", ev.Type, ev.Subject)
	}
	if err != nil {
		return "", name, detached, fmt.Errorf("store: project %s: %w", ev.Type, err)
	}
	return clone, name, detached, nil
}
