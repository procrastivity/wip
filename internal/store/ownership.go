package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Portable coordination types have independent subjects and command groups.
const (
	TypeOwnershipRecorded = "ownership.recorded"
	TypeAttentionReported = "attention.reported"
	TypeLocationReported  = "location.reported"
)

// V17Taxonomy registers advisory ownership and reported attention.
var V17Taxonomy = []EventType{
	durable(TypeOwnershipRecorded, Family("ownership")),
	durable(TypeAttentionReported, Family("attention")),
	durable(TypeLocationReported, Family("location")),
}

// Location identifies one continuing store, independently of Repo origins.
type Location struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Revision int64  `json:"revision"`
}

// Location returns persisted store identity and mutable display metadata.
func (v View) Location(ctx context.Context) (Location, error) {
	var l Location
	err := v.q.QueryRowContext(ctx, `SELECT (SELECT value FROM store_meta WHERE key='location_id'),(SELECT value FROM store_meta WHERE key='location_label'),CAST((SELECT value FROM store_meta WHERE key='location_revision') AS INTEGER)`).Scan(&l.ID, &l.Label, &l.Revision)
	return l, err
}

func initializeLocation(ctx context.Context, tx *sql.Tx, _ *migrationIDs) error {
	label, err := os.Hostname()
	if err != nil || label == "" {
		label = "local"
	}
	_, err = tx.ExecContext(ctx, `UPDATE store_meta SET value=? WHERE key='location_label'`, label)
	return err
}

// RenameLocation changes only display metadata. Every attached Repo gets an
// independent portable command, so old clients can reject it without losing work.
func (s *Store) RenameLocation(ctx context.Context, label string) (Location, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return Location{}, fmt.Errorf("location label must not be empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Location{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.loadFloorFrom(ctx, tx); err != nil {
		return Location{}, err
	}
	l, err := (View{q: tx}).Location(ctx)
	if err != nil {
		return l, err
	}
	l.Label = label
	l.Revision++
	if _, err = tx.ExecContext(ctx, `UPDATE store_meta SET value=? WHERE key='location_label'`, label); err != nil {
		return l, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE store_meta SET value=? WHERE key='location_revision'`, strconv.FormatInt(l.Revision, 10)); err != nil {
		return l, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM repos`)
	if err != nil {
		return l, err
	}
	var repos []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return l, err
		}
		repos = append(repos, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return l, err
	}
	for _, repo := range repos {
		ev, e := s.stamp(Request{Actor: ActorHuman, Env: Env{Repo: repo}}, Draft{Type: TypeLocationReported, Subject: s.NewID(), Payload: l})
		if e != nil {
			return l, e
		}
		ev.Causation, ev.Correlation = ev.ID, ev.ID
		if e = appendEvent(ctx, tx, ev); e != nil {
			return l, e
		}
		if e = applyEventVersion(ctx, tx, ev, s.version); e != nil {
			return l, e
		}
	}
	return l, tx.Commit()
}

// OwnershipFact is immutable. A claim supersedes exactly its observed set;
// a release has no claim and names one target. Dependencies need not be present.
type OwnershipFact struct {
	Matter   string   `json:"matter"`
	Location Location `json:"location"`
	Claim    bool     `json:"claim"`
	Targets  []string `json:"targets,omitempty"`
}

// OwnershipClaim names an immutable ownership fact.
type OwnershipClaim struct {
	ID string `json:"id"`
	OwnershipFact
}

func validateOwnership(p OwnershipFact) error {
	if !IsIdentityShaped(p.Matter) || p.Location.ID == "" || p.Location.Revision < 1 || p.Location.Label == "" || (!p.Claim && len(p.Targets) != 1) {
		return fmt.Errorf("invalid ownership fact")
	}
	seen := map[string]bool{}
	for _, id := range p.Targets {
		if !IsIdentityShaped(id) || seen[id] {
			return fmt.Errorf("invalid ownership target")
		}
		seen[id] = true
	}
	return nil
}

