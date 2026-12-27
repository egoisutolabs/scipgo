package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"sync"
)

// pluginRegistry keeps Go plugin implementations alive and addressable from
// C callback trampolines. Plugin implementations cannot be stored in C memory
// (cgo pointer rules), so each plugin gets a numeric id which is stored in the
// SCIP plugin data pointer instead.
type pluginRegistry struct {
	mu    sync.Mutex
	next  uintptr
	items map[uintptr]pluginEntry
}

// pluginEntry records which SCIP instance a plugin was included into, so a
// copy made into a sub-SCIP can be traced back to it. The callback Model is
// built from scip on each lookup rather than stored here: a cached Model
// would hold the strong instance and keep a dropped model reachable through
// this immortal registry, so the leak-reporting finalizer would never run.
// Entries are never shared between instances — every include, original or
// copy, registers its own.
type pluginEntry struct {
	item any
	scip *C.SCIP
}

var plugins = &pluginRegistry{items: make(map[uintptr]pluginEntry)}

// put registers a plugin and returns its id. C stores the id in the SCIP
// plugin-data pointer slot; on the Go side it must stay a uintptr, since the
// GC rejects a small integer found in a pointer-typed value.
func (r *pluginRegistry) put(item any, scip *C.SCIP) uintptr {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	r.items[r.next] = pluginEntry{item: item, scip: scip}
	return r.next
}

// entry returns the plugin object and the Model its callbacks receive, in one
// lookup. A missing id yields a nil item and the zero Model; callers treat
// that like pluginAs does.
func (r *pluginRegistry) entry(id uintptr) (any, Model) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.items[id]
	if e.scip == nil {
		return e.item, Model{}
	}
	return e.item, Model{scip: callbackScip(e.scip)}
}

func (r *pluginRegistry) get(id uintptr) any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.items[id].item
}

func (r *pluginRegistry) owner(id uintptr) *C.SCIP {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.items[id].scip
}

// Copyable is implemented by plugins that may be copied into the sub-SCIPs
// SCIP creates for LNS heuristics and for SolveConcurrent workers. Copy
// returns the plugin to include in the copy: the receiver itself if it holds
// no per-instance state, or a fresh object. Plugins without Copy never run
// inside sub-SCIPs; for a Conshdlr that also marks every sub-SCIP copy as
// invalid, which disables SCIP's sub-MIP heuristics.
//
// A copy running in a SolveConcurrent worker is called from that worker's
// thread, concurrently with the other copies.
type Copyable interface {
	Copy() any
}

func isCopyable(plugin any) bool {
	_, ok := plugin.(Copyable)
	return ok
}

// copyParents maps a sub-SCIP that received a plugin copy to the Go-owned
// instance the original plugin belongs to, so panics and datastore lookups
// from inside the copy resolve to the instance the user holds.
// copyEntry records a sub-SCIP copy: the Go-owned root it belongs to and an
// incarnation number, unique per registration, so a wrapper minted in one
// copy is not revived by a later copy that SCIP creates at the same address.
// marker names an inert event handler installed in the native instance. It
// is not copied, so stale Go metadata cannot make a fresh native instance
// look like another plugin of the old one, even under the same root.
type copyEntry struct {
	root   *C.SCIP
	parent *C.SCIP // immediate source of this copy; root is the Go-owned origin
	inc    uint64
	marker string
}

var copyParents = struct {
	sync.Mutex
	m    map[*C.SCIP]copyEntry
	next uint64
}{m: make(map[*C.SCIP]copyEntry)}

func rootScip(scip *C.SCIP) *C.SCIP {
	copyParents.Lock()
	defer copyParents.Unlock()
	if e, ok := copyParents.m[scip]; ok {
		return e.root
	}
	return scip
}

// copyHops returns how many copy steps separate ancestor from scip.
// ancestor may be the Go-owned root or an intermediate copy. ok is false
// when ancestor is not on scip's copy chain.
func copyHops(ancestor, scip *C.SCIP) (int, bool) {
	if ancestor == nil || scip == nil {
		return 0, false
	}
	if ancestor == scip {
		return 0, true
	}
	copyParents.Lock()
	defer copyParents.Unlock()
	hops := 0
	cur := scip
	for hops < 64 {
		e, ok := copyParents.m[cur]
		if !ok {
			return 0, false
		}
		next := e.parent
		if next == nil {
			next = e.root
		}
		hops++
		if next == ancestor {
			return hops, true
		}
		if next == cur {
			return 0, false
		}
		cur = next
	}
	return 0, false
}

func hasCopyMarker(target *C.SCIP, marker string) bool {
	if marker == "" {
		return false
	}
	name := cString(marker)
	defer freeCString(name)
	return C.SCIPfindEventhdlr(target, name) != nil
}

