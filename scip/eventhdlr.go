package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"fmt"
	"runtime"
	"strings"
)

// Eventhdlr is the interface used to define custom event handlers.
type Eventhdlr interface {
	// GetEventMask returns the global events the handler wants to catch.
	// The mask must be a subset of EventMaskGlobal, or EventMaskDisabled
	// when the handler only uses per-object catches. The value must be
	// stable: the binding reads it at include time and again at EVENTINIT,
	// and a later mask with bits outside EventMaskGlobal is rejected.
	GetEventMask() EventMask
	// Execute executes the event handler.
	Execute(model Model, eventhdlr EventhdlrPlugin, event Event)
}

// EventMask represents different states or actions within an optimization
// problem. Values can be combined with the | operator.
type EventMask uint64

// Event types (bitmask values).
const (
	EventMaskDisabled        EventMask = 0x000000000
	EventMaskVarAdded        EventMask = 0x000000001
	EventMaskVarDeleted      EventMask = 0x000000002
	EventMaskVarFixed        EventMask = 0x000000004
	EventMaskVarUnlocked     EventMask = 0x000000008
	EventMaskObjChanged      EventMask = 0x000000010
	EventMaskGlbChanged      EventMask = 0x000000020
	EventMaskGubChanged      EventMask = 0x000000040
	EventMaskLbTightened     EventMask = 0x000000080
	EventMaskLbRelaxed       EventMask = 0x000000100
	EventMaskUbTightened     EventMask = 0x000000200
	EventMaskUbRelaxed       EventMask = 0x000000400
	EventMaskGholeAdded      EventMask = 0x000000800
	EventMaskGholeRemoved    EventMask = 0x000001000
	EventMaskLholeAdded      EventMask = 0x000002000
	EventMaskLholeRemoved    EventMask = 0x000004000
	EventMaskImplAdded       EventMask = 0x000008000
	EventMaskTypeChanged     EventMask = 0x000010000
	EventMaskImplTypeChanged EventMask = 0x000020000
	EventMaskPresolveRound   EventMask = 0x000040000
	EventMaskNodeFocused     EventMask = 0x000080000
	EventMaskNodeFeasible    EventMask = 0x000100000
	EventMaskNodeInfeasible  EventMask = 0x000200000
	EventMaskNodeBranched    EventMask = 0x000400000
	EventMaskNodeDelete      EventMask = 0x000800000
	EventMaskDualBoundImpr   EventMask = 0x001000000
	EventMaskFirstLpSolved   EventMask = 0x002000000
	EventMaskLpSolved        EventMask = 0x004000000
	EventMaskPoorSolFound    EventMask = 0x008000000
	EventMaskBestSolFound    EventMask = 0x010000000
	EventMaskRowAddedSepa    EventMask = 0x020000000
	EventMaskRowDeletedSepa  EventMask = 0x040000000
	EventMaskRowAddedLp      EventMask = 0x080000000
	EventMaskRowDeletedLp    EventMask = 0x100000000
	EventMaskRowCoefChanged  EventMask = 0x200000000
	EventMaskRowConstChanged EventMask = 0x400000000
	EventMaskRowSideChanged  EventMask = 0x800000000
	EventMaskSync            EventMask = 0x1000000000

	// Combined event masks.
	EventMaskGbdChanged     EventMask = EventMaskGlbChanged | EventMaskGubChanged
	EventMaskLbChanged      EventMask = EventMaskLbTightened | EventMaskLbRelaxed
	EventMaskUbChanged      EventMask = EventMaskUbTightened | EventMaskUbRelaxed
	EventMaskBoundTightened EventMask = EventMaskLbTightened | EventMaskUbTightened
	EventMaskBoundRelaxed   EventMask = EventMaskLbRelaxed | EventMaskUbRelaxed
	EventMaskBoundChanged   EventMask = EventMaskLbChanged | EventMaskUbChanged
	EventMaskGholeChanged   EventMask = EventMaskGholeAdded | EventMaskGholeRemoved
	EventMaskLholeChanged   EventMask = EventMaskLholeAdded | EventMaskLholeRemoved
	EventMaskHoleChanged    EventMask = EventMaskGholeChanged | EventMaskLholeChanged
	EventMaskDomChanged     EventMask = EventMaskBoundChanged | EventMaskHoleChanged
	EventMaskVarChanged     EventMask = EventMaskVarFixed | EventMaskVarUnlocked | EventMaskObjChanged |
		EventMaskGbdChanged | EventMaskDomChanged | EventMaskImplAdded | EventMaskVarDeleted | EventMaskTypeChanged
	EventMaskVarEvent   EventMask = EventMaskVarAdded | EventMaskVarChanged | EventMaskTypeChanged
	EventMaskNodeSolved EventMask = EventMaskNodeFeasible | EventMaskNodeInfeasible | EventMaskNodeBranched
	EventMaskNodeEvent  EventMask = EventMaskNodeFocused | EventMaskNodeSolved
	EventMaskLpEvent    EventMask = EventMaskFirstLpSolved | EventMaskLpSolved
	EventMaskSolFound   EventMask = EventMaskPoorSolFound | EventMaskBestSolFound
	EventMaskSolEvent   EventMask = EventMaskSolFound
	EventMaskRowChanged EventMask = EventMaskRowCoefChanged | EventMaskRowConstChanged | EventMaskRowSideChanged
	EventMaskRowEvent   EventMask = EventMaskRowAddedSepa | EventMaskRowDeletedSepa |
		EventMaskRowAddedLp | EventMaskRowDeletedLp | EventMaskRowChanged

	// EventMaskGlobal is the set of bits SCIP 10 delivers through its global
	// event filter (SCIPcatchEvent / SCIPeventProcess). GetEventMask must be
	// a subset of this mask, or EventMaskDisabled. Users can write
	// m & EventMaskGlobal to drop per-object bits.
	//
	// VARDELETED is not in this set: SCIP issues it with a NULL global
	// filter and processes it on the variable's filter, and SCIPcatchEvent
	// rejects SCIP_EVENTTYPE_VARCHANGED, which includes VARDELETED. Catch
	// it with CatchVarEvent. Row added and deleted events (separation
	// storage and LP) are global; coefficient, constant and side changes
	// are per-row. No SCIP 10 event type is delivered both globally and
	// per object.
	EventMaskGlobal EventMask = EventMaskVarAdded | EventMaskPresolveRound |
		EventMaskNodeEvent | EventMaskNodeDelete | EventMaskDualBoundImpr |
		EventMaskLpEvent | EventMaskSolEvent | EventMaskSync |
		EventMaskRowAddedSepa | EventMaskRowDeletedSepa |
		EventMaskRowAddedLp | EventMaskRowDeletedLp
)

