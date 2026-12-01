package store

// Adoption knowledge lives in immutable events, independent of association
// generation and of rebuildable projections. No transport table owns it.
func v18Statements() []string {
	return []string{seedTaxonomy(V18Taxonomy)}
}