func setCopyParent(target, source *C.SCIP) error {
	root := rootScip(source)
	copyParents.Lock()
	e, known := copyParents.m[target]
	copyParents.Unlock()
	if known && hasCopyMarker(target, e.marker) {
		if e.root != root {
			return RetcodeInvalidData // a live copy cannot change its owning root
		}
		return nil // another plugin of the same live native copy
	}
	// SCIPincludeEventhdlrBasic does not enforce this itself in every build;
	// adding a plugin after initialization would break the later free path.
	if stage := C.SCIPgetStage(target); stage != C.SCIP_STAGE_INIT && stage != C.SCIP_STAGE_PROBLEM {
		return RetcodeInvalidCall
	}

	// Reserve a unique marker name, but do not hold the global registry lock
	// while entering SCIP. Operations on one native instance are confined to
	// its solver thread; independent copies may register in parallel.
	copyParents.Lock()
	copyParents.next++
	inc := copyParents.next
	copyParents.Unlock()
	marker := fmt.Sprintf("scipgo_copy_identity_%d", inc)
	name := cString(marker)
	rc := C.scipgo_includeCopyMarker(target, name)
	freeCString(name)
	if err := retcodeError(rc); err != nil {
		return err
	}

	// A missing marker means this address no longer identifies the old copy.
	// Its row pointers must not reach SCIPreleaseRow through the new instance.
	discardRowsOfOwner(target)
	purgeDeadRows(target)
	purgeCapturedRowTombs(target)
	dropRowLifeState(target)
	purgeDeadNodes(target)
	dropNodeState(target)
	forgetVarCopyNames(target)
	copyParents.Lock()
	copyParents.m[target] = copyEntry{root: root, parent: source, inc: inc, marker: marker}
	copyParents.Unlock()
	return nil
}

// copyIncarnation returns the incarnation of the live sub-SCIP copy at scip,
// or 0 if there is none.
func copyIncarnation(scip *C.SCIP) uint64 {
	copyParents.Lock()
	defer copyParents.Unlock()
	return copyParents.m[scip].inc
}

func forgetCopy(scip *C.SCIP) {
	forgetVarCopyNames(scip)
	copyParents.Lock()
	defer copyParents.Unlock()
	delete(copyParents.m, scip)
}

// copyDies forgets a sub-SCIP that is being freed by SCIP and releases the
// rows its callback models created, while the copy still exists. Only the
// plugin free callbacks call it; newScip must not, because a stale address
// from a copy that missed its callbacks carries dangling rows, which must
// be discarded, not released through the fresh instance.
func copyDies(scip *C.SCIP) {
	// Outstanding per-object catches refer to this instance's variables and
	// rows; forget them without C calls now that the copy is going away.
	clearCatchesOf(scip)
	// The copy's incarnation must be read before forgetCopy drops it: the
	// copy's own rows carry that number, and after the drop it reads 0 and
	// would be mistaken for the main instance's.
	curInc := copyIncarnation(scip)
	// Drop the cached callback wrapper while the copy is still registered.
	// Later plugin free callbacks see the copy as already forgotten, so
	// this is the only teardown that can still find the owner.
	dropCopyWrapper(scip)
	forgetCopy(scip)
	// The copy is being destroyed: nothing can retry a refused release
	// through it. Whatever the release restored for retrying would be
	// stale data once the address is reused, so drop it outright.
	releaseRowsOfOwnerInc(scip, curInc)
	discardRowsOfOwner(scip)
	purgeDeadRows(scip)
	purgeCapturedRowTombs(scip)
	dropRowLifeState(scip)
	purgeDeadNodes(scip)
	dropNodeState(scip)
}

// pluginCopy resolves the Go plugin behind source plugin data, records target
// as a copy of its instance, and returns the object to include in target.
func pluginCopy[T any](target *C.SCIP, id uintptr) (T, bool) {
	var zero T
	if err := setCopyParent(target, plugins.owner(id)); err != nil {
		stashPanic(target, "", fmt.Sprintf("scip: registering plugin copy: %v", err))
		return zero, false
	}
	item := plugins.get(id)
	c, ok := item.(Copyable)
	if !ok {
		stashPanic(target, "", fmt.Sprintf("scip: plugin %T is not Copyable", item))
		return zero, false
	}
	cp := c.Copy()
	t, ok := cp.(T)
	if !ok {
		stashPanic(target, "", fmt.Sprintf("scip: %T.Copy returned %T, want %v",
			item, cp, reflect.TypeOf((*T)(nil)).Elem()))
	}
	return t, ok
}

// errToC turns an include error back into the retcode for the C caller.
func errToC(err error) C.SCIP_RETCODE {
	if rc, ok := err.(Retcode); ok {
		return retcodeToC(rc)
	}
	return C.SCIP_ERROR
}

func (r *pluginRegistry) del(id uintptr) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, id)
}

// pluginAs fetches the Go plugin behind a SCIP plugin data pointer, asserts
// its type (stashing a panic on mismatch), and returns the Model that
// plugin's callbacks receive.
func pluginAs[T any](scip *C.SCIP, id uintptr) (T, Model, bool) {
	item, model := plugins.entry(id)
	t, ok := item.(T)
	if !ok {
		stashPanic(scip, "", fmt.Sprintf("scip: plugin data is %T, want %v",
			item, reflect.TypeOf((*T)(nil)).Elem()))
		var zero T
		return zero, model, ok
	}
	return t, model, ok
}

// panicStash stores panics raised inside SCIP callbacks. Panics cannot unwind
// through C frames; instead they are recovered here, the callback reports an
// error retcode, and the top-level call (Solve, FreeTransform, AddSol)
// returns them as a *CallbackPanic.
type panicStore struct {
	mu   sync.Mutex
	vals map[*C.SCIP][]*CallbackPanic
}

var stashedPanics = &panicStore{vals: make(map[*C.SCIP][]*CallbackPanic)}