// Matches reports whether the event mask overlaps with the given mask.
func (m EventMask) Matches(mask EventMask) bool { return m&mask != 0 }

// eventMaskName is one named EventMask constant, used by String.
type eventMaskName struct {
	mask EventMask
	name string
}

// Combined names are listed largest-first so String prefers EventMaskNodeEvent
// over its component bits. Primitive bits follow in declaration order.
var eventMaskCombinedNames = []eventMaskName{
	{EventMaskGlobal, "EventMaskGlobal"},
	{EventMaskVarEvent, "EventMaskVarEvent"},
	{EventMaskRowEvent, "EventMaskRowEvent"},
	{EventMaskVarChanged, "EventMaskVarChanged"},
	{EventMaskDomChanged, "EventMaskDomChanged"},
	{EventMaskNodeEvent, "EventMaskNodeEvent"},
	{EventMaskHoleChanged, "EventMaskHoleChanged"},
	{EventMaskBoundChanged, "EventMaskBoundChanged"},
	{EventMaskNodeSolved, "EventMaskNodeSolved"},
	{EventMaskLpEvent, "EventMaskLpEvent"},
	{EventMaskSolEvent, "EventMaskSolEvent"},
	{EventMaskSolFound, "EventMaskSolFound"},
	{EventMaskRowChanged, "EventMaskRowChanged"},
	{EventMaskBoundTightened, "EventMaskBoundTightened"},
	{EventMaskBoundRelaxed, "EventMaskBoundRelaxed"},
	{EventMaskLbChanged, "EventMaskLbChanged"},
	{EventMaskUbChanged, "EventMaskUbChanged"},
	{EventMaskGbdChanged, "EventMaskGbdChanged"},
	{EventMaskGholeChanged, "EventMaskGholeChanged"},
	{EventMaskLholeChanged, "EventMaskLholeChanged"},
}

