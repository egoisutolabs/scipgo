package scip

/*
#include "helpers.h"
*/
import "C"

// ThreadSafe reports whether the SCIP this program was built against can
// solve several models at the same time.
//
// It reflects the SCIP headers used at build time: true when those headers
// define SCIP_THREADSAFE (a build with THREADSAFE=ON, SCIP's default). The
// runtime library and the headers must come from the same SCIP package;
// running against a different library can disagree with this result.
//
// The binding only reports this and adds no locking of its own. A program
// that needs exclusive access on a non-thread-safe build can take turns
// itself. See docs/lifecycle.md.
func ThreadSafe() bool {
	return C.scipgo_threadSafe() != 0
}