func stashPanic(scip *C.SCIP, plugin string, r any) {
	stashedPanics.mu.Lock()
	defer stashedPanics.mu.Unlock()
	if scip == nil {
		panic(r)
	}
	scip = rootScip(scip) // a sub-SCIP's panics surface on the model the user solves
	stashedPanics.vals[scip] = append(stashedPanics.vals[scip], &CallbackPanic{Plugin: plugin, Value: r})
}

// catchPanic is deferred at the top of every exported callback to recover and
// stash any panic before control returns into C. kind and id identify the
// plugin; the label is only built when a panic actually happened.
func catchPanic(scip *C.SCIP, kind string, id uintptr) {
	if r := recover(); r != nil {
		stashPanic(scip, pluginLabel(kind, id), r)
	}
}

func pluginLabel(kind string, id uintptr) string {
	if item := plugins.get(id); item != nil {
		return fmt.Sprintf("%s %T", kind, item)
	}
	return kind
}

// takePanics returns and clears any stashed panics for the given instance.
func takePanics(scip *C.SCIP) []*CallbackPanic {
	stashedPanics.mu.Lock()
	defer stashedPanics.mu.Unlock()
	v := stashedPanics.vals[scip]
	delete(stashedPanics.vals, scip)
	return v
}

// callbackError returns the panics stashed during the last top-level call as
// one *CallbackPanic (further ones in More), or nil.
func callbackError(scip *C.SCIP) error {
	ps := takePanics(scip)
	if len(ps) == 0 {
		return nil
	}
	first := ps[0]
	first.More = ps[1:]
	return first
}

// propPresolMaxRounds keeps the one propagator setting SCIP does not expose
// a getter for, keyed by the registry id stored in the plugin data, so a
// copy can be re-included with the same presolve round limit.
var propPresolMaxRounds = struct {
	sync.Mutex
	m map[uintptr]int32
}{m: make(map[uintptr]int32)}

func rememberPropPresolMaxRounds(id uintptr, rounds int32) {
	propPresolMaxRounds.Lock()
	propPresolMaxRounds.m[id] = rounds
	propPresolMaxRounds.Unlock()
}

func forgetPropPresolMaxRounds(id uintptr) {
	propPresolMaxRounds.Lock()
	delete(propPresolMaxRounds.m, id)
	propPresolMaxRounds.Unlock()
}

func propPresolMaxRoundsOf(id uintptr) int32 {
	propPresolMaxRounds.Lock()
	defer propPresolMaxRounds.Unlock()
	if rounds, ok := propPresolMaxRounds.m[id]; ok {
		return rounds
	}
	return -1
}

// writePresolResult adds the callback's reductions to SCIP's running totals.
// DELAYED and a count SCIP cannot store fail the callback: SCIP 10 rejects
// DELAYED from a propagator's presolve method and from a presolver's exec,
// and a negative delta trips an assertion in the presolve driver.
func writePresolResult(scip *C.SCIP, kind string, id uintptr, delayedMsg string, res PresolResult, nfixedvars, naggrvars, nchgvartypes, nchgbds, naddholes, ndelconss, naddconss, nupgdconss, nchgcoefs, nchgsides *C.int, result *C.SCIP_RESULT) C.SCIP_RETCODE {
	if res.Status == PresolStatusDelayed {
		stashPanic(scip, pluginLabel(kind, id), delayedMsg)
		return C.SCIP_ERROR
	}
	counts := []int{
		res.NFixedVars, res.NAggrVars, res.NChgVarTypes, res.NChgBds, res.NAddHoles,
		res.NDelConss, res.NAddConss, res.NUpgdConss, res.NChgCoefs, res.NChgSides,
	}
	for _, n := range counts {
		if n < 0 || int64(n) > math.MaxInt32 {
			stashPanic(scip, pluginLabel(kind, id), "PresolResult reduction counts must be non-negative and fit in a C int")
			return C.SCIP_ERROR
		}
	}
	*nfixedvars += C.int(res.NFixedVars)
	*naggrvars += C.int(res.NAggrVars)
	*nchgvartypes += C.int(res.NChgVarTypes)
	*nchgbds += C.int(res.NChgBds)
	*naddholes += C.int(res.NAddHoles)
	*ndelconss += C.int(res.NDelConss)
	*naddconss += C.int(res.NAddConss)
	*nupgdconss += C.int(res.NUpgdConss)
	*nchgcoefs += C.int(res.NChgCoefs)
	*nchgsides += C.int(res.NChgSides)
	*result = presolStatusToC(res.Status)
	return C.SCIP_OKAY
}

// includeResult converts an include retcode, dropping the registry entry on
// failure so the plugin object is not pinned forever.
func includeResult(id uintptr, rc C.SCIP_RETCODE) error {
	err := retcodeError(rc)
	if err != nil {
		plugins.del(id)
	}
	return err
}

// GoProbDelorig is SCIP's authoritative signal that the original problem is
// being freed (CreateProb or ReadProb replacing it, or SCIPfree): every
// handle into it is dead from here on.
//
//export GoProbDelorig
func GoProbDelorig(scip *C.SCIP) C.SCIP_RETCODE {
	forgetVarCopyNames(scip)
	if s := instanceOf(rootScip(scip)); s != nil {
		s.newProblem()
	}
	return C.SCIP_OKAY
}