var eventMaskBitNames = []eventMaskName{
	{EventMaskVarAdded, "EventMaskVarAdded"},
	{EventMaskVarDeleted, "EventMaskVarDeleted"},
	{EventMaskVarFixed, "EventMaskVarFixed"},
	{EventMaskVarUnlocked, "EventMaskVarUnlocked"},
	{EventMaskObjChanged, "EventMaskObjChanged"},
	{EventMaskGlbChanged, "EventMaskGlbChanged"},
	{EventMaskGubChanged, "EventMaskGubChanged"},
	{EventMaskLbTightened, "EventMaskLbTightened"},
	{EventMaskLbRelaxed, "EventMaskLbRelaxed"},
	{EventMaskUbTightened, "EventMaskUbTightened"},
	{EventMaskUbRelaxed, "EventMaskUbRelaxed"},
	{EventMaskGholeAdded, "EventMaskGholeAdded"},
	{EventMaskGholeRemoved, "EventMaskGholeRemoved"},
	{EventMaskLholeAdded, "EventMaskLholeAdded"},
	{EventMaskLholeRemoved, "EventMaskLholeRemoved"},
	{EventMaskImplAdded, "EventMaskImplAdded"},
	{EventMaskTypeChanged, "EventMaskTypeChanged"},
	{EventMaskImplTypeChanged, "EventMaskImplTypeChanged"},
	{EventMaskPresolveRound, "EventMaskPresolveRound"},
	{EventMaskNodeFocused, "EventMaskNodeFocused"},
	{EventMaskNodeFeasible, "EventMaskNodeFeasible"},
	{EventMaskNodeInfeasible, "EventMaskNodeInfeasible"},
	{EventMaskNodeBranched, "EventMaskNodeBranched"},
	{EventMaskNodeDelete, "EventMaskNodeDelete"},
	{EventMaskDualBoundImpr, "EventMaskDualBoundImpr"},
	{EventMaskFirstLpSolved, "EventMaskFirstLpSolved"},
	{EventMaskLpSolved, "EventMaskLpSolved"},
	{EventMaskPoorSolFound, "EventMaskPoorSolFound"},
	{EventMaskBestSolFound, "EventMaskBestSolFound"},
	{EventMaskRowAddedSepa, "EventMaskRowAddedSepa"},
	{EventMaskRowDeletedSepa, "EventMaskRowDeletedSepa"},
	{EventMaskRowAddedLp, "EventMaskRowAddedLp"},
	{EventMaskRowDeletedLp, "EventMaskRowDeletedLp"},
	{EventMaskRowCoefChanged, "EventMaskRowCoefChanged"},
	{EventMaskRowConstChanged, "EventMaskRowConstChanged"},
	{EventMaskRowSideChanged, "EventMaskRowSideChanged"},
	{EventMaskSync, "EventMaskSync"},
}

// String names the set bits. Combined constants print as their own name
// when the mask equals that constant; otherwise String lists the matching
// combined names and remaining primitive bits, joined with " | ".
func (m EventMask) String() string {
	if m == EventMaskDisabled {
		return "EventMaskDisabled"
	}
	for _, c := range eventMaskCombinedNames {
		if m == c.mask {
			return c.name
		}
	}
	remaining := m
	var parts []string
	for _, c := range eventMaskCombinedNames {
		if c.mask != 0 && remaining&c.mask == c.mask {
			parts = append(parts, c.name)
			remaining &^= c.mask
		}
	}
	for _, b := range eventMaskBitNames {
		if remaining&b.mask != 0 {
			parts = append(parts, b.name)
			remaining &^= b.mask
		}
	}
	if remaining != 0 {
		parts = append(parts, fmt.Sprintf("EventMask(%#x)", uint64(remaining)))
	}
	return strings.Join(parts, " | ")
}

