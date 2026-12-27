package scip

/*
#include "helpers.h"
#include <scip/config.h>

static int scipgo_headersDefineThreadSafe(void) {
#ifdef SCIP_THREADSAFE
	return 1;
#else
	return 0;
#endif
}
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

// threadSafeFromHeaders reports whether the SCIP headers used at build time
// define SCIP_THREADSAFE. Tests compare it with ThreadSafe so a
// THREADSAFE=OFF build is a valid result rather than a failure.
func threadSafeFromHeaders() bool {
	return C.scipgo_headersDefineThreadSafe() != 0
}
