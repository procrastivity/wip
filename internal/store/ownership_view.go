package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// ClaimPerson is service-qualified authenticated attribution, not a payload name.
type ClaimPerson struct {
	Service string `json:"service"`
	Account string `json:"account"`
}

// ClaimDetail presents ownership with current labels and release permission.
type ClaimDetail struct {
	OwnershipClaim
	People   []ClaimPerson `json:"people"`
	Personal bool          `json:"personal"`
	Label    string        `json:"label"`
}

// OwnershipHistory retains both claims and their exact resolutions.
type OwnershipHistory struct {
	ID string `json:"id"`
	OwnershipFact
	People []ClaimPerson `json:"people"`
}

// DispatchWarning describes changed ownership without stopping local execution.
type DispatchWarning struct {
	Dispatch string `json:"dispatch"`
	Claim    string `json:"claim"`
	Warning  string `json:"warning"`
}

// MatterCoordination separates current claims, history and execution warnings.
type MatterCoordination struct {
	Matter           string             `json:"matter"`
	State            string             `json:"state"`
	Claims           []ClaimDetail      `json:"claims"`
	History          []OwnershipHistory `json:"history"`
	DispatchWarnings []DispatchWarning  `json:"dispatch_warnings"`
}

// MatterCoordination returns inspectable advisory state for a whole Matter.
func (v View) MatterCoordination(ctx context.Context, matter string) (MatterCoordination, error) {
	out := MatterCoordination{Matter: matter, State: "unowned", Claims: []ClaimDetail{}, History: []OwnershipHistory{}, DispatchWarnings: []DispatchWarning{}}
	claims, err := v.Ownership(ctx, matter)
	if err != nil {
		return out, err
	}
	if len(claims) == 1 {
		out.State = "owned"
	} else if len(claims) > 1 {
		out.State = "competing claims"
	}
	for _, c := range claims {
		d := ClaimDetail{OwnershipClaim: c, People: []ClaimPerson{}}
		var repo string
		if err = v.q.QueryRowContext(ctx, `SELECT repo FROM ownership_facts WHERE id=? AND json_extract(payload,'$.matter')=? AND (NOT EXISTS(SELECT 1 FROM nodes WHERE id=?) OR repo=(SELECT repo FROM nodes WHERE id=?))`, c.ID, matter, matter, matter).Scan(&repo); err != nil {
			return out, err
		}
		d.Personal = v.canRelease(ctx, repo, c.ID) == nil
		if err = v.q.QueryRowContext(ctx, `SELECT label FROM location_reports WHERE repo=? AND location=?`, repo, c.Location.ID).Scan(&d.Label); err != nil {
			return out, err
		}
		rows, err := v.q.QueryContext(ctx, `SELECT service,account FROM ownership_attribution WHERE repo=? AND claim=? ORDER BY service`, repo, c.ID)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var p ClaimPerson
			if err = rows.Scan(&p.Service, &p.Account); err != nil {
				_ = rows.Close()
				return out, err
			}
			d.People = append(d.People, p)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return out, err
		}
		out.Claims = append(out.Claims, d)
	}
	rows, err := v.q.QueryContext(ctx, `SELECT f.id,f.payload,(SELECT json_group_array(json_object('service',a.service,'account',a.account)) FROM ownership_attribution a WHERE a.repo=f.repo AND a.claim=f.id) FROM ownership_facts f WHERE json_extract(f.payload,'$.matter')=? AND (NOT EXISTS(SELECT 1 FROM nodes WHERE id=?) OR f.repo=(SELECT repo FROM nodes WHERE id=?)) ORDER BY f.id`, matter, matter, matter)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var h OwnershipHistory
		var raw, people string
		if err = rows.Scan(&h.ID, &raw, &people); err != nil {
			_ = rows.Close()
			return out, err
		}
		if err = json.Unmarshal([]byte(raw), &h.OwnershipFact); err != nil {
			_ = rows.Close()
			return out, err
		}
		if err = json.Unmarshal([]byte(people), &h.People); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.History = append(out.History, h)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = v.q.QueryContext(ctx, `SELECT o.dispatch,o.claim FROM dispatch_ownership o JOIN dispatches d ON d.id=o.dispatch WHERE o.matter=? AND d.state='open' ORDER BY o.dispatch`, matter)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var w DispatchWarning
		if err = rows.Scan(&w.Dispatch, &w.Claim); err != nil {
			return out, err
		}
		if len(claims) != 1 || claims[0].ID != w.Claim {
			w.Warning = "ownership competing, released or superseded; existing dispatch continues without reclaiming"
			out.DispatchWarnings = append(out.DispatchWarnings, w)
		}
	}
	return out, rows.Err()
}