// strayGlobalEventBits returns the bits of mask that SCIP's global filter
// never delivers.
func strayGlobalEventBits(mask EventMask) EventMask {
	return mask &^ EventMaskGlobal
}

// nonGlobalEventMaskDetail names the stray bits for an *Error detail.
func nonGlobalEventMaskDetail(stray EventMask) string {
	return "non-global event bits " + stray.String()
}

// EventhdlrPlugin is a wrapper for the internal SCIP event handler.
type EventhdlrPlugin struct {
	raw  *C.SCIP_EVENTHDLR
	scip *Scip // keeps the owning instance alive and identifies it
}

// live panics with *Error unless the wrapper is usable; see handleErr.
func (h EventhdlrPlugin) live(op string) {
	mustLive(op, "EventhdlrPlugin", h.raw != nil, h.scip, genNone, true)
}

// Inner returns the internal raw pointer of the event handler.
func (h EventhdlrPlugin) Inner() *C.SCIP_EVENTHDLR { return h.raw }

// Name returns the name of the event handler.
func (h EventhdlrPlugin) Name() string {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	h.live("EventhdlrPlugin.Name")
	return goString(C.SCIPeventhdlrGetName(h.raw))
}

// Event is a wrapper for the internal SCIP event.
type Event struct {
	raw  *C.SCIP_EVENT
	scip *Scip
}

// Inner returns the internal raw pointer of the event.
func (e Event) Inner() *C.SCIP_EVENT { return e.raw }

// EventType returns the event type of the event.
func (e Event) EventType() EventMask { return EventMask(C.SCIPeventGetType(e.raw)) }

// eventMaskCatchVar is the set of bits SCIPcatchVarEvent accepts: SCIP's
// VARCHANGED, which is the binding's VarChanged plus ImplTypeChanged.
const eventMaskCatchVar = EventMaskVarChanged | EventMaskImplTypeChanged

// eventMaskCatchRow is the set of bits SCIPcatchRowEvent accepts: coefficient,
// constant and side changes. Row added/deleted events are global.
const eventMaskCatchRow = EventMaskRowChanged

// Var returns the associated variable for a variable event, if any.
func (e Event) Var() (Variable, bool) {
	if e.EventType().Matches(EventMaskVarEvent | EventMaskVarFixed | EventMaskVarDeleted |
		EventMaskDomChanged | EventMaskObjChanged | EventMaskTypeChanged | EventMaskImplAdded |
		EventMaskVarUnlocked | EventMaskImplTypeChanged) {
		varPtr := C.SCIPeventGetVar(e.raw)
		if varPtr == nil {
			return Variable{}, false
		}
		return e.scip.newVar(varPtr), true
	}
	return Variable{}, false
}

// Row returns the associated row for a row event, if any. The handle is
// callback-scoped, like other query rows: SCIP may free the row once it
// leaves the LP and the cut pool. Call Row.Capture to keep it longer.
func (e Event) Row() (Row, bool) {
	if e.EventType().Matches(EventMaskRowEvent) {
		rowPtr := C.SCIPeventGetRow(e.raw)
		if rowPtr == nil {
			return Row{}, false
		}
		return e.scip.newRow(rowPtr), true
	}
	return Row{}, false
}

