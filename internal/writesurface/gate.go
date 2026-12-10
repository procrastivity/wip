package writesurface

// Stage gates-and-dependencies, step-01/step-02: gate declaration
// (`gate.declared`, config that is nonetheless evented since store v13 —
// evented-config's step-02), normal gate close (`gate.closed`), and
// emergency dismissal (`gate.dismissed`).
//
// Gate-order monotonicity (D12) is a `doctor` check owned by `guards`,
// called here at declare time as an add-time precondition — the mirror of
// how `depend add` calls `schema`'s cycle check (guards.md step-03: "two
// callers, one function… ownership reversed"). `guards`'s own audit calls
// the same `guards.Violations` over every declared binding.

import (
	"context"
	"fmt"
	"strings"

	"github.com/procrastivity/wip/internal/guards"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/wiperr"
)

// DeclareGate declares a gate binding at a scale, as project configuration
// (D4): statically knowable, never runtime-conditional. Since store v13 the
// declaration itself is a `gate.declared` event through Commit, same as any
// other gate action.
func DeclareGate(ctx context.Context, s *store.Store, repo, gate string, scale store.Scale) error {
	switch scale {
	case store.ScaleMatter, store.ScaleStage, store.ScaleStep:
	default:
		return wiperr.New("validation.invalid-scale", fmt.Sprintf("%q is not matter, stage or step", scale))
	}
	if gate == "" {
		return wiperr.New("validation.missing-gate-name", "a gate declaration needs a name")
	}

	declared, err := s.GateDeclarations(ctx, repo)
	if err != nil {
		return err
	}
	for _, existing := range declared {
		if existing.Gate == gate && existing.Scale != scale {
			return wiperr.New("refusal.gate-scale-change", fmt.Sprintf(
				"%s already binds to %s scale; declare a new gate name instead of changing it to %s",
				gate, existing.Scale, scale))
		}
	}
	if other, violates := guards.WouldViolate(declared, gate, scale); violates {
		return wiperr.New("refusal.gate-order-violation",
			guards.ViolationMessage(store.GateDeclaration{Gate: gate, Scale: scale}, other))
	}

	return s.DeclareGate(ctx, repo, gate, scale)
}

// RepairGateExemption restores one prospective exemption that a declaration
// made before schema v8 could not snapshot. It is RepairGateExemptions over a
// one-gate set, kept so single-gate callers read as they always have.
func RepairGateExemption(ctx context.Context, s *store.Store, repo, gate, locator string) (store.Node, error) {
	return RepairGateExemptions(ctx, s, repo, []string{gate}, locator)
}

// RepairGateExemptions restores the prospective exemptions that a declaration
// made before schema v8 could not snapshot, for a set of gates on one node. It
// accepts only a Done node at every gate's bound scale whose other own and
// enclosing gates are already satisfied. The gates in the set do not count as
// prerequisites of each other: two gates that each missed their exemption
// would otherwise each block the other's repair. The repair is all or
// nothing — a refusal appends no event — and it is configuration, never a
// false gate close: since store v13 it is one `gate.exemption-repaired` event
// per gate, in one command, rather than a direct table write.
func RepairGateExemptions(ctx context.Context, s *store.Store, repo string, gates []string, locator string) (store.Node, error) {
	gates = uniqueGateNames(gates)
	if len(gates) == 0 {
		return store.Node{}, wiperr.New("validation.missing-gate-name", "a gate repair needs at least one gate name")
	}
	n, err := ResolveNode(ctx, s.View, repo, locator)
	if err != nil {
		return store.Node{}, err
	}
	if n.Repo != repo {
		return store.Node{}, wiperr.New("validation.unknown-locator", fmt.Sprintf("no node %s in this repo", locator))
	}

	declared, err := s.GateDeclarations(ctx, repo)
	if err != nil {
		return store.Node{}, err
	}
	bound := make(map[string]store.Scale, len(declared))
	for _, d := range declared {
		if _, seen := bound[d.Gate]; !seen {
			bound[d.Gate] = d.Scale
		}
	}
	for _, gate := range gates {
		scale, ok := bound[gate]
		if !ok {
			return store.Node{}, wiperr.New("validation.gate-not-declared", fmt.Sprintf("%q is not a gate this repo declares", gate))
		}
		if n.Kind != scale {
			return store.Node{}, wiperr.New("refusal.gate-repair-scale", fmt.Sprintf(
				"%s binds to %s scale and cannot exempt %s %s", gate, scale, n.Kind, locator))
		}
	}
	if n.Lifecycle != store.Done {
		return store.Node{}, wiperr.New("refusal.gate-repair-lifecycle", fmt.Sprintf(
			"%s is %s; only Done nodes can receive a repaired gate exemption", locator, n.Lifecycle))
	}

	inSet := make(map[string]bool, len(gates))
	pending := make([]string, 0, len(gates))
	for _, gate := range gates {
		inSet[gate] = true
		exempt, err := s.GateExempt(ctx, repo, n.ID, gate)
		if err != nil {
			return store.Node{}, err
		}
		if exempt {
			continue
		}
		satisfied, err := s.GateSatisfied(ctx, repo, n.ID, gate)
		if err != nil {
			return store.Node{}, err
		}
		if satisfied {
			return store.Node{}, wiperr.New("refusal.gate-already-satisfied",
				fmt.Sprintf("%s is already satisfied on %s", gate, locator))
		}
		pending = append(pending, gate)
	}
	if len(pending) == 0 {
		return n, nil
	}

	// A requirement for a gate in the set is skipped even when that gate is
	// already exempt: its own requirement is then exempt (or closed), never
	// open, so skipping it changes nothing.
	requirements, err := s.EffectiveGateRequirements(ctx, n)
	if err != nil {
		return store.Node{}, err
	}
	for _, requirement := range requirements {
		if requirement.Subject.ID == n.ID && inSet[requirement.Gate] {
			continue
		}
		if requirement.State == store.GateRequirementOpen {
			return store.Node{}, wiperr.New("refusal.gate-repair-prerequisite", fmt.Sprintf(
				"%s was not sealed before %s became operative: %s is open on %s",
				locator, strings.Join(pending, ", "), requirement.Gate, requirement.Subject.Locator))
		}
	}

	if err := s.RepairGateExemptions(ctx, repo, n.ID, pending); err != nil {
		return store.Node{}, err
	}
	return n, nil
}

