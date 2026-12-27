package scip

import "testing"

func TestThreadSafe(t *testing.T) {
	// The official Debian package and Homebrew's package are both built
	// with THREADSAFE=ON, which is SCIP's default.
	if !ThreadSafe() {
		t.Fatal("ThreadSafe() = false, want true with the official SCIP packages")
	}
}
