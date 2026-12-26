package scip

/*
#include "helpers.h"
*/
import "C"

import "sync"

// catchKind distinguishes a per-variable catch from a per-row catch.
type catchKind int

const (
	catchVar catchKind = iota
	catchRow
)

// catchEntry is one outstanding SCIPcatchVarEvent / SCIPcatchRowEvent. token
// is stored as the SCIP_EVENTDATA* so EVENTDELETE can forget the entry after
// SCIP frees the object.
type catchEntry struct {
	kind  catchKind
	varp  *C.SCIP_VAR
	rowp  *C.SCIP_ROW
	mask  EventMask
	token uintptr
}

// catchSet holds every outstanding catch of one event-handler incarnation.
type catchSet struct {
	scip    *C.SCIP
	entries []catchEntry
}

// eventCatches tracks per-handler catches so EXITSOL can drop them and
// EVENTDELETE can forget objects SCIP freed first. Concurrent workers each
// have their own handler pointer, but they share this map.
var eventCatches = struct {
	sync.Mutex
	next  uintptr
	byTok map[uintptr]*C.SCIP_EVENTHDLR
	byHdl map[*C.SCIP_EVENTHDLR]*catchSet
}{byTok: make(map[uintptr]*C.SCIP_EVENTHDLR), byHdl: make(map[*C.SCIP_EVENTHDLR]*catchSet)}

func nextCatchToken() uintptr {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	eventCatches.next++
	return eventCatches.next
}

func rememberCatch(hdlr *C.SCIP_EVENTHDLR, scip *C.SCIP, entry catchEntry) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		set = &catchSet{scip: scip}
		eventCatches.byHdl[hdlr] = set
	}
	set.entries = append(set.entries, entry)
	eventCatches.byTok[entry.token] = hdlr
}

func findCatch(hdlr *C.SCIP_EVENTHDLR, kind catchKind, varp *C.SCIP_VAR, rowp *C.SCIP_ROW, mask EventMask) (catchEntry, bool) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		return catchEntry{}, false
	}
	for _, e := range set.entries {
		if e.kind == kind && e.mask == mask && e.varp == varp && e.rowp == rowp {
			return e, true
		}
	}
	return catchEntry{}, false
}

func forgetCatch(token uintptr) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	forgetCatchLocked(token)
}

func forgetCatchLocked(token uintptr) {
	hdlr, ok := eventCatches.byTok[token]
	if !ok {
		return
	}
	delete(eventCatches.byTok, token)
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		return
	}
	kept := set.entries[:0]
	for _, e := range set.entries {
		if e.token != token {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		delete(eventCatches.byHdl, hdlr)
		return
	}
	set.entries = kept
}

// snapshotCatches copies the outstanding entries of hdlr so the caller can
// drop them without holding the table lock across C.
func snapshotCatches(hdlr *C.SCIP_EVENTHDLR) []catchEntry {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		return nil
	}
	out := make([]catchEntry, len(set.entries))
	copy(out, set.entries)
	return out
}

// clearHandlerCatches forgets every catch of hdlr without calling SCIP.
func clearHandlerCatches(hdlr *C.SCIP_EVENTHDLR) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		return
	}
	for _, e := range set.entries {
		delete(eventCatches.byTok, e.token)
	}
	delete(eventCatches.byHdl, hdlr)
}

// clearCatchesOf forgets every catch belonging to scip without calling SCIP.
// Used when a sub-SCIP copy is torn down and its objects are already gone.
func clearCatchesOf(scip *C.SCIP) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	for hdlr, set := range eventCatches.byHdl {
		if set.scip != scip {
			continue
		}
		for _, e := range set.entries {
			delete(eventCatches.byTok, e.token)
		}
		delete(eventCatches.byHdl, hdlr)
	}
}

// dropHandlerCatches drops every outstanding catch of hdlr through SCIP and
// clears the table. Called from EVENTEXITSOL while the objects are still
// valid: plugin EXITSOL runs before SCIPlpReset and SCIPcutpoolClear.
func dropHandlerCatches(scip *C.SCIP, hdlr *C.SCIP_EVENTHDLR) C.SCIP_RETCODE {
	for _, e := range snapshotCatches(hdlr) {
		data := C.scipgo_eventdataFromToken(C.uintptr_t(e.token))
		var rc C.SCIP_RETCODE
		switch e.kind {
		case catchVar:
			rc = C.SCIPdropVarEvent(scip, e.varp, C.SCIP_EVENTTYPE(e.mask), hdlr, data, -1)
		case catchRow:
			rc = C.SCIPdropRowEvent(scip, e.rowp, C.SCIP_EVENTTYPE(e.mask), hdlr, data, -1)
		}
		if rc != C.SCIP_OKAY {
			return rc
		}
		forgetCatch(e.token)
	}
	clearHandlerCatches(hdlr)
	return C.SCIP_OKAY
}
