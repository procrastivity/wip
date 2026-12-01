package store

import (
	"context"
	"database/sql"
	"fmt"
)

// GateSealObserved is local semantic history, never portable Done evidence.
// Initial is recorded once, before the first foreign effect. Later observations
// record only nodes that a local command actually transitions into sealed.
// Boundary names the local committed prefix, not a remote clock comparison.
type GateSealObserved struct {
	Initial  bool     `json:"initial,omitempty"`
	Boundary string   `json:"boundary"`
	Sealed   []string `json:"sealed,omitempty"`
}

// GateAdoptionSeal identifies the retained proof of a prior seal. Observation
// and Boundary are in the observing store's event namespace, not dependencies
// that another host must recreate. The enclosing source envelope retains origin.
type GateAdoptionSeal struct {
	Node        string `json:"node"`
	Observation string `json:"observation"`
}

// GateAdopted is a receiving-boundary exemption, not an original-boundary repair.
// Declaration remains byte-for-byte semantically separate from its source fact.
// Empty Seals still records first knowledge, so retries cannot widen eligibility.
type GateAdopted struct {
	DeclarationID string             `json:"declaration_id"`
	Declaration   GateDeclared       `json:"declaration"`
	Boundary      string             `json:"boundary"`
	Seals         []GateAdoptionSeal `json:"seals,omitempty"`
}

func (v View) sealedNodes(ctx context.Context, repo string) ([]string, error) {
	var nodes []string
	for _, scale := range []Scale{ScaleMatter, ScaleStage, ScaleStep} {
		sealed, err := v.sealedNodesAtScale(ctx, repo, scale)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, sealed...)
	}
	return nodes, nil
}

func (v View) gateObservationStarted(ctx context.Context, repo string) (bool, error) {
	if v.schemaVersion < 18 || repo == "" {
		return false, nil
	}
	var found bool
	err := v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE repo=? AND type=? AND actor<>? AND json_extract(payload,'$.initial')=1)`, repo, TypeGateSealObserved, integrationEffectActor).Scan(&found)
	return found, err
}

// appendGateEvidence runs under the caller's BEGIN IMMEDIATE, alongside local
// writes or receipt. Each evidence event is its own exportable command; it must
// not turn an imported effect into a new source declaration.
func (s *Store) appendGateEvidence(ctx context.Context, tx *sql.Tx, repo, typ string, payload any) (Event, error) {
	ev, err := s.stamp(Request{Actor: Actor("system:gate-adoption"), Env: Env{Repo: repo}}, Draft{Type: typ, Subject: repo, Payload: payload})
	if err != nil {
		return Event{}, err
	}
	ev.Causation, ev.Correlation = ev.ID, ev.ID
	if err := appendEvent(ctx, tx, ev); err != nil {
		return Event{}, err
	}
	return ev, applyEventVersion(ctx, tx, ev, s.version)
}

func gateEvidenceBoundary(ctx context.Context, q querier) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM events ORDER BY id DESC LIMIT 1`).Scan(&id)
	return id, err
}

func (s *Store) startGateObservations(ctx context.Context, tx *sql.Tx, repo string) error {
	if s.version < 18 {
		return nil
	}
	started, err := (View{q: tx, schemaVersion: s.version}).gateObservationStarted(ctx, repo)
	if err != nil || started {
		return err
	}
	sealed, err := s.initialGateSeals(ctx, tx, repo)
	if err != nil {
		return err
	}
	boundary, err := gateEvidenceBoundary(ctx, tx)
	if err != nil {
		return err
	}
	_, err = s.appendGateEvidence(ctx, tx, repo, TypeGateSealObserved, GateSealObserved{Initial: true, Boundary: boundary, Sealed: sealed})
	return err
}

// observeLocalSeals is called only for genuine local commands, never imports.
// Comparing the entire Repo includes descendants sealed by an enclosing close.
func (s *Store) observeLocalSeals(ctx context.Context, tx *sql.Tx, repo string, before []string) error {
	v := View{q: tx, schemaVersion: s.version}
	after, err := v.sealedNodes(ctx, repo)
	if err != nil {
		return err
	}
	prior := make(map[string]bool, len(before))
	for _, node := range before {
		prior[node] = true
	}
	var sealed []string
	for _, node := range after {
		if !prior[node] {
			sealed = append(sealed, node)
		}
	}
	if len(sealed) == 0 {
		return nil
	}
	boundary, err := gateEvidenceBoundary(ctx, tx)
	if err != nil {
		return err
	}
	_, err = s.appendGateEvidence(ctx, tx, repo, TypeGateSealObserved, GateSealObserved{Boundary: boundary, Sealed: sealed})
	return err
}

