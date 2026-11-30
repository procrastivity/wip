// Package testenv holds helpers that tests share across packages.
//
// Some workstation intrusion-detection tools flag tests that open or dial
// loopback TCP ports, and then block real localhost traffic for a period.
// A developer on such a workstation sets WIP_TEST_SKIP_TCP=1 to skip those
// tests. CI does not set the variable, so CI still runs every test.
package testenv

import (
	"os"
	"testing"
)

// SkipTCPVar names the environment variable that disables tests which open
// or connect to loopback TCP ports. Some workstation intrusion-detection
// tools flag those connections and then block real localhost traffic.
const SkipTCPVar = "WIP_TEST_SKIP_TCP"

// SkipIfNoTCP skips the test when SkipTCPVar is exactly "1". Any other value,
// or no value, lets the test run. Call it before the test listens on or dials
// a TCP port. When a shared fixture opens the listener, call it once in the
// fixture rather than in each caller.
func SkipIfNoTCP(t testing.TB) {
	t.Helper()
	if os.Getenv(SkipTCPVar) == "1" {
		t.Skip("loopback TCP disabled by " + SkipTCPVar + "=1")
	}
}
