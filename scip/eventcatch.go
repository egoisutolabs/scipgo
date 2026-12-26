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

// catchKey identifies a catch by the arguments Drop* receives.
type catchKey struct {
	kind catchKind
	varp *C.SCIP_VAR
	rowp *C.SCIP_ROW
	mask EventMask
}

func (e catchEntry) key() catchKey {
	return catchKey{kind: e.kind, varp: e.varp, rowp: e.rowp, mask: e.mask}
}

// catchSet holds every outstanding catch of one event-handler incarnation.
// byToken makes EVENTDELETE and EXITSOL forget a catch in constant time;
// byKey lists the tokens of one (object, mask) so Drop* can find a match
// without scanning the handler's other catches.
type catchSet struct {
	scip    *C.SCIP
	byToken map[uintptr]catchEntry
	byKey   map[catchKey][]uintptr
}

func newCatchSet(scip *C.SCIP) *catchSet {
	return &catchSet{
		scip:    scip,
		byToken: make(map[uintptr]catchEntry),
		byKey:   make(map[catchKey][]uintptr),
	}
}

// eventCatches tracks per-handler catches so EXITSOL can drop them and
// EVENTDELETE can forget objects SCIP freed first. Concurrent workers each
// have their own handler pointer, but they share this map. Variable catches
// survive an internal restart: SCIP keeps transformed variables and their
// event filters across freeSolve(scip, TRUE).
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
		set = newCatchSet(scip)
		eventCatches.byHdl[hdlr] = set
	}
	set.byToken[entry.token] = entry
	k := entry.key()
	set.byKey[k] = append(set.byKey[k], entry.token)
	eventCatches.byTok[entry.token] = hdlr
}

func findCatch(hdlr *C.SCIP_EVENTHDLR, kind catchKind, varp *C.SCIP_VAR, rowp *C.SCIP_ROW, mask EventMask) (catchEntry, bool) {
	eventCatches.Lock()
	defer eventCatches.Unlock()
	set := eventCatches.byHdl[hdlr]
	if set == nil {
		return catchEntry{}, false
	}
	toks := set.byKey[catchKey{kind: kind, varp: varp, rowp: rowp, mask: mask}]
	if len(toks) == 0 {
		return catchEntry{}, false
	}
	entry, ok := set.byToken[toks[0]]
	return entry, ok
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
	entry, ok := set.byToken[token]
	if !ok {
		return
	}
	delete(set.byToken, token)
	k := entry.key()
	toks := set.byKey[k]
	kept := toks[:0]
	for _, t := range toks {
		if t != token {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(set.byKey, k)
	} else {
		set.byKey[k] = kept
	}
	if len(set.byToken) == 0 {
		delete(eventCatches.byHdl, hdlr)
	}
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
	out := make([]catchEntry, 0, len(set.byToken))
	for _, e := range set.byToken {
		out = append(out, e)
	}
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
	for token := range set.byToken {
		delete(eventCatches.byTok, token)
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
		for token := range set.byToken {
			delete(eventCatches.byTok, token)
		}
		delete(eventCatches.byHdl, hdlr)
	}
}

// dropHandlerCatches drops outstanding catches of hdlr through SCIP.
// Called from EVENTEXITSOL while the objects are still valid: plugin
// EXITSOL runs before SCIPlpReset and SCIPcutpoolClear.
//
// rowsOnly is set for an internal restart. SCIP 10's restart loop calls
// freeSolve(scip, TRUE), which runs EXITSOL and then resets the LP and
// cutpool, freeing rows. Transformed variables and their event filters
// survive that restart, so variable catches stay installed and the
// documented !caught subscription pattern keeps receiving events.
func dropHandlerCatches(scip *C.SCIP, hdlr *C.SCIP_EVENTHDLR, rowsOnly bool) C.SCIP_RETCODE {
	for _, e := range snapshotCatches(hdlr) {
		if rowsOnly && e.kind != catchRow {
			continue
		}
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
	if !rowsOnly {
		clearHandlerCatches(hdlr)
	}
	return C.SCIP_OKAY
}
