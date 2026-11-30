package writesurface

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/exitcode"
	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/wiperr"
)

// A reference operation that the projection would reject as "touched 0
// projection rows" must instead refuse up front with a structured validation
// error that names the reference and the Matter, and append no event.
func TestReferenceMembershipPrechecks(t *testing.T) {
	f := newBatchFixture(t, "precheck")
	ctx := context.Background()
	for _, ref := range []string{"R-bound", "R-other"} {
		if _, err := Bind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", ref); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name string
		run  func() error
		code string
		says []string
	}{
		{
			name: "bind an already-bound reference",
			run: func() error {
				_, err := Bind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "R-bound")
				return err
			},
			code: "validation.reference-already-bound",
			says: []string{"R-bound", "already bound", "precheck"},
		},
		{
			name: "bind an empty reference",
			run: func() error {
				_, err := Bind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "")
				return err
			},
			code: "validation.missing-reference",
		},
		{
			name: "unbind a reference that is not bound",
			run: func() error {
				_, err := Unbind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "R-missing")
				return err
			},
			code: "validation.reference-not-bound",
			says: []string{"R-missing", "not bound", "precheck"},
		},
		{
			name: "rebind from a reference that is not bound",
			run: func() error {
				_, err := Rebind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "R-missing", "R-new")
				return err
			},
			code: "validation.reference-not-bound",
			says: []string{"R-missing"},
		},
		{
			name: "rebind onto a reference that is already bound",
			run: func() error {
				_, err := Rebind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "R-bound", "R-other")
				return err
			},
			code: "validation.reference-already-bound",
			says: []string{"R-other"},
		},
		{
			name: "rebind a reference to itself",
			run: func() error {
				_, err := Rebind(ctx, f.s, store.ActorHuman, f.env.Repo, "precheck", "R-bound", "R-bound")
				return err
			},
			code: "validation.rebind-same-reference",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before, _ := f.s.Events(ctx)
			err := tc.run()
			after, _ := f.s.Events(ctx)
			var structured *wiperr.Error
			if !errors.As(err, &structured) {
				t.Fatalf("want a structured error, got %v", err)
			}
			if structured.Code != tc.code {
				t.Fatalf("code = %q, want %q (%v)", structured.Code, tc.code, err)
			}
			if exitcode.FromError(structured) != exitcode.UserFail {
				t.Fatalf("exit = %d, want %d", exitcode.FromError(structured), exitcode.UserFail)
			}
			for _, want := range tc.says {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("message %q does not mention %q", err.Error(), want)
				}
			}
			if len(after) != len(before) {
				t.Fatalf("refusal appended %d events", len(after)-len(before))
			}
		})
	}

	refs, err := f.s.TrackerReferences(ctx, f.matter)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(refs, ",") != "R-bound,R-other" {
		t.Fatalf("active set changed by refusals: %v", refs)
	}
}

// Unbind then bind of the same reference still reactivates the row: the
// precheck reads the active set, not the row's existence.
func TestRebindAfterUnbindStillReactivates(t *testing.T) {
	f := newBatchFixture(t, "reactivate")
	ctx := context.Background()
	for _, step := range []func() error{
		func() error { _, err := Bind(ctx, f.s, store.ActorHuman, f.env.Repo, "reactivate", "R-1"); return err },
		func() error {
			_, err := Unbind(ctx, f.s, store.ActorHuman, f.env.Repo, "reactivate", "R-1")
			return err
		},
		func() error { _, err := Bind(ctx, f.s, store.ActorHuman, f.env.Repo, "reactivate", "R-1"); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	refs, err := f.s.TrackerReferences(ctx, f.matter)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0] != "R-1" {
		t.Fatalf("active set = %v, want [R-1]", refs)
	}
}
