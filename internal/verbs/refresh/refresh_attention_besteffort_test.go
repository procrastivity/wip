package refresh

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/render"
	"github.com/procrastivity/wip/internal/store"
)

func TestRefreshAttentionFailureIsBestEffort(t *testing.T) {
	s, _, cur := setup(t)
	old := reportAttentionStep
	reportAttentionStep = func(context.Context, *store.Store, render.Current, store.Actor, outcome) (outcome, error) {
		return outcome{}, errors.New("boom")
	}
	t.Cleanup(func() { reportAttentionStep = old })

	out, err := run(ctx, s, cur, store.ActorHuman, nil, render.NoPrecondition)
	if err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
	if out.AttentionError != "boom" {
		t.Fatalf("AttentionError = %q, want boom", out.AttentionError)
	}
	for _, jsonOut := range []bool{false, true} {
		var stdout, stderr bytes.Buffer
		if err := finish(&iostreams.Streams{Out: &stdout, Err: &stderr}, jsonOut, false, out); err != nil {
			t.Fatalf("finish: %v", err)
		}
		if got := stderr.String(); got != "warning: attention not reported: boom\n" {
			t.Fatalf("stderr = %q", got)
		}
		want := "rendered"
		if jsonOut {
			want = `"attentionError":"boom"`
		}
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("stdout (json=%v) = %q, want it to contain %q", jsonOut, stdout.String(), want)
		}
	}
}
