package store

// v19 lets a Worktree be detached when its git worktree is gone, and
// re-attached when git re-creates one under the same name. The column is
// nullable and every pre-v19 log has no detach, so NULL is already the folded
// value: no projection-version bump.
func v19Statements() []string {
	return []string{
		`ALTER TABLE worktrees ADD COLUMN detached_event TEXT REFERENCES events(id)`,
		seedTaxonomy(V19Taxonomy),
	}
}