// uniqueGateNames drops repeated gate names and keeps each name at its first
// position, so a repeated name is one requested gate, not two events.
func uniqueGateNames(gates []string) []string {
	out := make([]string, 0, len(gates))
	seen := make(map[string]bool, len(gates))
	for _, gate := range gates {
		if seen[gate] {
			continue
		}
		seen[gate] = true
		out = append(out, gate)
	}
	return out
}

// CloseGate closes a declared gate against a node. The recorded scale is
// always the subject's own kind (D62) — never a second opinion from the
// caller — and closing a gate the subject's Repo never declared is refused.
func CloseGate(ctx context.Context, s *store.Store, actor store.Actor, repo, gate, locator string) (store.Node, error) {
	result, err := closeGateEnv(ctx, s, actor, store.Env{Repo: repo}, gate, locator)
	return result.Node, err
}

// CloseGateWithEnv is CloseGate with the caller's full Env, so a final Matter
// gate can seal and sweep with correct event dimensions.
func CloseGateWithEnv(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator string) (store.Node, error) {
	result, err := CloseGateWithEnvResult(ctx, s, actor, env, gate, locator)
	return result.Node, err
}

// CloseGateWithEnvResult is CloseGateWithEnv with an atomic indication that
// this gate close crossed a Matter's seal boundary.
func CloseGateWithEnvResult(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator string) (SealTransition, error) {
	return closeGateEnv(ctx, s, actor, env, gate, locator)
}

// DismissGate dismisses a declared gate against a Done node for an explicit
// emergency reason. Unlike a normal close, dismissal is only available after
// the subject's work is Done, and the reason is retained in the event log.
func DismissGate(ctx context.Context, s *store.Store, actor store.Actor, repo, gate, locator, reason string) (store.Node, error) {
	result, err := dismissGateEnv(ctx, s, actor, store.Env{Repo: repo}, gate, locator, reason)
	return result.Node, err
}

// DismissGateWithEnv is DismissGate with the caller's full Env, so a final
// Matter dismissal can seal and sweep with correct event dimensions.
func DismissGateWithEnv(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator, reason string) (store.Node, error) {
	result, err := DismissGateWithEnvResult(ctx, s, actor, env, gate, locator, reason)
	return result.Node, err
}

// DismissGateWithEnvResult is DismissGateWithEnv with an atomic indication
// that this dismissal crossed a Matter's seal boundary.
func DismissGateWithEnvResult(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator, reason string) (SealTransition, error) {
	return dismissGateEnv(ctx, s, actor, env, gate, locator, reason)
}