// callbackScip wraps a raw SCIP pointer for a plugin callback. The wrapper
// holds the strong owner so handles minted here keep the instance reachable
// until Model.Free; see handleErr. Wrappers are cached on the owner so a
// hot event handler does not allocate per callback. A copy wrapper also
// records which incarnation of the copy it belongs to, frozen at mint time:
// a wrapper user code kept from an earlier copy is not revived by a later
// one because the incarnations differ.
func callbackScip(scip *C.SCIP) *Scip {
	root := rootScip(scip)
	owner := instanceOf(root)
	if owner == nil {
		// The owner is gone: keep a callback wrapper that reports freed
		// rather than treating this pointer as a user-owned instance.
		dead := &Scip{}
		dead.freed.Store(true)
		return &Scip{raw: scip, owner: dead}
	}
	return owner.callbackWrapper(scip)
}

// callbackWrapper returns the cached callback wrapper for raw, minting one
// on first use. The receiver must be the strong owner.
func (owner *Scip) callbackWrapper(raw *C.SCIP) *Scip {
	inc := uint64(0)
	if raw != owner.raw {
		inc = copyIncarnation(raw)
	}
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if raw == owner.raw {
		if owner.cbSelf == nil {
			owner.cbSelf = &Scip{raw: raw, owner: owner}
		}
		return owner.cbSelf
	}
	if owner.cbCopies == nil {
		owner.cbCopies = make(map[*C.SCIP]*Scip)
	}
	if w := owner.cbCopies[raw]; w != nil && w.copyInc == inc {
		return w
	}
	w := &Scip{raw: raw, owner: owner, copyInc: inc}
	owner.cbCopies[raw] = w
	return w
}

// dropCopyWrapper removes the cached callback wrapper for a dying sub-SCIP
// copy so the owner's cache tracks live copies rather than every historical
// copy address. The main instance is not a copy and is left alone.
func dropCopyWrapper(scip *C.SCIP) {
	root := rootScip(scip)
	if root == scip {
		return
	}
	owner := instanceOf(root)
	if owner == nil {
		return
	}
	owner.mu.Lock()
	delete(owner.cbCopies, scip)
	owner.mu.Unlock()
}

// ---------------------------------------------------------------- branchrule

