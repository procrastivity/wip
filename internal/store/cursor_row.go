package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// CursorRow reports whether clone+worktree has a cursor row and its node.
// A row with an empty node is an explicit clear (`next --clear`).
func (v View) CursorRow(ctx context.Context, clone, worktree string) (node string, exists bool, err error) {
	var n sql.NullString
	err = v.q.QueryRowContext(ctx,
		`SELECT node FROM cursors WHERE clone = ? AND worktree = ?`, clone, worktree).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: read the cursor row for %s/%s: %w", clone, worktree, err)
	}
	return n.String, true, nil
}
