package store

// Dispatch associations extend the private execution model without fabricating
// Runs or changing the meaning of historical neutral render brackets.
func v17Statements() []string {
	return []string{
		seedTaxonomy(V17Taxonomy),
		`INSERT INTO store_meta(key,value) VALUES ('location_id',lower(hex(randomblob(16)))),('location_label',''),('location_revision','1')`,
		`CREATE TABLE ownership_facts (repo TEXT NOT NULL REFERENCES repos(id), id TEXT NOT NULL, payload TEXT NOT NULL, event TEXT NOT NULL REFERENCES events(id), PRIMARY KEY(repo,id)) STRICT, WITHOUT ROWID`,
		`CREATE TABLE dispatch_ownership (dispatch TEXT PRIMARY KEY REFERENCES dispatches(id), matter TEXT NOT NULL REFERENCES nodes(id), claim TEXT NOT NULL) STRICT, WITHOUT ROWID`,
		`CREATE TABLE attention_reports (repo TEXT NOT NULL REFERENCES repos(id), location TEXT NOT NULL, clone TEXT NOT NULL, worktree TEXT NOT NULL, revision INTEGER NOT NULL, payload TEXT NOT NULL, event TEXT NOT NULL REFERENCES events(id), PRIMARY KEY(repo,location,clone,worktree)) STRICT, WITHOUT ROWID`,
		`CREATE TABLE location_reports (repo TEXT NOT NULL REFERENCES repos(id), location TEXT NOT NULL, revision INTEGER NOT NULL, label TEXT NOT NULL, PRIMARY KEY(repo,location)) STRICT, WITHOUT ROWID`,
		// Verified receipts are evidence, not a projection or payload authority.
		`CREATE TABLE ownership_attribution (repo TEXT NOT NULL, claim TEXT NOT NULL, service TEXT NOT NULL, account TEXT NOT NULL, PRIMARY KEY(repo,claim,service)) STRICT, WITHOUT ROWID`,
		`CREATE TRIGGER ownership_facts_no_update BEFORE UPDATE ON ownership_facts BEGIN SELECT RAISE(ABORT,'ownership facts are immutable'); END`,
		`CREATE TRIGGER dispatch_ownership_no_update BEFORE UPDATE ON dispatch_ownership BEGIN SELECT RAISE(ABORT,'original dispatch claim is immutable'); END`,
		`CREATE TRIGGER ownership_facts_no_delete BEFORE DELETE ON ownership_facts WHEN NOT EXISTS(SELECT 1 FROM store_meta WHERE key='rebuilding') BEGIN SELECT RAISE(ABORT,'only a rebuild may clear it'); END`,
		`CREATE TRIGGER dispatch_ownership_no_delete BEFORE DELETE ON dispatch_ownership WHEN NOT EXISTS(SELECT 1 FROM store_meta WHERE key='rebuilding') BEGIN SELECT RAISE(ABORT,'only a rebuild may clear it'); END`,
		`CREATE TRIGGER attention_reports_no_delete BEFORE DELETE ON attention_reports WHEN NOT EXISTS(SELECT 1 FROM store_meta WHERE key='rebuilding') BEGIN SELECT RAISE(ABORT,'only a rebuild may clear it'); END`,
		`CREATE TRIGGER location_reports_no_delete BEFORE DELETE ON location_reports WHEN NOT EXISTS(SELECT 1 FROM store_meta WHERE key='rebuilding') BEGIN SELECT RAISE(ABORT,'only a rebuild may clear it'); END`,
		`CREATE TRIGGER ownership_attribution_no_update BEFORE UPDATE ON ownership_attribution BEGIN SELECT RAISE(ABORT,'verified attribution is immutable'); END`,
		`CREATE TRIGGER ownership_attribution_no_delete BEFORE DELETE ON ownership_attribution BEGIN SELECT RAISE(ABORT,'verified attribution is immutable'); END`,
	}
}