//export GoBranchFree
func GoBranchFree(scip *C.SCIP, branchrule *C.SCIP_BRANCHRULE) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "branchrule", uintptr(C.scipgo_branchruleId(branchrule)))
	plugins.del(uintptr(C.scipgo_branchruleId(branchrule)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoBranchCopy
func GoBranchCopy(scip *C.SCIP, branchrule *C.SCIP_BRANCHRULE) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "branchrule", uintptr(C.scipgo_branchruleId(branchrule)))
	rule, ok := pluginCopy[BranchRule](scip, uintptr(C.scipgo_branchruleId(branchrule)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includeBranchRule(
		goString(C.SCIPbranchruleGetName(branchrule)), goString(C.SCIPbranchruleGetDesc(branchrule)),
		int32(C.SCIPbranchruleGetPriority(branchrule)), int32(C.SCIPbranchruleGetMaxdepth(branchrule)),
		float64(C.SCIPbranchruleGetMaxbounddist(branchrule)), rule); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoBranchExecLp
func GoBranchExecLp(scip *C.SCIP, branchrule *C.SCIP_BRANCHRULE, allowaddcons C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "branchrule", uintptr(C.scipgo_branchruleId(branchrule)))
	rule, model, ok := pluginAs[BranchRule](scip, uintptr(C.scipgo_branchruleId(branchrule)))
	if !ok {
		return
	}

	cands := lpBranchingCands(scip)
	br := BranchRulePlugin{raw: branchrule, scip: model.scip}
	res := rule.Execute(model, br, cands)

	if res.Kind == BranchingResultBranchOn {
		mustBranchVarVal(scip, res.Candidate.VarProbID, res.Candidate.LpSolVal)
	}
	if res.Kind == BranchingResultCustomBranching && C.SCIPgetNChildren(scip) <= 0 {
		stashPanic(scip, "", "custom branching rule must create at least one child node")
		return
	}

	*result = branchResultToC(res)
	ret = C.SCIP_OKAY
	return
}

// ---------------------------------------------------------------- eventhdlr

//export GoEventhdlrFree
func GoEventhdlrFree(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	clearHandlerCatches(eventhdlr)
	plugins.del(uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoEventhdlrExitsol
func GoEventhdlrExitsol(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	// SCIPisInRestart is true throughout freeSolve(scip, TRUE). Drop row
	// catches before the LP and cutpool are reset; keep variable catches
	// so they still fire after the restart. The final EXITSOL of
	// FreeTransform drops every remaining catch.
	ret = dropHandlerCatches(scip, eventhdlr, C.SCIPisInRestart(scip) != 0)
	return
}

//export GoEventhdlrDelete
func GoEventhdlrDelete(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR, eventdata **C.SCIP_EVENTDATA) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	if eventdata != nil && *eventdata != nil {
		forgetCatch(uintptr(C.scipgo_eventdataToken(*eventdata)))
	}
	ret = C.SCIP_OKAY
	return
}

//export GoEventhdlrCopy
func GoEventhdlrCopy(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	id := uintptr(C.scipgo_eventhdlrId(eventhdlr))
	eh, ok := pluginCopy[Eventhdlr](scip, id)
	if !ok {
		return
	}
	if stray := strayGlobalEventBits(eh.GetEventMask()); stray != 0 {
		stashPanic(scip, pluginLabel("eventhdlr", id), nonGlobalEventMaskDetail(stray))
		ret = C.SCIP_INVALIDDATA
		return
	}
	// SCIP keeps no getter for an event handler's description.
	if err := callbackScip(scip).includeEventhdlr(goString(C.SCIPeventhdlrGetName(eventhdlr)), "", eh); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoEventhdlrInit
func GoEventhdlrInit(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	id := uintptr(C.scipgo_eventhdlrId(eventhdlr))
	hdlr, _, ok := pluginAs[Eventhdlr](scip, id)
	if !ok {
		return
	}
	mask := hdlr.GetEventMask()
	if stray := strayGlobalEventBits(mask); stray != 0 {
		stashPanic(scip, pluginLabel("eventhdlr", id), nonGlobalEventMaskDetail(stray))
		ret = C.SCIP_INVALIDDATA
		return
	}
	ret = C.SCIPcatchEvent(scip, C.SCIP_EVENTTYPE(mask), eventhdlr, nil, nil)
	return
}

//export GoEventhdlrExec
func GoEventhdlrExec(scip *C.SCIP, eventhdlr *C.SCIP_EVENTHDLR, event *C.SCIP_EVENT, eventdata *C.SCIP_EVENTDATA) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "eventhdlr", uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	hdlr, model, ok := pluginAs[Eventhdlr](scip, uintptr(C.scipgo_eventhdlrId(eventhdlr)))
	if !ok {
		return
	}
	sh := EventhdlrPlugin{raw: eventhdlr, scip: model.scip}
	ev := Event{raw: event, scip: model.scip}
	_ = eventdata // per-object catches carry a table token; Execute sees the Event
	hdlr.Execute(model, sh, ev)
	ret = C.SCIP_OKAY
	return
}

// ------------------------------------------------------------------ nodesel

//export GoNodeselFree
func GoNodeselFree(scip *C.SCIP, nodesel *C.SCIP_NODESEL) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "nodesel", uintptr(C.scipgo_nodeselId(nodesel)))
	plugins.del(uintptr(C.scipgo_nodeselId(nodesel)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoNodeselCopy
func GoNodeselCopy(scip *C.SCIP, nodesel *C.SCIP_NODESEL) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "nodesel", uintptr(C.scipgo_nodeselId(nodesel)))
	ns, ok := pluginCopy[Nodesel](scip, uintptr(C.scipgo_nodeselId(nodesel)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includeNodesel(
		goString(C.SCIPnodeselGetName(nodesel)), goString(C.SCIPnodeselGetDesc(nodesel)),
		int32(C.SCIPnodeselGetStdPriority(nodesel)), int32(C.SCIPnodeselGetMemsavePriority(nodesel)), ns); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoNodeselSelect
func GoNodeselSelect(scip *C.SCIP, nodesel *C.SCIP_NODESEL, selnode **C.SCIP_NODE) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "nodesel", uintptr(C.scipgo_nodeselId(nodesel)))
	sel, model, ok := pluginAs[Nodesel](scip, uintptr(C.scipgo_nodeselId(nodesel)))
	if !ok {
		return
	}
	node := sel.Select(model)
	if node != nil {
		*selnode = node.raw
	} else {
		*selnode = nil
	}
	ret = C.SCIP_OKAY
	return
}

//export GoNodeselComp
func GoNodeselComp(scip *C.SCIP, nodesel *C.SCIP_NODESEL, node1, node2 *C.SCIP_NODE) (ret C.int) {
	defer catchPanic(scip, "nodesel", uintptr(C.scipgo_nodeselId(nodesel)))
	sel, model, ok := pluginAs[Nodesel](scip, uintptr(C.scipgo_nodeselId(nodesel)))
	if !ok {
		return 0
	}
	ret = C.int(sel.Comp(model.scip.newNode(node1), model.scip.newNode(node2)))
	return
}

// ------------------------------------------------------------------- pricer

func callPricer(scip *C.SCIP, pricer *C.SCIP_PRICER, lowerbound *C.double, stopearly *C.uint, result *C.SCIP_RESULT, farkas bool) C.SCIP_RETCODE {
	p, model, ok := pluginAs[Pricer](scip, uintptr(C.scipgo_pricerId(pricer)))
	if !ok {
		return C.SCIP_ERROR
	}

	nVarsBefore := C.SCIPgetNVars(scip)

	res := p.GenerateColumns(model, PricerPlugin{raw: pricer, scip: model.scip}, farkas)

	if !farkas {
		if res.LowerBound != nil {
			*lowerbound = C.double(*res.LowerBound)
		}
		if res.State == PricerResultStateStopEarly {
			*stopearly = 1
		}
	}

	if farkas && res.State == PricerResultStateStopEarly {
		stashPanic(scip, "pricer", "farkas pricing should never stop early as LP would remain infeasible")
		return C.SCIP_ERROR
	}

	if res.State == PricerResultStateFoundColumns {
		if nVarsBefore >= C.SCIPgetNVars(scip) {
			stashPanic(scip, "pricer", "pricer reported FoundColumns but added no variables")
			return C.SCIP_ERROR
		}
	}

	*result = pricerStateToC(res.State)
	return C.SCIP_OKAY
}

//export GoPricerFree
func GoPricerFree(scip *C.SCIP, pricer *C.SCIP_PRICER) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "pricer", uintptr(C.scipgo_pricerId(pricer)))
	plugins.del(uintptr(C.scipgo_pricerId(pricer)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoPricerCopy
func GoPricerCopy(scip *C.SCIP, pricer *C.SCIP_PRICER, valid *C.uint) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "pricer", uintptr(C.scipgo_pricerId(pricer)))
	p, ok := pluginCopy[Pricer](scip, uintptr(C.scipgo_pricerId(pricer)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includePricer(
		goString(C.SCIPpricerGetName(pricer)), goString(C.SCIPpricerGetDesc(pricer)),
		int32(C.SCIPpricerGetPriority(pricer)), C.SCIPpricerIsDelayed(pricer) != 0, p); err != nil {
		return errToC(err)
	}
	*valid = 1
	ret = C.SCIP_OKAY
	return
}

//export GoPricerRedcost
func GoPricerRedcost(scip *C.SCIP, pricer *C.SCIP_PRICER, lowerbound *C.double, stopearly *C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "pricer", uintptr(C.scipgo_pricerId(pricer)))
	return callPricer(scip, pricer, lowerbound, stopearly, result, false)
}

//export GoPricerFarkas
func GoPricerFarkas(scip *C.SCIP, pricer *C.SCIP_PRICER, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "pricer", uintptr(C.scipgo_pricerId(pricer)))
	return callPricer(scip, pricer, nil, nil, result, true)
}

// ---------------------------------------------------------------- heuristic

//export GoHeurFree
func GoHeurFree(scip *C.SCIP, heur *C.SCIP_HEUR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "heuristic", uintptr(C.scipgo_heurId(heur)))
	plugins.del(uintptr(C.scipgo_heurId(heur)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoHeurCopy
func GoHeurCopy(scip *C.SCIP, heur *C.SCIP_HEUR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "heuristic", uintptr(C.scipgo_heurId(heur)))
	h, ok := pluginCopy[Heuristic](scip, uintptr(C.scipgo_heurId(heur)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includeHeur(
		goString(C.SCIPheurGetName(heur)), goString(C.SCIPheurGetDesc(heur)),
		int32(C.SCIPheurGetPriority(heur)), byte(C.SCIPheurGetDispchar(heur)),
		int32(C.SCIPheurGetFreq(heur)), int32(C.SCIPheurGetFreqofs(heur)), int32(C.SCIPheurGetMaxdepth(heur)),
		HeurTiming(C.SCIPheurGetTimingmask(heur)), C.SCIPheurUsesSubscip(heur) != 0, h); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoHeurExec
func GoHeurExec(scip *C.SCIP, heur *C.SCIP_HEUR, heurtiming C.SCIP_HEURTIMING, nodeinfeasible C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "heuristic", uintptr(C.scipgo_heurId(heur)))
	h, model, ok := pluginAs[Heuristic](scip, uintptr(C.scipgo_heurId(heur)))
	if !ok {
		return
	}

	currentNSols := C.SCIPgetNSols(scip)
	heurRes := h.Execute(model, HeuristicPlugin{raw: heur, scip: model.scip}, heurTimingFromC(uint32(heurtiming)), nodeinfeasible != 0)
	if heurRes == HeurResultFoundSol {
		newNSols := C.SCIPgetNSols(scip)
		if newNSols <= currentNSols {
			fmt.Fprintf(os.Stderr, "Heuristic %s returned result %v, but no solutions were added\n",
				goString(C.SCIPheurGetName(heur)), heurRes)
			return C.SCIP_ERROR
		}
	}

	*result = heurResultToC(heurRes)
	ret = C.SCIP_OKAY
	return
}

// ---------------------------------------------------------------- separator

//export GoSepaFree
func GoSepaFree(scip *C.SCIP, sepa *C.SCIP_SEPA) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "separator", uintptr(C.scipgo_sepaId(sepa)))
	plugins.del(uintptr(C.scipgo_sepaId(sepa)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoSepaCopy
func GoSepaCopy(scip *C.SCIP, sepa *C.SCIP_SEPA) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "separator", uintptr(C.scipgo_sepaId(sepa)))
	sp, ok := pluginCopy[Separator](scip, uintptr(C.scipgo_sepaId(sepa)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includeSeparator(
		goString(C.SCIPsepaGetName(sepa)), goString(C.SCIPsepaGetDesc(sepa)),
		int32(C.SCIPsepaGetPriority(sepa)), int32(C.SCIPsepaGetFreq(sepa)),
		float64(C.SCIPsepaGetMaxbounddist(sepa)), C.SCIPsepaUsesSubscip(sepa) != 0,
		C.SCIPsepaIsDelayed(sepa) != 0, sp); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoSepaExecLp
func GoSepaExecLp(scip *C.SCIP, sepa *C.SCIP_SEPA, result *C.SCIP_RESULT, allowlocal C.uint, depth C.int) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "separator", uintptr(C.scipgo_sepaId(sepa)))
	s, model, ok := pluginAs[Separator](scip, uintptr(C.scipgo_sepaId(sepa)))
	if !ok {
		return
	}

	sepRes := s.ExecuteLP(model, SeparatorPlugin{raw: sepa, scip: model.scip})
	*result = separationResultToC(sepRes)
	ret = C.SCIP_OKAY
	return
}

//export GoSepaExecSol
func GoSepaExecSol(scip *C.SCIP, sepa *C.SCIP_SEPA, sol *C.SCIP_SOL, result *C.SCIP_RESULT, allowlocal C.uint, depth C.int) (ret C.SCIP_RETCODE) {
	return C.SCIP_OKAY
}

// --------------------------------------------------------------- propagator

//export GoPropFree
func GoPropFree(scip *C.SCIP, prop *C.SCIP_PROP) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "propagator", uintptr(C.scipgo_propId(prop)))
	id := uintptr(C.scipgo_propId(prop))
	plugins.del(id)
	forgetPropPresolMaxRounds(id)
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoPropCopy
func GoPropCopy(scip *C.SCIP, prop *C.SCIP_PROP) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "propagator", uintptr(C.scipgo_propId(prop)))
	id := uintptr(C.scipgo_propId(prop))
	p, ok := pluginCopy[Propagator](scip, id)
	if !ok {
		return
	}
	if err := callbackScip(scip).includePropagator(
		goString(C.SCIPpropGetName(prop)), goString(C.SCIPpropGetDesc(prop)),
		int32(C.SCIPpropGetPriority(prop)), int32(C.SCIPpropGetFreq(prop)),
		C.SCIPpropIsDelayed(prop) != 0, PropTiming(C.SCIPpropGetTimingmask(prop)),
		int32(C.SCIPpropGetPresolPriority(prop)), propPresolMaxRoundsOf(id),
		PresolTiming(C.SCIPpropGetPresolTiming(prop)), p); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoPropExec
func GoPropExec(scip *C.SCIP, prop *C.SCIP_PROP, proptiming C.SCIP_PROPTIMING, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "propagator", uintptr(C.scipgo_propId(prop)))
	p, model, ok := pluginAs[Propagator](scip, uintptr(C.scipgo_propId(prop)))
	if !ok {
		return
	}
	// The firing bit is not forwarded: Propagate sees the registered mask
	// through PropagatorPlugin.Timing.
	_ = proptiming
	*result = propResultToC(p.Propagate(model, PropagatorPlugin{raw: prop, scip: model.scip}))
	ret = C.SCIP_OKAY
	return
}

//export GoPropPresol
func GoPropPresol(scip *C.SCIP, prop *C.SCIP_PROP, nrounds C.int, presoltiming C.SCIP_PRESOLTIMING, nnewfixedvars, nnewaggrvars, nnewchgvartypes, nnewchgbds, nnewholes, nnewdelconss, nnewaddconss, nnewupgdconss, nnewchgcoefs, nnewchgsides C.int, nfixedvars, naggrvars, nchgvartypes, nchgbds, naddholes, ndelconss, naddconss, nupgdconss, nchgcoefs, nchgsides *C.int, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "propagator", uintptr(C.scipgo_propId(prop)))
	p, model, ok := pluginAs[PropagatorPresol](scip, uintptr(C.scipgo_propId(prop)))
	if !ok {
		return
	}
	// Round, timing and the nnew* deltas stay on the C side. PresolveProp
	// receives the model and the plugin only.
	_ = nrounds
	_ = presoltiming
	_ = nnewfixedvars
	_ = nnewaggrvars
	_ = nnewchgvartypes
	_ = nnewchgbds
	_ = nnewholes
	_ = nnewdelconss
	_ = nnewaddconss
	_ = nnewupgdconss
	_ = nnewchgcoefs
	_ = nnewchgsides
	res := p.PresolveProp(model, PropagatorPlugin{raw: prop, scip: model.scip})
	return writePresolResult(scip, "propagator", uintptr(C.scipgo_propId(prop)),
		"PresolProp returned Delayed, which SCIP 10 rejects from a propagator's presolve method", res,
		nfixedvars, naggrvars, nchgvartypes, nchgbds, naddholes,
		ndelconss, naddconss, nupgdconss, nchgcoefs, nchgsides, result)
}

// ---------------------------------------------------------------- presolver

//export GoPresolFree
func GoPresolFree(scip *C.SCIP, presol *C.SCIP_PRESOL) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "presolver", uintptr(C.scipgo_presolId(presol)))
	plugins.del(uintptr(C.scipgo_presolId(presol)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoPresolCopy
func GoPresolCopy(scip *C.SCIP, presol *C.SCIP_PRESOL) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "presolver", uintptr(C.scipgo_presolId(presol)))
	p, ok := pluginCopy[Presolver](scip, uintptr(C.scipgo_presolId(presol)))
	if !ok {
		return
	}
	if err := callbackScip(scip).includePresolver(
		goString(C.SCIPpresolGetName(presol)), goString(C.SCIPpresolGetDesc(presol)),
		int32(C.SCIPpresolGetPriority(presol)), int32(C.SCIPpresolGetMaxrounds(presol)),
		PresolTiming(C.SCIPpresolGetTiming(presol)), p); err != nil {
		return errToC(err)
	}
	ret = C.SCIP_OKAY
	return
}