// TryCatchVarEvent delivers events in mask for the transformed variable v to
// this handler. mask must contain only per-variable bits
// (EventMaskVarChanged, including EventMaskVarDeleted and
// EventMaskImplTypeChanged). The catch survives an internal SCIP restart
// during the same Solve call. The binding drops every outstanding variable
// catch when the solve finally exits.
func (h EventhdlrPlugin) TryCatchVarEvent(v Variable, mask EventMask) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := h.checkCatchReady("CatchVarEvent"); err != nil {
		return err
	}
	if err := h.checkVarArg("CatchVarEvent", v); err != nil {
		return err
	}
	if err := h.checkCatchMask("CatchVarEvent", mask, eventMaskCatchVar, "variable"); err != nil {
		return err
	}
	token := nextCatchToken()
	rc := C.SCIPcatchVarEvent(h.scip.raw, v.raw, C.SCIP_EVENTTYPE(mask), h.raw,
		C.scipgo_eventdataFromToken(C.uintptr_t(token)), nil)
	if err := h.wrapCatch("CatchVarEvent", rc, v.safeName()); err != nil {
		return err
	}
	rememberCatch(h.raw, h.scip.raw, catchEntry{kind: catchVar, varp: v.raw, mask: mask, token: token})
	return nil
}

// CatchVarEvent is TryCatchVarEvent; it panics on failure.
func (h EventhdlrPlugin) CatchVarEvent(v Variable, mask EventMask) {
	must(h.TryCatchVarEvent(v, mask))
}

// TryDropVarEvent stops delivering events in mask for v to this handler.
// mask must match a catch this handler still holds on v.
func (h EventhdlrPlugin) TryDropVarEvent(v Variable, mask EventMask) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := h.checkCatchReady("DropVarEvent"); err != nil {
		return err
	}
	if err := h.checkVarArg("DropVarEvent", v); err != nil {
		return err
	}
	if err := h.checkCatchMask("DropVarEvent", mask, eventMaskCatchVar, "variable"); err != nil {
		return err
	}
	entry, ok := findCatch(h.raw, catchVar, v.raw, nil, mask)
	if !ok {
		return h.catchErr("DropVarEvent", RetcodeInvalidData, "no matching variable catch")
	}
	rc := C.SCIPdropVarEvent(h.scip.raw, v.raw, C.SCIP_EVENTTYPE(mask), h.raw,
		C.scipgo_eventdataFromToken(C.uintptr_t(entry.token)), -1)
	if err := h.wrapCatch("DropVarEvent", rc, v.safeName()); err != nil {
		return err
	}
	forgetCatch(entry.token)
	return nil
}

// DropVarEvent is TryDropVarEvent; it panics on failure.
func (h EventhdlrPlugin) DropVarEvent(v Variable, mask EventMask) {
	must(h.TryDropVarEvent(v, mask))
}

// TryCatchRowEvent delivers events in mask for row r to this handler. mask
// must contain only per-row bits (EventMaskRowChanged). The binding drops
// every outstanding row catch when the solve exits, including at an
// internal restart before SCIP frees the LP rows, and forgets a catch
// whose row SCIP frees earlier.
func (h EventhdlrPlugin) TryCatchRowEvent(r Row, mask EventMask) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := h.checkCatchReady("CatchRowEvent"); err != nil {
		return err
	}
	if err := h.checkRowArg("CatchRowEvent", r); err != nil {
		return err
	}
	if err := h.checkCatchMask("CatchRowEvent", mask, eventMaskCatchRow, "row"); err != nil {
		return err
	}
	token := nextCatchToken()
	rc := C.SCIPcatchRowEvent(h.scip.raw, r.raw, C.SCIP_EVENTTYPE(mask), h.raw,
		C.scipgo_eventdataFromToken(C.uintptr_t(token)), nil)
	if err := h.wrapCatch("CatchRowEvent", rc, rowCatchDetail(r)); err != nil {
		return err
	}
	rememberCatch(h.raw, h.scip.raw, catchEntry{kind: catchRow, rowp: r.raw, mask: mask, token: token})
	return nil
}

// CatchRowEvent is TryCatchRowEvent; it panics on failure.
func (h EventhdlrPlugin) CatchRowEvent(r Row, mask EventMask) {
	must(h.TryCatchRowEvent(r, mask))
}