// AttentionClass is the read-time disposition of one attention report row.
// It is derived on every read from the row's State, its location, the caller's
// worktree, an optional liveness set and a caller-supplied clock. Nothing
// stores it.
type AttentionClass string

const (
	// AttentionHere is the caller's own worktree on this store's location.
	AttentionHere AttentionClass = "here"
	// AttentionActive points at a live (planned or in-progress) node.
	AttentionActive AttentionClass = "active"
	// AttentionAwaitingGates points at a Done node that is not sealed yet.
	AttentionAwaitingGates AttentionClass = "awaiting-gates"
	// AttentionEnded is a cleared cursor or a sealed, canceled or removed node.
	AttentionEnded AttentionClass = "ended"
	// AttentionUnresolved points at a node this store does not know in the Repo.
	AttentionUnresolved AttentionClass = "unresolved"
	// AttentionStale is a report older than AttentionStaleAfter.
	AttentionStale AttentionClass = "stale"
	// AttentionGone is a local worktree that git no longer has.
	AttentionGone AttentionClass = "gone"
)

// AttentionStaleAfter is the read-time age-out of a report. A newer report
// from the same worktree replaces the row and resets the age.
const AttentionStaleAfter = 7 * 24 * time.Hour

// PendingGate names one unsatisfied gate requirement of an awaiting-gates row.
type PendingGate struct {
	Gate         string           `json:"gate"`
	Scale        Scale            `json:"scale"`
	Node         string           `json:"node"`
	Locator      string           `json:"locator"`
	Relationship GateRelationship `json:"relationship"`
}

// ReportedAttentionDetail distinguishes ended targets and receipt from activity.
type ReportedAttentionDetail struct {
	AttentionReport
	State        string         `json:"state"`
	Matter       string         `json:"matter,omitempty"`
	ReceivedAt   string         `json:"received_at,omitempty"`
	People       []ClaimPerson  `json:"people"`
	ReportedAt   time.Time      `json:"reported_at"`
	AgeSeconds   *int64         `json:"age_seconds,omitempty"`
	Local        bool           `json:"local"`
	Here         bool           `json:"here"`
	Gone         bool           `json:"gone"`
	Class        AttentionClass `json:"class"`
	PendingGates []PendingGate  `json:"pending_gates,omitempty"`
}

// RepoCoordination aggregates ownership and plural, source-qualified reports.
type RepoCoordination struct {
	Matters           []MatterCoordination      `json:"matters"`
	ReportedAttention []ReportedAttentionDetail `json:"reported_attention"`
}

// CoordinationOptions carries the caller's context for attention classes.
// Every field is optional. Clone and Worktree identify the caller's current
// worktree (empty: no row is here). Now is the read clock (zero: no age and
// no stale class). Gone holds worktree IDs that git no longer has; only rows
// from this store's location consult it.
type CoordinationOptions struct {
	Clone    string
	Worktree string
	Now      time.Time
	Gone     map[string]bool
}