//export GoPresolExec
func GoPresolExec(scip *C.SCIP, presol *C.SCIP_PRESOL, nrounds C.int, presoltiming C.SCIP_PRESOLTIMING, nnewfixedvars, nnewaggrvars, nnewchgvartypes, nnewchgbds, nnewholes, nnewdelconss, nnewaddconss, nnewupgdconss, nnewchgcoefs, nnewchgsides C.int, nfixedvars, naggrvars, nchgvartypes, nchgbds, naddholes, ndelconss, naddconss, nupgdconss, nchgcoefs, nchgsides *C.int, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "presolver", uintptr(C.scipgo_presolId(presol)))
	p, model, ok := pluginAs[Presolver](scip, uintptr(C.scipgo_presolId(presol)))
	if !ok {
		return
	}
	// Timing and the nnew* deltas stay on the C side. Presolve receives the
	// model, the plugin and the round number.
	_ = presoltiming
	_ = nnewfixedvars
	_ = nnewaggrvars
	_ = nnewchgvartypes
	_ = nnewchgbds
	_ = nnewholes
	_ = nnewdelconss
	_ = nnewaddconss
	_ = nnewupgdconss
	_ = nnewchgcoefs
	_ = nnewchgsides
	res := p.Presolve(model, PresolverPlugin{raw: presol, scip: model.scip}, int(nrounds))
	return writePresolResult(scip, "presolver", uintptr(C.scipgo_presolId(presol)),
		"Presolve returned Delayed, which SCIP 10 rejects from a presolver", res,
		nfixedvars, naggrvars, nchgvartypes, nchgbds, naddholes,
		ndelconss, naddconss, nupgdconss, nchgcoefs, nchgsides, result)
}

