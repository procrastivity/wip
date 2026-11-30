package writesurface

// Matter-owned tracker-reference membership. The provider-neutral relation is
// additive; unbind removes one member and rebind atomically replaces one.

import (
	"context"
	"fmt"
	"slices"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/wiperr"
)

// Bind adds one reference to a Matter's active set.
func Bind(ctx context.Context, s *store.Store, actor store.Actor, repo, locator, ref string) (store.Node, error) {
	n, err := ResolveMatter(ctx, s.View, repo, locator)
	if err != nil {
		return store.Node{}, err
	}

	req := store.Request{Actor: actor, Env: store.Env{Repo: repo}}
	if _, err := s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		if err := requireReference(ctx, tx.View, n.ID, locator, ref, false); err != nil {
			return nil, err
		}
		level, err := tx.EffectiveTrackerPushLevel(ctx, repo)
		if err != nil {
			return nil, err
		}
		return []store.Draft{{
			Type:    store.TypeReferenceAdded,
			Subject: n.ID,
			Payload: store.ReferenceAdded{Ref: ref, TrackerPushLevel: level},
		}}, nil
	}); err != nil {
		return store.Node{}, err
	}
	return s.Node(ctx, n.ID)
}

// Unbind removes one reference from a Matter's active set.
func Unbind(ctx context.Context, s *store.Store, actor store.Actor, repo, locator, ref string) (store.Node, error) {
	n, err := ResolveMatter(ctx, s.View, repo, locator)
	if err != nil {
		return store.Node{}, err
	}
	req := store.Request{Actor: actor, Env: store.Env{Repo: repo}}
	if _, err := s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		if err := requireReference(ctx, tx.View, n.ID, locator, ref, true); err != nil {
			return nil, err
		}
		level, err := tx.EffectiveTrackerPushLevel(ctx, repo)
		if err != nil {
			return nil, err
		}
		return []store.Draft{{Type: store.TypeReferenceRemoved, Subject: n.ID, Payload: store.ReferenceRemoved{Ref: ref, TrackerPushLevel: level}}}, nil
	}); err != nil {
		return store.Node{}, err
	}
	return s.Node(ctx, n.ID)
}

// Rebind atomically replaces one reference in a Matter's active set.
func Rebind(ctx context.Context, s *store.Store, actor store.Actor, repo, locator, from, to string) (store.Node, error) {
	n, err := ResolveMatter(ctx, s.View, repo, locator)
	if err != nil {
		return store.Node{}, err
	}
	req := store.Request{Actor: actor, Env: store.Env{Repo: repo}}
	if _, err := s.Commit(ctx, req, func(ctx context.Context, tx *store.Tx) ([]store.Draft, error) {
		if from == to {
			return nil, wiperr.New("validation.rebind-same-reference",
				fmt.Sprintf("cannot rebind tracker reference %s to itself", from))
		}
		if err := requireReference(ctx, tx.View, n.ID, locator, from, true); err != nil {
			return nil, err
		}
		if err := requireReference(ctx, tx.View, n.ID, locator, to, false); err != nil {
			return nil, err
		}
		level, err := tx.EffectiveTrackerPushLevel(ctx, repo)
		if err != nil {
			return nil, err
		}
		return []store.Draft{{Type: store.TypeReferenceRebound, Subject: n.ID, Payload: store.ReferenceRebound{From: from, To: to, TrackerPushLevel: level}}}, nil
	}); err != nil {
		return store.Node{}, err
	}
	return s.Node(ctx, n.ID)
}

// requireReference is the shared precondition of bind, unbind and rebind. It
// runs inside the commit's transaction, so the active set it reads is the set
// the projection will check; it turns "touched 0 projection rows" into a
// validation error that names the Matter and the reference. active says
// whether ref must already be in the Matter's active set (unbind, rebind's
// source) or must not be (bind, rebind's destination).
func requireReference(ctx context.Context, v store.View, matterID, locator, ref string, active bool) error {
	if ref == "" {
		return wiperr.New("validation.missing-reference", "a tracker reference must be non-empty")
	}
	refs, err := v.TrackerReferences(ctx, matterID)
	if err != nil {
		return err
	}
	bound := slices.Contains(refs, ref)
	switch {
	case active && !bound:
		return wiperr.New("validation.reference-not-bound",
			fmt.Sprintf("tracker reference %s is not bound to Matter %s", ref, locator))
	case !active && bound:
		return wiperr.New("validation.reference-already-bound",
			fmt.Sprintf("tracker reference %s is already bound to Matter %s", ref, locator))
	}
	return nil
}