// ClassifyAttention returns the class of one row. It is pure. The first
// matching rule wins:
//
//  1. here: the caller's own worktree, whatever else is true.
//  2. ended: State cleared, sealed, canceled or removed.
//  3. unresolved: State unresolved, or any State this function does not know.
//  4. gone: a local row whose worktree git no longer has.
//  5. stale: ReportedAt is more than AttentionStaleAfter before now (never
//     when now is zero).
//  6. awaiting-gates: State awaiting-gates.
//  7. active: State reported.
//
// Ended and unresolved come before gone and stale because they do not depend
// on the clock or on git. Gone comes before stale because a deleted worktree
// is a fact and age is a heuristic; a gone row with an unfinished node is a
// warning, which stale would hide.
func ClassifyAttention(d ReportedAttentionDetail, now time.Time) AttentionClass {
	if d.Here {
		return AttentionHere
	}
	var base AttentionClass
	switch d.State {
	case "cleared", "sealed", "canceled", "removed":
		return AttentionEnded
	case "awaiting-gates":
		base = AttentionAwaitingGates
	case "reported":
		base = AttentionActive
	default:
		return AttentionUnresolved
	}
	if d.Local && d.Gone {
		return AttentionGone
	}
	if !now.IsZero() && now.Sub(d.ReportedAt) > AttentionStaleAfter {
		return AttentionStale
	}
	return base
}

// Coordination returns advisory Repo state without changing local cursors.
// It is CoordinationFor with no caller context: no row is here or gone, and
// no row has an age or is stale.
func (v View) Coordination(ctx context.Context, repo string) (RepoCoordination, error) {
	return v.CoordinationFor(ctx, repo, CoordinationOptions{})
}