// ---------------------------------------------------------------- conshdlr

//export GoConsFree
func GoConsFree(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	plugins.del(uintptr(C.scipgo_conshdlrId(conshdlr)))
	copyDies(scip)
	ret = C.SCIP_OKAY
	return
}

//export GoConsCopy
func GoConsCopy(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, valid *C.uint) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, ok := pluginCopy[Conshdlr](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	opts := conshdlrOpts{
		sepaFreq:     int32(C.SCIPconshdlrGetSepaFreq(conshdlr)),
		sepaPriority: int32(C.SCIPconshdlrGetSepaPriority(conshdlr)),
		delaySepa:    C.SCIPconshdlrIsSeparationDelayed(conshdlr) != 0,
		propFreq:     int32(C.SCIPconshdlrGetPropFreq(conshdlr)),
		delayProp:    C.SCIPconshdlrIsPropagationDelayed(conshdlr) != 0,
		propTiming:   uint32(C.SCIPconshdlrGetPropTiming(conshdlr)),
	}
	if err := callbackScip(scip).includeConshdlr(
		goString(C.SCIPconshdlrGetName(conshdlr)), goString(C.SCIPconshdlrGetDesc(conshdlr)),
		int32(C.SCIPconshdlrGetEnfoPriority(conshdlr)), int32(C.SCIPconshdlrGetCheckPriority(conshdlr)),
		opts, c); err != nil {
		return errToC(err)
	}
	*valid = 1
	ret = C.SCIP_OKAY
	return
}