func dismissGateEnv(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator, reason string) (SealTransition, error) {
	repo := env.Repo
	if strings.TrimSpace(reason) == "" {
		return SealTransition{}, wiperr.New("validation.missing-reason", "dismissing a gate needs a reason")
	}

	n, err := ResolveNode(ctx, s.View, repo, locator)
	if err != nil {
		return SealTransition{}, err
	}
	if n.Repo != repo {
		return SealTransition{}, wiperr.New("validation.unknown-locator", fmt.Sprintf("no node %s in this repo", locator))
	}
	declared, err := s.GateDeclarations(ctx, repo)
	if err != nil {
		return SealTransition{}, err
	}
	var bound store.Scale
	for _, d := range declared {
		if d.Gate == gate {
			bound = d.Scale
			break
		}
	}
	if bound == "" {
		return SealTransition{}, wiperr.New("validation.gate-not-declared", fmt.Sprintf("%q is not a gate this repo declares", gate))
	}
	if n.Kind != bound {
		return SealTransition{}, wiperr.New("refusal.gate-scale", fmt.Sprintf(
			"%s binds to %s scale and cannot dismiss on %s %s", gate, bound, n.Kind, locator))
	}
	if n.Lifecycle != store.Done {
		return SealTransition{}, wiperr.New("refusal.gate-dismissal-lifecycle", fmt.Sprintf(
			"%s is %s; only Done nodes can receive a gate dismissal", locator, n.Lifecycle))
	}
	satisfied, err := s.GateSatisfied(ctx, repo, n.ID, gate)
	if err != nil {
		return SealTransition{}, err
	}
	if satisfied {
		return SealTransition{}, wiperr.New("refusal.gate-already-satisfied",
			fmt.Sprintf("%s is already satisfied on %s", gate, locator))
	}

	// A human may make an explicit emergency dismissal. An agent may do so
	// only as the owning role; Store.Commit separately verifies that the role
	// claim has an open spawned instance in this request's current context.
	// This deliberately does not change closeGateEnv's normal-close ownership
	// rules.
	if actor != store.ActorHuman {
		if owner, owned := store.GateOwner(gate); !owned || actor != owner.Actor() {
			return SealTransition{}, wiperr.New("refusal.gate-owner",
				fmt.Sprintf("%s can only be dismissed by its owning role; a role or system actor cannot dismiss it", gate))
		}
	}

	req := store.Request{Actor: actor, Env: env}
	becameSealed := false
	if _, err := s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		level, err := tx.EffectiveTrackerPushLevel(ctx, repo)
		if err != nil {
			return nil, err
		}
		fresh, err := tx.Node(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		if fresh.Repo != repo {
			return nil, wiperr.New("validation.unknown-locator", fmt.Sprintf("no node %s in this repo", locator))
		}
		if fresh.Lifecycle != store.Done {
			return nil, wiperr.New("refusal.gate-dismissal-lifecycle", fmt.Sprintf(
				"%s is %s; only Done nodes can receive a gate dismissal", locator, fresh.Lifecycle))
		}
		freshDeclarations, err := tx.GateDeclarations(ctx, repo)
		if err != nil {
			return nil, err
		}
		var freshBound store.Scale
		for _, declaration := range freshDeclarations {
			if declaration.Gate == gate {
				freshBound = declaration.Scale
				break
			}
		}
		if freshBound == "" {
			return nil, wiperr.New("validation.gate-not-declared", fmt.Sprintf("%q is not a gate this repo declares", gate))
		}
		if fresh.Kind != freshBound {
			return nil, wiperr.New("refusal.gate-scale", fmt.Sprintf(
				"%s binds to %s scale and cannot dismiss on %s %s", gate, freshBound, fresh.Kind, locator))
		}
		satisfied, err := tx.GateSatisfied(ctx, repo, fresh.ID, gate)
		if err != nil {
			return nil, err
		}
		if satisfied {
			return nil, wiperr.New("refusal.gate-already-satisfied",
				fmt.Sprintf("%s is already satisfied on %s", gate, locator))
		}
		drafts := []store.Draft{{
			Type:    store.TypeGateDismissed,
			Subject: fresh.ID,
			Payload: store.GateDismissed{Gate: gate, Scale: fresh.Kind, Reason: reason, TrackerPushLevel: level},
		}}
		if fresh.Kind == store.ScaleMatter {
			before, err := tx.NodeCompletion(ctx, fresh)
			if err != nil {
				return nil, err
			}
			willBeSealed, err := tx.NodeCompletionWithOverlay(ctx, fresh, store.CompletionOverlay{
				ClosingNode: fresh.ID,
				ClosingGate: gate,
			})
			if err != nil {
				return nil, err
			}
			becameSealed = !before.Sealed && willBeSealed.Sealed
			if !becameSealed {
				return drafts, nil
			}
			if sweep, found, err := sealSweepDraft(ctx, tx, fresh.ID); err != nil {
				return nil, err
			} else if found {
				sweep.Cause = 0
				drafts = append(drafts, sweep)
			}
		}
		return drafts, nil
	}); err != nil {
		return SealTransition{}, err
	}
	fresh, err := s.Node(ctx, n.ID)
	if err != nil {
		return SealTransition{}, err
	}
	return SealTransition{Node: fresh, BecameSealed: becameSealed}, nil
}