// TryDropRowEvent stops delivering events in mask for r to this handler.
// mask must match a catch this handler still holds on r.
func (h EventhdlrPlugin) TryDropRowEvent(r Row, mask EventMask) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := h.checkCatchReady("DropRowEvent"); err != nil {
		return err
	}
	if err := h.checkRowArg("DropRowEvent", r); err != nil {
		return err
	}
	if err := h.checkCatchMask("DropRowEvent", mask, eventMaskCatchRow, "row"); err != nil {
		return err
	}
	entry, ok := findCatch(h.raw, catchRow, nil, r.raw, mask)
	if !ok {
		return h.catchErr("DropRowEvent", RetcodeInvalidData, "no matching row catch")
	}
	rc := C.SCIPdropRowEvent(h.scip.raw, r.raw, C.SCIP_EVENTTYPE(mask), h.raw,
		C.scipgo_eventdataFromToken(C.uintptr_t(entry.token)), -1)
	if err := h.wrapCatch("DropRowEvent", rc, rowCatchDetail(r)); err != nil {
		return err
	}
	forgetCatch(entry.token)
	return nil
}

// DropRowEvent is TryDropRowEvent; it panics on failure.
func (h EventhdlrPlugin) DropRowEvent(r Row, mask EventMask) {
	must(h.TryDropRowEvent(r, mask))
}

func (h EventhdlrPlugin) checkCatchReady(op string) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if e := handleErr(op, "EventhdlrPlugin", h.raw != nil, h.scip, genNone, true, nil); e != nil {
		return e
	}
	// Native handlers store their own EVENTHDLRDATA and dereference it in
	// EVENTEXEC. Catch tokens are binding integers, so a catch on a handler
	// that FindEventhdlr returned for a SCIP plugin would crash on delivery.
	id := uintptr(C.scipgo_eventhdlrId(h.raw))
	item, _ := plugins.entry(id)
	if _, ok := item.(Eventhdlr); !ok || plugins.owner(id) != h.scip.raw {
		return h.catchErr(op, RetcodeInvalidData, "native event handler; catch events only on a Go handler")
	}
	if st := h.scip.stage(); !stagesCatchEvent.has(st) {
		return h.catchErr(op, RetcodeInvalidCall, "not permitted in this stage")
	}
	return nil
}

func (h EventhdlrPlugin) checkVarArg(op string, v Variable) error {
	if e := handleErr(op, "Variable", v.raw != nil, v.scip, v.gen, v.orig, h.scip); e != nil {
		return e
	}
	if v.orig {
		return h.catchErr(op, RetcodeInvalidData, "original variable; use the transformed handle")
	}
	return nil
}

func (h EventhdlrPlugin) checkRowArg(op string, r Row) error {
	if e := handleErr(op, "Row", r.raw != nil, r.scip, r.gen, false, h.scip); e != nil {
		return e
	}
	if err := r.deadRowErr(op); err != nil {
		return err
	}
	return nil
}

func (h EventhdlrPlugin) checkCatchMask(op string, mask, allowed EventMask, kind string) error {
	if mask&allowed == 0 {
		return h.catchErr(op, RetcodeInvalidData, fmt.Sprintf("mask %#x has no %s-event bits", uint64(mask), kind))
	}
	if stray := mask &^ allowed; stray != 0 {
		return h.catchErr(op, RetcodeInvalidData, fmt.Sprintf("stray event bits %#x", uint64(stray)))
	}
	return nil
}

func (h EventhdlrPlugin) catchErr(op string, rc Retcode, detail string) error {
	defer runtime.KeepAlive(h.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	stage := StageFree
	if h.scip != nil {
		stage = h.scip.stage()
	}
	return &Error{Op: op, Stage: stage, Retcode: rc, Detail: detail}
}

func (h EventhdlrPlugin) wrapCatch(op string, rc C.SCIP_RETCODE, detail string) error {
	err := retcodeError(rc)
	if err == nil {
		return nil
	}
	return h.catchErr(op, err.(Retcode), detail)
}

func rowCatchDetail(r Row) string {
	if e := handleErr("Row.Name", "Row", r.raw != nil, r.scip, r.gen, false, nil); e != nil {
		return "<" + e.Detail + ">"
	}
	if err := r.deadRowErr("Row.Name"); err != nil {
		return "<released Row>"
	}
	return r.Name()
}