//export GoConsEnfops
func GoConsEnfops(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, conss **C.SCIP_CONS, nconss C.int, nusefulconss C.int, solinfeasible C.uint, objinfeasible C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, model, ok := pluginAs[ConshdlrEnfoPS](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	*result = conshdlrResultToC(c.EnforcePseudo(model, ConshdlrPlugin{raw: conshdlr, scip: model.scip},
		solinfeasible != 0, objinfeasible != 0))
	ret = C.SCIP_OKAY
	return
}

//export GoConsSepalp
func GoConsSepalp(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, conss **C.SCIP_CONS, nconss C.int, nusefulconss C.int, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, model, ok := pluginAs[ConshdlrSepa](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	*result = separationResultToC(c.SeparateLP(model, ConshdlrPlugin{raw: conshdlr, scip: model.scip}))
	ret = C.SCIP_OKAY
	return
}

//export GoConsProp
func GoConsProp(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, conss **C.SCIP_CONS, nconss C.int, nusefulconss C.int, nmarkedconss C.int, proptiming C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, model, ok := pluginAs[ConshdlrProp](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	*result = propResultToC(c.Propagate(model, ConshdlrPlugin{raw: conshdlr, scip: model.scip}))
	ret = C.SCIP_OKAY
	return
}

//export GoConsEnfolp
func GoConsEnfolp(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, conss **C.SCIP_CONS, nconss C.int, nusefulconss C.int, solinfeasible C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, model, ok := pluginAs[Conshdlr](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	*result = conshdlrResultToC(c.Enforce(model, ConshdlrPlugin{raw: conshdlr, scip: model.scip}))
	ret = C.SCIP_OKAY
	return
}

//export GoConsCheck
func GoConsCheck(scip *C.SCIP, conshdlr *C.SCIP_CONSHDLR, conss **C.SCIP_CONS, nconss C.int, sol *C.SCIP_SOL, checkintegrality C.uint, checklprows C.uint, printreason C.uint, completely C.uint, result *C.SCIP_RESULT) (ret C.SCIP_RETCODE) {
	ret = C.SCIP_ERROR
	defer catchPanic(scip, "conshdlr", uintptr(C.scipgo_conshdlrId(conshdlr)))
	c, model, ok := pluginAs[Conshdlr](scip, uintptr(C.scipgo_conshdlrId(conshdlr)))
	if !ok {
		return
	}
	solution := model.scip.newSol(sol)

	feasible := c.Check(model, ConshdlrPlugin{raw: conshdlr, scip: model.scip}, solution)
	if feasible {
		*result = C.SCIP_FEASIBLE
	} else {
		*result = C.SCIP_INFEASIBLE
	}
	ret = C.SCIP_OKAY
	return
}

//export GoConsLock
func GoConsLock(scipPtr *C.SCIP, conshdlr *C.SCIP_CONSHDLR, cons *C.SCIP_CONS, locktype C.SCIP_LOCKTYPE, nlockspos C.int, nlocksneg C.int) (ret C.SCIP_RETCODE) {
	return C.SCIP_OKAY
}