func closeGateEnv(ctx context.Context, s *store.Store, actor store.Actor, env store.Env, gate, locator string) (SealTransition, error) {
	repo := env.Repo
	n, err := ResolveNode(ctx, s.View, repo, locator)
	if err != nil {
		return SealTransition{}, err
	}
	declared, err := s.GateDeclarations(ctx, repo)
	if err != nil {
		return SealTransition{}, err
	}
	var bound store.Scale
	for _, d := range declared {
		if d.Gate == gate {
			bound = d.Scale
			break
		}
	}
	if bound == "" {
		return SealTransition{}, wiperr.New("validation.gate-not-declared", fmt.Sprintf("%q is not a gate this repo declares", gate))
	}
	if n.Kind != bound {
		return SealTransition{}, wiperr.New("refusal.gate-scale", fmt.Sprintf(
			"%s binds to %s scale and cannot close on %s %s", gate, bound, n.Kind, locator))
	}
	satisfied, err := s.GateSatisfied(ctx, repo, n.ID, gate)
	if err != nil {
		return SealTransition{}, err
	}
	if satisfied {
		return SealTransition{}, wiperr.New("refusal.gate-already-satisfied",
			fmt.Sprintf("%s is already satisfied on %s", gate, locator))
	}

	// Gate config drives role activation (D14), and ownership is the other
	// side of the same list: a role-owned gate closes only under its owning
	// role's actor — which the write path in turn verifies against an open
	// spawn — and a human-owned gate closes only under the human. This is
	// what turns MODEL §2.3's "closed by" column from discipline into
	// structure.
	if owner, owned := store.GateOwner(gate); owned {
		if actor != owner.Actor() {
			return SealTransition{}, wiperr.New("refusal.gate-owner",
				fmt.Sprintf("%s is closed by its owning role %s (D14); spawn it and run under --as-role %s", gate, owner, owner))
		}
	} else if actor != store.ActorHuman {
		return SealTransition{}, wiperr.New("refusal.gate-owner",
			fmt.Sprintf("%s is human-owned; a role or system actor cannot close it", gate))
	}

	req := store.Request{Actor: actor, Env: env}
	becameSealed := false
	if _, err := s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		level, err := tx.EffectiveTrackerPushLevel(ctx, repo)
		if err != nil {
			return nil, err
		}
		fresh, err := tx.Node(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		freshDeclarations, err := tx.GateDeclarations(ctx, repo)
		if err != nil {
			return nil, err
		}
		var freshBound store.Scale
		for _, declaration := range freshDeclarations {
			if declaration.Gate == gate {
				freshBound = declaration.Scale
				break
			}
		}
		if freshBound == "" {
			return nil, wiperr.New("validation.gate-not-declared", fmt.Sprintf("%q is not a gate this repo declares", gate))
		}
		if fresh.Kind != freshBound {
			return nil, wiperr.New("refusal.gate-scale", fmt.Sprintf(
				"%s binds to %s scale and cannot close on %s %s", gate, freshBound, fresh.Kind, locator))
		}
		drafts := []store.Draft{{
			Type:    store.TypeGateClosed,
			Subject: fresh.ID,
			Payload: store.GateClosed{Gate: gate, Scale: fresh.Kind, TrackerPushLevel: level},
		}}
		if fresh.Kind == store.ScaleMatter {
			before, err := tx.NodeCompletion(ctx, fresh)
			if err != nil {
				return nil, err
			}
			willBeSealed, err := tx.NodeCompletionWithOverlay(ctx, fresh, store.CompletionOverlay{
				ClosingNode: fresh.ID,
				ClosingGate: gate,
			})
			if err != nil {
				return nil, err
			}
			becameSealed = !before.Sealed && willBeSealed.Sealed
			if !becameSealed {
				return drafts, nil
			}
			if sweep, found, err := sealSweepDraft(ctx, tx, fresh.ID); err != nil {
				return nil, err
			} else if found {
				sweep.Cause = 0
				drafts = append(drafts, sweep)
			}
		}
		return drafts, nil
	}); err != nil {
		return SealTransition{}, err
	}
	fresh, err := s.Node(ctx, n.ID)
	if err != nil {
		return SealTransition{}, err
	}
	return SealTransition{Node: fresh, BecameSealed: becameSealed}, nil
}