// Ownership returns outstanding claims without choosing a timestamp winner.
func (v View) Ownership(ctx context.Context, matter string) ([]OwnershipClaim, error) {
	rows, err := v.q.QueryContext(ctx, `SELECT f.id,f.payload FROM ownership_facts f WHERE json_extract(f.payload,'$.matter')=? AND (NOT EXISTS(SELECT 1 FROM nodes WHERE id=?) OR f.repo=(SELECT repo FROM nodes WHERE id=?)) AND json_extract(f.payload,'$.claim')=1 AND NOT EXISTS (SELECT 1 FROM ownership_facts r,json_each(r.payload,'$.targets') t WHERE r.repo=f.repo AND json_extract(r.payload,'$.matter')=json_extract(f.payload,'$.matter') AND t.value=f.id) ORDER BY f.id`, matter, matter, matter)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []OwnershipClaim{}
	for rows.Next() {
		var c OwnershipClaim
		var raw string
		if err = rows.Scan(&c.ID, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &c.OwnershipFact); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (v View) ownershipFact(ctx context.Context, repo, id string) (OwnershipFact, error) {
	var p OwnershipFact
	var raw string
	err := v.q.QueryRowContext(ctx, `SELECT payload FROM ownership_facts WHERE repo=? AND id=?`, repo, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &p)
	}
	return p, err
}

func (v View) canRelease(ctx context.Context, repo, id string) error {
	p, err := v.ownershipFact(ctx, repo, id)
	if err != nil {
		return err
	}
	if !p.Claim {
		return fmt.Errorf("not an ownership claim")
	}
	l, err := v.Location(ctx)
	if err != nil {
		return err
	}
	// Local authorship survives login and loss of connectivity. Imported payloads
	// cannot acquire this privilege by merely copying a location ID.
	var native bool
	err = v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ownership_facts f JOIN events e ON e.id=f.event WHERE f.repo=? AND f.id=? AND e.actor<>?)`, repo, id, integrationEffectActor).Scan(&native)
	if err != nil {
		return err
	}
	local := native && p.Location.ID == l.ID
	accounts, err := exchangeTableExists(ctx, v.q, "exchange_accounts")
	if err != nil {
		return err
	}
	if !accounts {
		if local {
			return nil
		}
		return fmt.Errorf("refusal.ownership-release: claim %s has no verified personal attribution; explicitly take over first", id)
	}
	var own bool
	var endpoint, account string
	err = v.q.QueryRowContext(ctx, `SELECT b.endpoint,a.account FROM exchange_bindings b JOIN exchange_accounts a ON a.repo=b.repo WHERE b.repo=?`, repo).Scan(&endpoint, &account)
	if err == sql.ErrNoRows {
		if local {
			return nil
		}
		return fmt.Errorf("refusal.ownership-release: claim %s has no verified personal attribution; explicitly take over first", id)
	}
	if err != nil {
		return err
	}
	err = v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ownership_attribution WHERE repo=? AND claim=? AND service=? AND account=?)`, repo, id, ownershipService(endpoint), account).Scan(&own)
	if err != nil {
		return err
	}
	if !own {
		if local {
			var known bool
			if err = v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ownership_attribution WHERE repo=? AND claim=?)`, repo, id).Scan(&known); err != nil {
				return err
			}
			if !known {
				return nil
			}
		}
		return fmt.Errorf("refusal.ownership-release: claim %s is not verifiably yours; explicitly take over, then release the replacement", id)
	}
	return nil
}

// TakeOwnership is also used by StartMatterDispatch inside its transaction.
// observed=nil means no takeover; a non-nil exact set opts into takeover.
func (t *Tx) TakeOwnership(ctx context.Context, repo, matter string, observed []string) (string, []Draft, error) {
	n, err := t.Node(ctx, matter)
	if err != nil {
		return "", nil, err
	}
	if n.Repo != repo || n.Kind != ScaleMatter || n.Lifecycle == Done || n.Lifecycle == Canceled {
		return "", nil, fmt.Errorf("refusal.ownership-target: expected unfinished Matter in this Repo")
	}
	l, err := t.Location(ctx)
	if err != nil {
		return "", nil, err
	}
	claims, err := t.Ownership(ctx, matter)
	if err != nil {
		return "", nil, err
	}
	ids := make([]string, 0, len(claims))
	for _, c := range claims {
		ids = append(ids, c.ID)
	}
	if observed != nil {
		observed = slices.Clone(observed)
		slices.Sort(observed)
		if !slices.Equal(ids, observed) {
			return "", nil, fmt.Errorf("refusal.ownership-changed: observed claim set changed; inspect ownership and retry explicitly")
		}
	} else if len(claims) > 0 {
		if len(claims) == 1 && claims[0].Location.ID == l.ID && t.canRelease(ctx, repo, claims[0].ID) == nil {
			return claims[0].ID, nil, nil
		}
		return "", nil, fmt.Errorf("refusal.ownership-takeover-required: Matter %s has %d known claim(s); inspect and explicitly take over", matter, len(claims))
	}
	id := t.NewID()
	return id, []Draft{{Type: TypeOwnershipRecorded, Subject: id, Payload: OwnershipFact{Matter: matter, Location: l, Claim: true, Targets: observed}}}, nil
}

// TakeOwnership creates or reuses ownership, or supersedes exactly observed claims.
func (s *Store) TakeOwnership(ctx context.Context, req Request, matter string, observed []string) (string, error) {
	var id string
	_, err := s.Commit(ctx, req, func(ctx context.Context, t *Tx) ([]Draft, error) {
		var d []Draft
		var e error
		id, d, e = t.TakeOwnership(ctx, req.Env.Repo, matter, observed)
		return d, e
	})
	if err == ErrNoEvent {
		err = nil
	}
	return id, err
}

func (t *Tx) releaseDraft(ctx context.Context, repo, id string) (Draft, error) {
	if err := t.canRelease(ctx, repo, id); err != nil {
		return Draft{}, err
	}
	p, err := t.ownershipFact(ctx, repo, id)
	if err != nil {
		return Draft{}, err
	}
	l, err := t.Location(ctx)
	if err != nil {
		return Draft{}, err
	}
	return Draft{Type: TypeOwnershipRecorded, Subject: t.NewID(), Payload: OwnershipFact{Matter: p.Matter, Location: l, Targets: []string{id}}}, nil
}

// ReleaseOwnership releases only the named personal claim, never a successor.
func (s *Store) ReleaseOwnership(ctx context.Context, req Request, id string) error {
	_, err := s.Commit(ctx, req, func(ctx context.Context, t *Tx) ([]Draft, error) {
		d, err := t.releaseDraft(ctx, req.Env.Repo, id)
		return []Draft{d}, err
	})
	return err
}

// StartMatterDispatch preserves the scheduler's Run when provided, but an
// interactive start needs no invented Run. Ownership and execution are atomic.
func (s *Store) StartMatterDispatch(ctx context.Context, req Request, matter, run string, observed []string) (Dispatch, error) {
	var id string
	_, err := s.Commit(ctx, req, func(ctx context.Context, t *Tx) ([]Draft, error) {
		n, err := t.Node(ctx, matter)
		if err != nil {
			return nil, err
		}
		claim, d, err := t.TakeOwnership(ctx, n.Repo, matter, observed)
		if err != nil {
			return nil, err
		}
		for i := range d {
			d[i].Env = &Env{Repo: n.Repo}
		}
		id = t.NewID()
		return append(d, Draft{Type: TypeDispatchOpened, Subject: id, Payload: DispatchOpened{Run: run, Matter: matter, Claim: claim}}), nil
	})
	if err != nil {
		return Dispatch{}, err
	}
	return s.Dispatch(ctx, id)
}

// CloseMatterDispatch names execution explicitly. A stale close only releases
// its original claim, never whatever claim currently owns the Matter.
func (s *Store) CloseMatterDispatch(ctx context.Context, req Request, id string, release bool) (Dispatch, error) {
	_, err := s.Commit(ctx, req, func(ctx context.Context, t *Tx) ([]Draft, error) {
		d, err := t.Dispatch(ctx, id)
		if err != nil {
			return nil, err
		}
		if d.Clone != req.Env.Clone || d.Worktree != req.Env.Worktree {
			return nil, fmt.Errorf("dispatch belongs to another worktree")
		}
		var drafts []Draft
		if d.Open {
			drafts = append(drafts, Draft{Type: TypeDispatchClosed, Subject: id, Payload: DispatchClosed{Reason: CloseCompleted}})
		}
		if release {
			if d.Claim == "" {
				return nil, fmt.Errorf("neutral dispatch has no associated ownership claim")
			}
			n, err := t.Node(ctx, d.Matter)
			if err != nil {
				return nil, err
			}
			r, err := t.releaseDraft(ctx, n.Repo, d.Claim)
			if err != nil {
				return nil, err
			}
			r.Env = &Env{Repo: n.Repo}
			drafts = append(drafts, r)
		}
		return drafts, nil
	})
	if err == ErrNoEvent {
		err = nil
	}
	if err != nil {
		return Dispatch{}, err
	}
	return s.Dispatch(ctx, id)
}

func projectCoordination(ctx context.Context, tx *sql.Tx, ev Event) error {
	switch ev.Type {
	case TypeOwnershipRecorded:
		var p OwnershipFact
		if err := decodeStrict(ev, &p); err != nil {
			return err
		}
		if err := validateOwnership(p); err != nil {
			return err
		}
		if slices.Contains(p.Targets, ev.Subject) {
			return fmt.Errorf("claim cannot supersede itself")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ownership_facts VALUES (?,?,?,?)`, ev.Repo, ev.Subject, string(ev.Payload), ev.ID); err != nil {
			return err
		}
		return projectLocation(ctx, tx, ev.Repo, p.Location)
	case TypeLocationReported:
		var p Location
		if err := decodeStrict(ev, &p); err != nil {
			return err
		}
		return projectLocation(ctx, tx, ev.Repo, p)
	case TypeAttentionReported:
		var p AttentionReport
		if err := decodeStrict(ev, &p); err != nil {
			return err
		}
		if p.Revision < 1 || p.Location.ID == "" || !IsIdentityShaped(p.Clone) || !IsIdentityShaped(p.Worktree) || (p.Node != "" && !IsIdentityShaped(p.Node)) {
			return fmt.Errorf("invalid attention report")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO attention_reports VALUES (?,?,?,?,?,?,?) ON CONFLICT(repo,location,clone,worktree) DO UPDATE SET revision=excluded.revision,payload=excluded.payload,event=excluded.event WHERE excluded.revision>attention_reports.revision`, ev.Repo, p.Location.ID, p.Clone, p.Worktree, p.Revision, string(ev.Payload), ev.ID)
		if err != nil {
			return err
		}
		return projectLocation(ctx, tx, ev.Repo, p.Location)
	}
	return fmt.Errorf("unknown coordination event")
}

func projectLocation(ctx context.Context, tx *sql.Tx, repo string, l Location) error {
	if l.ID == "" || l.Label == "" || l.Revision < 1 {
		return fmt.Errorf("invalid location report")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO location_reports VALUES (?,?,?,?) ON CONFLICT(repo,location) DO UPDATE SET revision=excluded.revision,label=excluded.label WHERE excluded.revision>location_reports.revision`, repo, l.ID, l.Revision, l.Label)
	return err
}

