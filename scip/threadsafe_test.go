package scip

import "testing"

func TestThreadSafe(t *testing.T) {
	want := threadSafeFromHeaders()
	if got := ThreadSafe(); got != want {
		t.Fatalf("ThreadSafe() = %v, want %v from SCIP_THREADSAFE in <scip/config.h>", got, want)
	}
}
