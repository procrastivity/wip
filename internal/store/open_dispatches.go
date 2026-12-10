package store

import (
	"context"
	"database/sql"
	"fmt"
)

// OpenMatterDispatch is one open Dispatch on this store that names a Matter.
// Dispatches are execution facts and never travel, so every row is this
// host's own work.
type OpenMatterDispatch struct {
	ID       string
	Clone    string
	Worktree string
	// Name is the Worktree's name: "" for the main worktree.
	Name   string
	Matter string
	// Run is the scheduler Run that owns the Dispatch; "" for an interactive
	// `dispatch start`.
	Run string
	// Detached reports that `clone prune` detached the Worktree (v19+).
	Detached bool
}

// Open Matter dispatches, by schema. A Run's claim Dispatch names its Matter
// in dispatches.matter; an interactive `dispatch start` (v17+) names it only
// in dispatch_ownership. A plain Dispatch — the bracket `refresh` opens —
// names no Matter and is never listed.
const (
	openMatterDispatchesV2 = `SELECT d.id, d.clone, d.worktree, COALESCE(w.name, ''), d.matter, COALESCE(d.run, ''), 0
		FROM dispatches d JOIN worktrees w ON w.id = d.worktree JOIN nodes n ON n.id = d.matter
		WHERE d.state = 'open' AND n.repo = ? ORDER BY d.birth_event`
	openMatterDispatchesV17 = `SELECT d.id, d.clone, d.worktree, COALESCE(w.name, ''), COALESCE(d.matter, o.matter), COALESCE(d.run, ''), 0
		FROM dispatches d LEFT JOIN dispatch_ownership o ON o.dispatch = d.id
		JOIN worktrees w ON w.id = d.worktree JOIN nodes n ON n.id = COALESCE(d.matter, o.matter)
		WHERE d.state = 'open' AND n.repo = ? ORDER BY d.birth_event`
	openMatterDispatchesV19 = `SELECT d.id, d.clone, d.worktree, COALESCE(w.name, ''), COALESCE(d.matter, o.matter), COALESCE(d.run, ''), w.detached_event IS NOT NULL
		FROM dispatches d LEFT JOIN dispatch_ownership o ON o.dispatch = d.id
		JOIN worktrees w ON w.id = d.worktree JOIN nodes n ON n.id = COALESCE(d.matter, o.matter)
		WHERE d.state = 'open' AND n.repo = ? ORDER BY d.birth_event`
)

// OpenMatterDispatches lists the open Dispatches whose Matter belongs to
// repo, oldest first. It reads only.
func (v View) OpenMatterDispatches(ctx context.Context, repo string) ([]OpenMatterDispatch, error) {
	var query string
	switch {
	case v.schemaVersion >= 19:
		query = openMatterDispatchesV19
	case v.schemaVersion >= 17:
		query = openMatterDispatchesV17
	case v.schemaVersion >= 2:
		query = openMatterDispatchesV2
	default:
		return nil, nil
	}
	rows, err := v.q.QueryContext(ctx, query, repo)
	if err != nil {
		return nil, fmt.Errorf("store: list open Matter dispatches of %s: %w", repo, err)
	}
	defer func() { _ = rows.Close() }()
	var out []OpenMatterDispatch
	for rows.Next() {
		var d OpenMatterDispatch
		var matter sql.NullString
		if err := rows.Scan(&d.ID, &d.Clone, &d.Worktree, &d.Name, &matter, &d.Run, &d.Detached); err != nil {
			return nil, fmt.Errorf("store: list open Matter dispatches of %s: %w", repo, err)
		}
		d.Matter = matter.String
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list open Matter dispatches of %s: %w", repo, err)
	}
	return out, nil
}
