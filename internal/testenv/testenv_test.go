package testenv_test

import (
	"os"
	"testing"

	"github.com/procrastivity/wip/internal/testenv"
)

// TestSkipIfNoTCP runs the guard inside a nested subtest for each value of
// WIP_TEST_SKIP_TCP and checks whether that nested subtest skipped. Only "1"
// skips. The test sets the variable itself, so the result does not depend on
// the caller's shell. It must not call t.Parallel: t.Setenv panics in
// parallel tests.
func TestSkipIfNoTCP(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		unset    bool
		wantSkip bool
	}{
		{name: "one skips", value: "1", wantSkip: true},
		{name: "unset runs", unset: true, wantSkip: false},
		{name: "true runs", value: "true", wantSkip: false},
		{name: "zero runs", value: "0", wantSkip: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// t.Setenv restores the original value when this subtest ends,
			// also after os.Unsetenv removes it.
			t.Setenv(testenv.SkipTCPVar, tc.value)
			if tc.unset {
				if err := os.Unsetenv(testenv.SkipTCPVar); err != nil {
					t.Fatalf("unset %s: %v", testenv.SkipTCPVar, err)
				}
			}

			// t.Skip ends only the nested subtest, so this subtest can
			// inspect the result after t.Run returns.
			var guarded *testing.T
			ranPastGuard := false
			t.Run("guard", func(t *testing.T) {
				guarded = t
				testenv.SkipIfNoTCP(t)
				ranPastGuard = true
			})

			if got := guarded.Skipped(); got != tc.wantSkip {
				t.Errorf("guard subtest Skipped() = %v, want %v", got, tc.wantSkip)
			}
			if ranPastGuard == tc.wantSkip {
				t.Errorf("code after guard ran = %v, want %v", ranPastGuard, !tc.wantSkip)
			}
		})
	}
}
