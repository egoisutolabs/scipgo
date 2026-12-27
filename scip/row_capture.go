package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// userCapture is one row the Go side asked to keep alive past callback
// scope. n is the number of outstanding Capture calls; copyInc is the
// sub-SCIP incarnation the capture was taken in (0 for the main instance).
type userCapture struct {
	scip    *C.SCIP
	n       int
	copyInc uint64
	inc     uint64
}

// userCaptures tracks explicit Row.Capture holds, keyed by the row pointer
// and valued by the owning instance. Uncaptured rows are never entered, so
// PR #26's post-add release and callback-scoped query handles stay as they
// are until Capture is called.
var userCaptures = struct {
	sync.Mutex
	rows map[*C.SCIP_ROW]userCapture
}{rows: make(map[*C.SCIP_ROW]userCapture)}

// rowLife is the per-instance epoch used to tombstone a row the binding
// itself freed by dropping the last capture. Query handles carry the epoch
// at minting; a later row at the same address is minted after the epoch
// moved on and stays alive.
type rowLife struct {
	epoch atomic.Uint64
	mu    sync.Mutex
	tomb  map[*C.SCIP_ROW]uint64
}

var deadCapturedRows sync.Map // map[*C.SCIP]*rowLife

func rowLifeOf(raw *C.SCIP) *rowLife {
	if raw == nil {
		return nil
	}
	if v, ok := deadCapturedRows.Load(raw); ok {
		return v.(*rowLife)
	}
	st := &rowLife{tomb: make(map[*C.SCIP_ROW]uint64)}
	actual, _ := deadCapturedRows.LoadOrStore(raw, st)
	return actual.(*rowLife)
}

func rowEpochLoad(raw *C.SCIP) uint64 {
	if raw == nil {
		return 0
	}
	if v, ok := deadCapturedRows.Load(raw); ok {
		return v.(*rowLife).epoch.Load()
	}
	return 0
}

// poisonCapturedRow records that the binding's release dropped the last
// capture of the row at p on owner, so every handle minted before that
// moment is dead even if SCIP reuses the address.
func poisonCapturedRow(owner *C.SCIP, p *C.SCIP_ROW) {
	if owner == nil || p == nil {
		return
	}
	st := rowLifeOf(owner)
	st.mu.Lock()
	st.tomb[p] = st.epoch.Add(1)
	st.mu.Unlock()
}

func capturedRowDeadErr(r Row, op string) error {
	if r.raw == nil || r.scip == nil {
		return nil
	}
	v, ok := deadCapturedRows.Load(r.scip.raw)
	if !ok {
		return nil
	}
	st := v.(*rowLife)
	st.mu.Lock()
	tomb := st.tomb[r.raw]
	st.mu.Unlock()
	if tomb > r.epoch {
		return Model{scip: r.scip}.invalid(op, RetcodeInvalidCall, "row was released")
	}
	return nil
}

func purgeCapturedRowTombs(owner *C.SCIP) {
	if owner == nil {
		return
	}
	v, ok := deadCapturedRows.Load(owner)
	if !ok {
		return
	}
	st := v.(*rowLife)
	st.mu.Lock()
	st.tomb = make(map[*C.SCIP_ROW]uint64)
	st.mu.Unlock()
}

func dropRowLifeState(owner *C.SCIP) {
	if owner != nil {
		deadCapturedRows.Delete(owner)
	}
}

func capturedRowCount(owner *C.SCIP) int {
	userCaptures.Lock()
	defer userCaptures.Unlock()
	n := 0
	for _, cap := range userCaptures.rows {
		if cap.scip == owner {
			n++
		}
	}
	return n
}

func rowNUses(row *C.SCIP_ROW) int {
	if row == nil {
		return 0
	}
	return int(C.scipgo_rowGetNUses(row))
}

func releaseOneRow(raw *C.SCIP, row *C.SCIP_ROW) error {
	r := row
	return retcodeError(C.SCIPreleaseRow(raw, &r))
}

// discardUserCapturesOfOwner drops capture records without calling SCIP —
// for a dead copy whose rows must never be released through a later
// instance at the same address.
func discardUserCapturesOfOwner(raw *C.SCIP) {
	userCaptures.Lock()
	for row, cap := range userCaptures.rows {
		if cap.scip == raw {
			delete(userCaptures.rows, row)
		}
	}
	userCaptures.Unlock()
}

