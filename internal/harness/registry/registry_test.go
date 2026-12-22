package registry_test

import (
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/harness/amp"
	"github.com/procrastivity/wip/internal/harness/claudecode"
	"github.com/procrastivity/wip/internal/harness/codex"
	"github.com/procrastivity/wip/internal/harness/devin"
	"github.com/procrastivity/wip/internal/harness/opencode"
	"github.com/procrastivity/wip/internal/harness/pi"
	"github.com/procrastivity/wip/internal/harness/registry"
	"github.com/procrastivity/wip/internal/manifest"
)

func TestGenerate_DispatchEngagementLifecycle(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := manifest.Manifest{Tool: manifest.Tool{Name: "wip"}, SchemaVersion: manifest.SchemaVersion}
	for _, h := range registry.All {
		t.Run(h.Name, func(t *testing.T) {
			files, err := h.Generate(m)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			skill := strings.Join(strings.Fields(string(files["SKILL.md"])), " ")
			for _, want := range []string{
				"Before the first authorized mutation, run `wip plumbing refresh` then `wip plumbing status`",
				"Inspection through nonmutating commands does not require a Dispatch or refresh",
				"An isolated finding request does not authorize starting, selecting, or finishing work",
				"wip plumbing toolsmith asset agent-tracker-setup-guidance.md",
				"Refresh can reuse an open Dispatch",
				"report the inherited Dispatch instead of silently reusing it",
				"Before handing off to another agent or harness, stopping for a human decision, or ending a mutating engagement",
				"run `wip plumbing dispatch close` as the last Wip mutation",
				"Closing the Dispatch ends the engagement; it does not finish the Matter",
				"Close removes its scratch directory",
				"A later mutating engagement starts with refresh again",
			} {
				if !strings.Contains(skill, want) {
					t.Errorf("SKILL.md missing lifecycle guidance %q", want)
				}
			}
			for _, unwanted := range []string{
				"Start each engagement with", "A session's first look at the work is",
				"The working cadence within any shape is the same",
				"Configuring a tracker takes six commands", "WIP_GITLAB_TOKEN", "LINEAR_API_KEY",
			} {
				if strings.Contains(skill, unwanted) {
					t.Errorf("SKILL.md contains superseded or setup-only guidance %q", unwanted)
				}
			}
		})
	}
}

func TestAll_OrderAndCompleteness(t *testing.T) {
	want := []string{claudecode.Name, amp.Name, codex.Name, devin.Name, pi.Name, opencode.Name}
	if len(registry.All) != len(want) {
		t.Fatalf("len(All) = %d, want %d", len(registry.All), len(want))
	}
	for i, name := range want {
		if registry.All[i].Name != name {
			t.Errorf("All[%d].Name = %q, want %q", i, registry.All[i].Name, name)
		}
	}
}

func TestNames_MatchesAll(t *testing.T) {
	if len(registry.Names) != len(registry.All) {
		t.Fatalf("len(Names) = %d, len(All) = %d", len(registry.Names), len(registry.All))
	}
	for i, h := range registry.All {
		if registry.Names[i] != h.Name {
			t.Errorf("Names[%d] = %q, want %q (All[%d].Name)", i, registry.Names[i], h.Name, i)
		}
	}
}

func TestLookup_FindsEachRegisteredHarness(t *testing.T) {
	for _, name := range registry.Names {
		h, ok := registry.Lookup(name)
		if !ok {
			t.Errorf("Lookup(%q) ok = false, want true", name)
			continue
		}
		if h.Name != name {
			t.Errorf("Lookup(%q).Name = %q, want %q", name, h.Name, name)
		}
	}
}

func TestLookup_MissesUnknownName(t *testing.T) {
	if h, ok := registry.Lookup("no-such-harness"); ok {
		t.Errorf("Lookup(unknown) = %+v, ok = true, want ok = false", h)
	}
}

func TestAll_NoNilFunctionFields(t *testing.T) {
	for _, h := range registry.All {
		if h.InstallDir == nil {
			t.Errorf("%s: InstallDir is nil", h.Name)
		}
		if h.Generate == nil {
			t.Errorf("%s: Generate is nil", h.Name)
		}
		if h.Available == nil {
			t.Errorf("%s: Available is nil", h.Name)
		}
	}
}