// recordGateAdoptions freezes knowledge on first receipt, even when a source
// group cannot activate yet. It runs before the candidate savepoint, so pending
// dependencies cannot move the receiving boundary on recheck. All declarations
// in a command see the same pre-activation state; split receipts retain it via
// the exemptions installed atomically with each declaration.
func (s *Store) recordGateAdoptions(ctx context.Context, tx *sql.Tx, source ExperimentSource, target string) error {
	if s.version < 18 || !experimentSourceCompatible(source.Version) {
		return nil
	}
	v := View{q: tx, schemaVersion: s.version}
	repos := map[string]bool{}
	boundaries := map[string]string{}
	for _, a := range source.Actions {
		repo := a.Event.Repo
		if target != "" {
			repo = target
		}
		repos[repo] = true
	}
	for repo := range repos {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM repos WHERE id=?)`, repo).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			continue
		}
		if err := s.startGateObservations(ctx, tx, repo); err != nil {
			return err
		}
		boundary, err := gateEvidenceBoundary(ctx, tx)
		if err != nil {
			return err
		}
		boundaries[repo] = boundary
	}
	for _, a := range source.Actions {
		var declaration GateDeclared
		if a.Event.Type != TypeGateDeclared || a.Event.Subject != a.Event.Repo || decodeStrict(a.Event, &declaration) != nil || declaration.Gate == "" {
			continue
		}
		repo := a.Event.Repo
		if target != "" {
			repo = target
		}
		started, err := v.gateObservationStarted(ctx, repo)
		if err != nil {
			return err
		}
		if !started {
			continue
		}
		_, known, err := experimentGateDeclaration(ctx, v, repo, declaration.Gate)
		if err != nil {
			return err
		}
		if known {
			continue
		}
		var recorded bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE repo=? AND type=? AND actor<>? AND json_extract(payload,'$.declaration.gate')=?)`, repo, TypeGateAdopted, integrationEffectActor, declaration.Gate).Scan(&recorded); err != nil {
			return err
		}
		if recorded {
			continue
		}
		// A pre-policy retained declaration already established knowledge but
		// carries no adoption snapshot. Recheck/reset is not first receipt.
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM experiment_actions a JOIN experiment_sources s ON s.id=a.source_group WHERE (s.target_repo=? OR (s.target_repo='' AND json_extract(s.source,'$.Actions[0].Event.Repo')=?)) AND (a.id=? OR a.id LIKE ?))`, repo, repo, a.Event.ID, "%:"+a.Event.ID).Scan(&recorded); err != nil {
			return err
		}
		if recorded {
			continue
		}
		switch declaration.Scale {
		case ScaleMatter, ScaleStage, ScaleStep:
		default:
			continue // Invalid source content remains the classifier's conflict.
		}
		eligible, err := v.sealedNodes(ctx, repo)
		if err != nil {
			return err
		}
		boundary := boundaries[repo]
		history, err := v.eventList(ctx, `SELECT `+eventColumns+` FROM events WHERE repo=? AND type IN (?,?,?) AND id<=? ORDER BY id`, repo, TypeGateSealObserved, TypeGateAdopted, TypeGateDeclared, boundary)
		if err != nil {
			return err
		}
		witnesses := map[string]string{}
		for _, ev := range history {
			if ev.Type == TypeGateSealObserved && ev.Actor != integrationEffectActor {
				var p GateSealObserved
				if err := decodeStrict(ev, &p); err != nil {
					return err
				}
				for _, node := range p.Sealed {
					witnesses[node] = ev.ID
				}
			} else if ev.Type == TypeGateAdopted {
				var p GateAdopted
				if err := decodeStrict(ev, &p); err != nil {
					return err
				}
				for _, seal := range p.Seals {
					witnesses[seal.Node] = ev.ID
				}
			} else if ev.Type == TypeGateDeclared {
				var p GateDeclared
				if err := decodeStrict(ev, &p); err != nil {
					return err
				}
				for _, node := range p.Exempt {
					witnesses[node] = ev.ID
				}
			}
		}
		p := GateAdopted{DeclarationID: a.Event.ID, Declaration: declaration, Boundary: boundary}
		for _, node := range eligible {
			if witness := witnesses[node]; witness != "" {
				applies, err := gateAdoptionApplies(ctx, v, repo, node, declaration.Scale)
				if err != nil {
					return err
				}
				if applies {
					p.Seals = append(p.Seals, GateAdoptionSeal{Node: node, Observation: witness})
				}
			}
		}
		if _, err := s.appendGateEvidence(ctx, tx, repo, TypeGateAdopted, p); err != nil {
			return err
		}
	}
	return nil
}

func validateGateAdoption(ev Event) (GateAdopted, error) {
	var p GateAdopted
	if err := decodeStrict(ev, &p); err != nil {
		return p, err
	}
	if ev.Subject != ev.Repo || !IsIdentityShaped(p.DeclarationID) || !IsIdentityShaped(p.Boundary) || p.Declaration.Gate == "" {
		return p, fmt.Errorf("store: invalid gate adoption boundary")
	}
	switch p.Declaration.Scale {
	case ScaleMatter, ScaleStage, ScaleStep:
	default:
		return p, fmt.Errorf("store: invalid gate adoption scale")
	}
	seen := map[string]bool{}
	for _, seal := range p.Seals {
		if !IsIdentityShaped(seal.Node) || !IsIdentityShaped(seal.Observation) || seen[seal.Node] {
			return p, fmt.Errorf("store: invalid gate adoption seal")
		}
		seen[seal.Node] = true
	}
	return p, nil
}

// applyGateAdoption never recomputes eligibility. A native first receipt may
// precede its declaration; that declaration will install these exemptions in
// the same transaction as its activation. Imported facts wait for declarations.
func applyGateAdoption(ctx context.Context, tx *sql.Tx, ev Event, through string) error {
	p, err := validateGateAdoption(ev)
	if err != nil {
		return err
	}
	for _, seal := range p.Seals {
		applies, err := gateAdoptionApplies(ctx, View{q: tx}, ev.Repo, seal.Node, p.Declaration.Scale)
		if err != nil {
			return err
		}
		if !applies {
			return fmt.Errorf("store: adoption seal is outside the declaration's scope")
		}
	}
	history, err := (View{q: tx}).eventList(ctx, `SELECT `+eventColumns+` FROM events WHERE repo=? AND type=? AND id<=? ORDER BY id`, ev.Repo, TypeGateDeclared, through)
	if err != nil {
		return err
	}
	for _, declaration := range history {
		var d GateDeclared
		if err := decodeStrict(declaration, &d); err != nil {
			return err
		}
		if d.Gate != p.Declaration.Gate || d.Scale != p.Declaration.Scale || !experimentSameStrings(d.Exempt, p.Declaration.Exempt) {
			continue
		}
		for _, seal := range p.Seals {
			if _, err := tx.ExecContext(ctx, `INSERT INTO gate_exemptions(repo,gate,node) VALUES (?,?,?) ON CONFLICT DO NOTHING`, ev.Repo, d.Gate, seal.Node); err != nil {
				return err
			}
		}
	}
	return nil
}

// A seal may belong to a descendant of the requirement's subject. Exempt that
// exact sealed target, never its unfinished ancestor or an unrelated sibling.
// Scope survives removal: folding frozen evidence must still resolve retained
// identities. Receipt selects live sealed nodes and incoming admission checks
// liveness separately; replay never recomputes that eligibility.
func gateAdoptionApplies(ctx context.Context, v View, repo, node string, scale Scale) (bool, error) {
	for node != "" {
		n, err := scanNode(v.q.QueryRowContext(ctx, `SELECT `+nodeColumns+` FROM nodes WHERE id=?`, node))
		if err != nil {
			return false, fmt.Errorf("store: read gate adoption node %s: %w", node, err)
		}
		if n.Repo != repo {
			return false, nil
		}
		if n.Kind == scale {
			return true, nil
		}
		node = n.Parent
	}
	return false, nil
}

// Existing exchange installations need the same evidence floor as new ones.
// Reconstruct the pre-first-import seals and later locally caused transitions
// from the retained local log once, rather than blessing today's imported Done
// rows or excluding genuinely locally sealed imported work. The savepoint only
// borrows the ordinary rebuild projections; none of this replay is committed.
func (s *Store) initialGateSeals(ctx context.Context, tx *sql.Tx, repo string) ([]string, error) {
	v := View{q: tx, schemaVersion: s.version}
	events, err := v.Events(ctx)
	if err != nil {
		return nil, err
	}
	imported := false
	for _, ev := range events {
		if ev.Repo == repo && (ev.Actor == integrationEffectActor || ev.Type == TypeWorkImported || ev.Type == TypeWorkSnapshot) {
			imported = true
			break
		}
	}
	if !imported {
		return v.sealedNodes(ctx, repo)
	}
	if _, err := tx.ExecContext(ctx, `SAVEPOINT gate_seal_history; PRAGMA defer_foreign_keys=ON; INSERT INTO store_meta(key,value) VALUES ('rebuilding','1')`); err != nil {
		return nil, err
	}
	for _, table := range projectionTablesForTx(ctx, tx, s.version) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil { //nolint:gosec // package-owned projection names
			return nil, err
		}
	}
	qualified := map[string]bool{}
	started := false
	for i := 0; i < len(events); {
		end := i + 1
		for end < len(events) && events[end].Correlation == events[i].Correlation {
			end++
		}
		foreign, relevant := false, false
		for _, ev := range events[i:end] {
			if ev.Repo == repo {
				relevant = true
				foreign = foreign || ev.Actor == integrationEffectActor || ev.Type == TypeWorkImported || ev.Type == TypeWorkSnapshot
			}
		}
		var before []string
		if relevant {
			before, err = v.sealedNodes(ctx, repo)
			if err != nil {
				return nil, err
			}
		}
		if foreign && !started {
			for _, node := range before {
				qualified[node] = true
			}
			started = true
		}
		for _, ev := range events[i:end] {
			if err := applyEventVersion(ctx, tx, ev, s.version); err != nil {
				return nil, fmt.Errorf("store: reconstruct gate seals at %s: %w", ev.ID, err)
			}
		}
		if relevant && started && !foreign {
			after, err := v.sealedNodes(ctx, repo)
			if err != nil {
				return nil, err
			}
			prior := map[string]bool{}
			for _, node := range before {
				prior[node] = true
			}
			for _, node := range after {
				if !prior[node] {
					qualified[node] = true
				}
			}
		}
		i = end
	}
	if _, err := tx.ExecContext(ctx, `ROLLBACK TO gate_seal_history; RELEASE gate_seal_history`); err != nil {
		return nil, err
	}
	sealed, err := v.sealedNodes(ctx, repo)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, node := range sealed {
		if qualified[node] {
			out = append(out, node)
		}
	}
	return out, nil
}

func experimentClassifyGateAdopted(ctx context.Context, v View, a ExperimentAction) (string, string, string, bool, error) {
	p, err := validateGateAdoption(a.Event)
	if err != nil {
		return "conflict", "invalid gate adoption evidence", "", false, nil
	}
	history, err := experimentSubjectHistory(ctx, v, a.Event.Subject)
	if err != nil {
		return "", "", "", false, err
	}
	if disp, reason, effect, ok := experimentEcho(history, a.Event); ok {
		return disp, reason, effect, false, nil
	}
	declaredID, err := experimentMappedEvidence(ctx, v, p.DeclarationID, a.Event.Repo)
	if err != nil {
		return "", "", "", false, err
	}
	var declaration *GateDeclared
	for _, ev := range history {
		if ev.Type != TypeGateDeclared || ev.ID != declaredID {
			continue
		}
		var d GateDeclared
		if err := decodeStrict(ev, &d); err != nil {
			return "", "", "", false, err
		}
		if d.Gate == p.Declaration.Gate {
			declaration = &d
			break
		}
	}
	if declaration == nil {
		return "pending", "gate adoption awaiting declaration", "", false, nil
	}
	if declaration.Scale != p.Declaration.Scale || !experimentSameStrings(declaration.Exempt, p.Declaration.Exempt) {
		return "conflict", "gate adoption declaration snapshot differs", "", false, nil
	}
	for _, seal := range p.Seals {
		if _, err := v.Node(ctx, seal.Node); err != nil {
			var present bool
			if err := v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE id=?)`, seal.Node).Scan(&present); err != nil {
				return "", "", "", false, err
			}
			if present {
				return "conflict", "gate adoption names a removed node", "", false, nil
			}
			return "pending", "gate adoption awaiting sealed node", "", false, nil
		}
		applies, err := gateAdoptionApplies(ctx, v, a.Event.Repo, seal.Node, p.Declaration.Scale)
		if err != nil {
			return "", "", "", false, err
		}
		if !applies {
			return "conflict", "gate adoption seal outside declaration scope", "", false, nil
		}
	}
	return "integrated", "", "", true, nil
}

func applyPriorGateAdoptions(ctx context.Context, tx *sql.Tx, declaration Event) error {
	var d GateDeclared
	if err := decodeStrict(declaration, &d); err != nil {
		return err
	}
	history, err := (View{q: tx}).eventList(ctx, `SELECT `+eventColumns+` FROM events WHERE repo=? AND type=? AND id<? ORDER BY id`, declaration.Repo, TypeGateAdopted, declaration.ID)
	if err != nil {
		return err
	}
	for _, ev := range history {
		var p GateAdopted
		if err := decodeStrict(ev, &p); err != nil {
			return err
		}
		if p.Declaration.Gate != d.Gate || p.Declaration.Scale != d.Scale || !experimentSameStrings(p.Declaration.Exempt, d.Exempt) {
			continue
		}
		// Use the activation boundary to include this declaration, not future
		// events that are already present in the log during a rebuild.
		if err := applyGateAdoption(ctx, tx, ev, declaration.ID); err != nil {
			return err
		}
	}
	return nil
}