// releaseUserCapturesOfOwnerInc drops every explicit Capture hold of one
// instance incarnation. Called before FreeTransform / free / copy teardown
// so SCIP never sees a leaked row reference.
func releaseUserCapturesOfOwnerInc(raw *C.SCIP, curInc uint64) error {
	userCaptures.Lock()
	type pending struct {
		row *C.SCIP_ROW
		cap userCapture
	}
	var todo []pending
	for row, cap := range userCaptures.rows {
		if cap.scip != raw {
			continue
		}
		if cap.copyInc != curInc {
			continue
		}
		todo = append(todo, pending{row: row, cap: cap})
		delete(userCaptures.rows, row)
	}
	userCaptures.Unlock()

	var firstErr error
	var failed []pending
	for _, item := range todo {
		for i := 0; i < item.cap.n; i++ {
			uses := rowNUses(item.row)
			if err := releaseOneRow(raw, item.row); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				item.cap.n -= i
				failed = append(failed, item)
				break
			}
			if uses <= 1 {
				poisonCapturedRow(raw, item.row)
				if item.cap.inc != 0 {
					poisonRow(item.row, raw, item.cap.inc)
				}
				break
			}
		}
	}
	if len(failed) > 0 {
		userCaptures.Lock()
		for _, item := range failed {
			userCaptures.rows[item.row] = item.cap
		}
		userCaptures.Unlock()
	}
	discardStaleUserCaptures(raw, curInc)
	return firstErr
}

func discardStaleUserCaptures(raw *C.SCIP, curInc uint64) {
	userCaptures.Lock()
	for row, cap := range userCaptures.rows {
		if cap.scip == raw && cap.copyInc != curInc {
			delete(userCaptures.rows, row)
		}
	}
	userCaptures.Unlock()
}

// TryCapture takes one extra SCIP capture on the row so the handle stays
// valid after the callback that obtained it returns. Each successful
// Capture must be paired with a Release; Capture is a refcount, not an
// idempotent flag. Uncaptured rows keep the existing callback-scoped
// lifetime. The capture is also dropped by FreeTransform, Model.Free, or
// the death of a sub-SCIP copy.
func (r Row) TryCapture() error {
	defer runtime.KeepAlive(r.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	m := Model{scip: r.scip}
	if err := m.checkHandle("Row.Capture", "Row", r.raw != nil, r.scip, r.gen, false); err != nil {
		return err
	}
	if err := r.deadRowErr("Row.Capture"); err != nil {
		return err
	}
	if err := m.call("Row.Capture", C.SCIPcaptureRow(r.scip.raw, r.raw)); err != nil {
		return err
	}
	cInc := copyIncarnation(r.scip.raw)
	userCaptures.Lock()
	cap, ok := userCaptures.rows[r.raw]
	if ok && cap.scip == r.scip.raw {
		cap.n++
		userCaptures.rows[r.raw] = cap
	} else {
		userCaptures.rows[r.raw] = userCapture{scip: r.scip.raw, n: 1, copyInc: cInc, inc: r.inc}
	}
	userCaptures.Unlock()
	return nil
}

// Capture takes one extra SCIP capture on the row; see TryCapture. It
// panics on failure.
func (r Row) Capture() { must(r.TryCapture()) }

// releaseUserCapture drops one explicit Capture hold. It reports whether
// this row had a user capture on the owning instance.
func releaseUserCapture(r Row) (bool, error) {
	userCaptures.Lock()
	cap, ok := userCaptures.rows[r.raw]
	if !ok || cap.scip != r.scip.raw || cap.n <= 0 {
		userCaptures.Unlock()
		return false, nil
	}
	userCaptures.Unlock()

	uses := rowNUses(r.raw)
	if err := releaseOneRow(r.scip.raw, r.raw); err != nil {
		return true, Model{scip: r.scip}.wrap("Row.Release", err, "")
	}

	userCaptures.Lock()
	cap, ok = userCaptures.rows[r.raw]
	if ok && cap.scip == r.scip.raw && cap.n > 0 {
		cap.n--
		if cap.n == 0 {
			delete(userCaptures.rows, r.raw)
		} else {
			userCaptures.rows[r.raw] = cap
		}
	}
	userCaptures.Unlock()

	if uses <= 1 {
		poisonCapturedRow(r.scip.raw, r.raw)
		if r.inc != 0 {
			poisonRow(r.raw, r.scip.raw, r.inc)
		}
	}
	return true, nil
}