// CoordinationFor returns advisory Repo state and classifies each attention
// row against the caller's worktree, liveness set and clock. It writes nothing.
func (v View) CoordinationFor(ctx context.Context, repo string, opts CoordinationOptions) (RepoCoordination, error) {
	out := RepoCoordination{Matters: []MatterCoordination{}, ReportedAttention: []ReportedAttentionDetail{}}
	if v.schemaVersion < 17 {
		return out, nil
	}
	rows, err := v.q.QueryContext(ctx, `SELECT DISTINCT json_extract(payload,'$.matter') FROM ownership_facts f WHERE repo=? AND (NOT EXISTS(SELECT 1 FROM nodes WHERE id=json_extract(f.payload,'$.matter')) OR f.repo=(SELECT repo FROM nodes WHERE id=json_extract(f.payload,'$.matter'))) ORDER BY 1`, repo)
	if err != nil {
		return out, err
	}
	var matters []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return out, err
		}
		matters = append(matters, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	for _, id := range matters {
		m, err := v.MatterCoordination(ctx, id)
		if err != nil {
			return out, err
		}
		out.Matters = append(out.Matters, m)
	}
	reports, err := v.ReportedAttention(ctx, repo)
	if err != nil {
		return out, err
	}
	loc, err := v.Location(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range reports {
		d := ReportedAttentionDetail{AttentionReport: r, State: "cleared", People: []ClaimPerson{}}
		d.Local = r.Location.ID == loc.ID
		d.Here = d.Local && opts.Clone != "" && opts.Worktree != "" && r.Clone == opts.Clone && r.Worktree == opts.Worktree
		d.Gone = d.Local && opts.Gone[r.Worktree]
		if d.ReportedAt, err = v.attentionReportedAt(ctx, repo, r); err != nil {
			return out, err
		}
		if !opts.Now.IsZero() {
			age := max(int64(opts.Now.Sub(d.ReportedAt)/time.Second), 0)
			d.AgeSeconds = &age
		}
		people, err := v.q.QueryContext(ctx, `SELECT a.service,a.account FROM ownership_attribution a JOIN events e ON e.subject=a.claim JOIN attention_reports r ON r.event=e.id AND r.repo=a.repo WHERE r.repo=? AND r.location=? AND r.clone=? AND r.worktree=? ORDER BY a.service`, repo, r.Location.ID, r.Clone, r.Worktree)
		if err != nil {
			return out, err
		}
		for people.Next() {
			var p ClaimPerson
			if err = people.Scan(&p.Service, &p.Account); err != nil {
				_ = people.Close()
				return out, err
			}
			d.People = append(d.People, p)
		}
		err = people.Err()
		_ = people.Close()
		if err != nil {
			return out, err
		}
		inbox, err := exchangeTableExists(ctx, v.q, "exchange_inbox")
		if err != nil {
			return out, err
		}
		if inbox {
			err = v.q.QueryRowContext(ctx, `SELECT COALESCE(json_extract(i.envelope,'$.received_at'),'') FROM attention_reports r JOIN experiment_actions a ON a.effect=r.event JOIN experiment_sources s ON s.id=a.source_group JOIN exchange_inbox i ON i.repo=r.repo AND json_extract(i.envelope,'$.group_id')=json_extract(s.source,'$.Actions[0].Event.ID') WHERE r.repo=? AND r.location=? AND r.clone=? AND r.worktree=? ORDER BY i.sequence LIMIT 1`, repo, r.Location.ID, r.Clone, r.Worktree).Scan(&d.ReceivedAt)
			if err != nil && err != sql.ErrNoRows {
				return out, err
			}
		}
		if r.Node != "" {
			n, err := v.Node(ctx, r.Node)
			if err != nil {
				var removed bool
				if err = v.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE id=? AND repo=? AND tombstone_event IS NOT NULL)`, r.Node, repo).Scan(&removed); err != nil {
					return out, err
				}
				d.State = "unresolved"
				if removed {
					d.State = "removed"
				}
			} else if n.Repo != repo {
				d.State = "unresolved"
			} else {
				d.Matter = n.Matter
				d.State = "reported"
				if n.Lifecycle == Canceled {
					d.State = "canceled"
				} else {
					c, err := v.NodeCompletion(ctx, n)
					if err != nil {
						return out, err
					}
					if c.Sealed {
						d.State = "sealed"
					} else if n.Lifecycle == Done {
						d.State = "awaiting-gates"
						for _, g := range c.Pending {
							d.PendingGates = append(d.PendingGates, PendingGate{Gate: g.Gate, Scale: g.Scale, Node: g.Subject.ID, Locator: g.Subject.Locator, Relationship: g.Relationship})
						}
					}
				}
			}
		}
		d.Class = ClassifyAttention(d, opts.Now)
		out.ReportedAttention = append(out.ReportedAttention, d)
	}
	return out, nil
}

// attentionReportedAt is when the row's report was made, not when this store
// received it. Every attention.reported event mints a fresh subject at write
// time, and integration copies the subject unchanged, so the subject's own
// timestamp is the original report time on every store. A local effect
// event's occurred_at is the integration time instead.
func (v View) attentionReportedAt(ctx context.Context, repo string, r AttentionReport) (time.Time, error) {
	var subject, occurred string
	if err := v.q.QueryRowContext(ctx, `SELECT e.subject,e.occurred_at FROM attention_reports a JOIN events e ON e.id=a.event WHERE a.repo=? AND a.location=? AND a.clone=? AND a.worktree=?`, repo, r.Location.ID, r.Clone, r.Worktree).Scan(&subject, &occurred); err != nil {
		return time.Time{}, err
	}
	if at, err := timeOfID(subject); err == nil {
		return at, nil
	}
	at, err := time.Parse(timestampLayout, occurred)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: attention report %s carries an unreadable timestamp %q: %w", subject, occurred, err)
	}
	return at.UTC(), nil
}

// Display names the person before location and disambiguates duplicate labels.
func (d ClaimDetail) Display() string {
	person := "unverified person"
	if d.Personal {
		person = "you"
	} else if len(d.People) > 0 {
		person = fmt.Sprintf("account %s at %s", d.People[0].Account, d.People[0].Service)
	}
	return fmt.Sprintf("%s · %s [%s] · claim %s", person, d.Label, d.Location.ID[:min(8, len(d.Location.ID))], d.ID)
}