// AttentionReport is the latest explicit cursor state of one reporting worktree.
type AttentionReport struct {
	Location Location `json:"location"`
	Clone    string   `json:"clone"`
	Worktree string   `json:"worktree"`
	Name     string   `json:"name"`
	Revision int64    `json:"revision"`
	Node     string   `json:"node,omitempty"`
}

// ReportedAttention lists every contributor, including explicit clears.
func (v View) ReportedAttention(ctx context.Context, repo string) ([]AttentionReport, error) {
	rows, err := v.q.QueryContext(ctx, `SELECT a.payload,l.label,l.revision FROM attention_reports a JOIN location_reports l ON l.repo=a.repo AND l.location=a.location WHERE a.repo=? ORDER BY a.location,a.clone,a.worktree`, repo)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []AttentionReport{}
	for rows.Next() {
		var raw string
		var p AttentionReport
		var label string
		var revision int64
		if err = rows.Scan(&raw, &label, &revision); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, err
		}
		p.Location.Label, p.Location.Revision = label, revision
		out = append(out, p)
	}
	return out, rows.Err()
}

func coordinationType(typ string) bool {
	return typ == TypeOwnershipRecorded || typ == TypeAttentionReported || typ == TypeLocationReported
}

func ownershipService(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// First authenticated receipt wins attribution, never ownership. Re-export
// under a reset origin/account cannot rewrite the original person's evidence.
// Local transfer alone supplies no authenticated account evidence.
func retainOwnershipAttribution(ctx context.Context, tx *sql.Tx, b ExchangeBinding, source ExperimentSource, account string) error {
	if account == "" {
		return nil
	}
	for _, a := range source.Actions {
		if a.Event.Type != TypeOwnershipRecorded && a.Event.Type != TypeAttentionReported {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ownership_attribution VALUES (?,?,?,?)`, b.LocalRepo, a.Event.Subject, ownershipService(b.Endpoint), account); err != nil {
			return err
		}
	}
	return nil
}

// Attention is a separate portable command committed with the cursor write.
// It contains identities and a worktree name, never local absolute paths.
func (s *Store) appendAttention(ctx context.Context, tx *sql.Tx, cursor Event) error {
	var p CursorMoved
	if err := decode(cursor, &p); err != nil {
		return err
	}
	_, err := s.appendAttentionReport(ctx, tx, cursor.Actor, cursor.Repo, cursor.Clone, cursor.Worktree, p.Node)
	return err
}

// appendAttentionReport appends one attention.reported for clone+worktree at
// node, one revision past this location's highest report for that worktree.
// Every report gets a fresh subject identity at write time: readers take the
// report's age from that subject's ULID time, because occurred_at becomes
// receipt time after sync.
func (s *Store) appendAttentionReport(ctx context.Context, tx *sql.Tx, actor Actor, repo, clone, worktree, node string) (AttentionReport, error) {
	v := View{q: tx, schemaVersion: s.version}
	l, err := v.Location(ctx)
	if err != nil {
		return AttentionReport{}, err
	}
	var rev int64
	var name string
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM attention_reports WHERE repo=? AND location=? AND clone=? AND worktree=?`, repo, l.ID, clone, worktree).Scan(&rev); err != nil {
		return AttentionReport{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(name,''),'main') FROM worktrees WHERE id=?`, worktree).Scan(&name); err != nil {
		return AttentionReport{}, err
	}
	report := AttentionReport{Location: l, Clone: clone, Worktree: worktree, Name: name, Revision: rev, Node: node}
	ev, err := s.stamp(Request{Actor: actor, Env: Env{Repo: repo}}, Draft{Type: TypeAttentionReported, Subject: s.NewID(), Payload: report})
	if err != nil {
		return AttentionReport{}, err
	}
	ev.Causation, ev.Correlation = ev.ID, ev.ID
	if err = appendEvent(ctx, tx, ev); err != nil {
		return AttentionReport{}, err
	}
	return report, applyEventVersion(ctx, tx, ev, s.version)
}

// ReassertAttention re-sends the attention report of req.Env's Clone +
// Worktree for the cursor it already has: same node, next revision, and no
// cursor.moved. A peer keeps the highest revision, so the re-send renews the
// report's age without moving attention. ok is false, and nothing is
// written, when the store predates v17 or no cursor is set there.
func (s *Store) ReassertAttention(ctx context.Context, req Request) (AttentionReport, bool, error) {
	if s.version < 17 {
		return AttentionReport{}, false, nil
	}
	if !req.Actor.valid() {
		return AttentionReport{}, false, fmt.Errorf("store: %q is not an actor; expected human, role:<name> or system:<source>", req.Actor)
	}
	if req.Env.Repo == "" || req.Env.Clone == "" || req.Env.Worktree == "" {
		return AttentionReport{}, false, fmt.Errorf("store: re-sending attention needs a Repo, Clone and Worktree in the tier context")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AttentionReport{}, false, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.loadFloorFrom(ctx, tx); err != nil {
		return AttentionReport{}, false, err
	}
	// The same role-actor claim check Commit makes (MODEL §6).
	if name, isRole := req.Actor.Role(); isRole {
		if err = verifyRoleActor(ctx, tx, req.Env, string(name)); err != nil {
			return AttentionReport{}, false, err
		}
	}
	node, set, err := (View{q: tx, schemaVersion: s.version}).Cursor(ctx, req.Env.Clone, req.Env.Worktree)
	if err != nil || !set {
		return AttentionReport{}, false, err
	}
	report, err := s.appendAttentionReport(ctx, tx, req.Actor, req.Env.Repo, req.Env.Clone, req.Env.Worktree, node)
	if err != nil {
		return AttentionReport{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return AttentionReport{}, false, fmt.Errorf("store: commit: %w", err)
	}
	return report, true, nil
}

func classifyCoordination(ctx context.Context, v View, a ExperimentAction) (string, string, string, bool, error) {
	// Ownership is a grow-only fact set, not a node transition with a mutable
	// baseline. Unknown references are retained immediately, including releases
	// before claims. The fold validates payloads inside the group savepoint.
	switch a.Event.Type {
	case TypeOwnershipRecorded:
		var p OwnershipFact
		if err := decodeStrict(a.Event, &p); err != nil {
			return "conflict", err.Error(), "", false, nil
		}
		if err := validateOwnership(p); err != nil {
			return "conflict", err.Error(), "", false, nil
		}
		if slices.Contains(p.Targets, a.Event.Subject) {
			return "conflict", "claim cannot supersede itself", "", false, nil
		}
		var exists bool
		if err := v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ownership_facts WHERE repo=? AND id=?)`, a.Event.Repo, a.Event.Subject).Scan(&exists); err != nil {
			return "", "", "", false, err
		}
		if exists {
			return "conflict", "ownership fact identity already occupied", "", false, nil
		}
	case TypeLocationReported:
		var p Location
		if decodeStrict(a.Event, &p) != nil || p.ID == "" || p.Label == "" || p.Revision < 1 {
			return "conflict", "invalid location report", "", false, nil
		}
	default:
		var p AttentionReport
		if decodeStrict(a.Event, &p) != nil || p.Location.ID == "" || p.Location.Label == "" || p.Location.Revision < 1 || p.Revision < 1 || !IsIdentityShaped(p.Clone) || !IsIdentityShaped(p.Worktree) || (p.Node != "" && !IsIdentityShaped(p.Node)) {
			return "conflict", "invalid attention report", "", false, nil
		}
	}
	return "integrated", "", "", true, nil
}

// An upgraded client can integrate evidence retained by its older binary.
// Recover attribution from the original authenticated envelope, not today's
// binding account or a later uploader. Receipt order is not an ownership vote.
func (s *Store) recoverOwnershipAttribution(ctx context.Context, b ExchangeBinding) error {
	rows, err := s.db.QueryContext(ctx, `SELECT envelope FROM exchange_inbox WHERE repo=? AND (envelope LIKE '%ownership.recorded%' OR envelope LIKE '%attention.reported%') ORDER BY sequence`, b.LocalRepo)
	if err != nil {
		return err
	}
	var changes []ExchangeChange
	for rows.Next() {
		var raw string
		var c ExchangeChange
		if err = rows.Scan(&raw); err != nil {
			_ = rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(raw), &c); err != nil {
			_ = rows.Close()
			return err
		}
		changes = append(changes, c)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = checkExchangeBinding(ctx, tx, b); err != nil {
		return err
	}
	for _, c := range changes {
		if c.UploaderID == 0 {
			continue
		}
		var source ExperimentSource
		if err = json.Unmarshal([]byte(c.Source), &source); err != nil {
			return err
		}
		key, err := experimentSourceKey(ctx, tx, b.LocalRepo, c.GroupID)
		if err != nil {
			return err
		}
		var raw string
		if err = tx.QueryRowContext(ctx, `SELECT decision FROM experiment_sources WHERE id=?`, key).Scan(&raw); err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return err
		}
		var d ExperimentDecision
		if err = json.Unmarshal([]byte(raw), &d); err != nil {
			return err
		}
		if d.Disposition == "integrated" {
			if err = retainOwnershipAttribution(ctx, tx, b, source, fmt.Sprint(c.UploaderID)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
