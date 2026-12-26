package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Node is a node in the branch-and-bound tree.
type Node struct {
	raw   *C.SCIP_NODE
	scip  *Scip
	gen   uint64 // transform generation at creation; see handleErr
	epoch uint64 // node-deletion epoch at creation; see deadNodes
}

// nodeState is the per-instance deletion record. epoch is read atomically so
// newNode stays allocation-free and lock-free on the GoNodeselComp path;
// tomb is guarded by mu and maps a deleted node address to the epoch at
// which it was deleted.
type nodeState struct {
	epoch atomic.Uint64
	mu    sync.Mutex
	tomb  map[*C.SCIP_NODE]uint64
}

// deadNodes holds one nodeState per live SCIP instance, keyed by the owning
// raw pointer like deadRows. Sub-SCIP copies and SolveConcurrent workers are
// distinct instances and keep their own tables.
var deadNodes sync.Map // map[*C.SCIP]*nodeState

func nodeStateOf(raw *C.SCIP) *nodeState {
	if raw == nil {
		return nil
	}
	if v, ok := deadNodes.Load(raw); ok {
		return v.(*nodeState)
	}
	st := &nodeState{tomb: make(map[*C.SCIP_NODE]uint64)}
	actual, _ := deadNodes.LoadOrStore(raw, st)
	return actual.(*nodeState)
}

func nodeEpochLoad(raw *C.SCIP) uint64 {
	if raw == nil {
		return 0
	}
	if v, ok := deadNodes.Load(raw); ok {
		return v.(*nodeState).epoch.Load()
	}
	return 0
}

// poisonNode records that SCIP is about to free the node at p on owner.
// The epoch stored is strictly greater than every handle minted before the
// deletion, so a later node at the same address (minted after the epoch
// moved on) stays alive.
func poisonNode(owner *C.SCIP, p *C.SCIP_NODE) {
	if owner == nil || p == nil {
		return
	}
	st := nodeStateOf(owner)
	st.mu.Lock()
	st.tomb[p] = st.epoch.Add(1)
	st.mu.Unlock()
}

// purgeDeadNodes drops the tombstones of one instance, once its handles are
// dead by a stronger rule: after a successful FreeTransform (the transform
// generation moved on) or when the instance itself is gone.
func purgeDeadNodes(owner *C.SCIP) {
	if owner == nil {
		return
	}
	v, ok := deadNodes.Load(owner)
	if !ok {
		return
	}
	st := v.(*nodeState)
	st.mu.Lock()
	st.tomb = make(map[*C.SCIP_NODE]uint64)
	st.mu.Unlock()
}

// dropNodeState forgets the deletion record of an instance that no longer
// exists, so a later SCIPcreate at the same address starts empty.
func dropNodeState(owner *C.SCIP) {
	if owner != nil {
		deadNodes.Delete(owner)
	}
}

// deadNodeCount reports how many tombstones owner currently holds. Tests
// use it to pin the FreeTransform purge.
func deadNodeCount(owner *C.SCIP) int {
	if owner == nil {
		return 0
	}
	v, ok := deadNodes.Load(owner)
	if !ok {
		return 0
	}
	st := v.(*nodeState)
	st.mu.Lock()
	n := len(st.tomb)
	st.mu.Unlock()
	return n
}

func (s *Scip) newNode(raw *C.SCIP_NODE) Node {
	h := Node{raw: raw, scip: s}
	if raw != nil {
		h.gen = s.gen(false)
		h.epoch = nodeEpochLoad(s.raw)
	}
	return h
}

// deadNodeErr reports the error a method on a deleted node returns. A
// handle is dead when a tombstone at its address is newer than the epoch
// recorded at minting, so a node SCIP reused the address for stays usable.
func (h Node) deadNodeErr(op string) error {
	if h.raw == nil || h.scip == nil {
		return nil
	}
	v, ok := deadNodes.Load(h.scip.raw)
	if !ok {
		return nil
	}
	st := v.(*nodeState)
	st.mu.Lock()
	tomb := st.tomb[h.raw]
	st.mu.Unlock()
	if tomb > h.epoch {
		return Model{scip: h.scip}.invalid(op, RetcodeInvalidCall, "node was deleted")
	}
	return nil
}

// live panics with *Error unless the handle is usable; see handleErr. A
// node SCIP has already deleted reports InvalidCall rather than
// dereferencing freed memory.
func (h Node) live(op string) {
	mustLive(op, "Node", h.raw != nil, h.scip, h.gen, false)
	if err := h.deadNodeErr(op); err != nil {
		panic(err)
	}
}

// Inner returns the raw pointer to the underlying SCIP_NODE. It panics with
// *Error if the node was deleted, its transform was freed, or its instance
// is gone.
func (n Node) Inner() *C.SCIP_NODE {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance through the liveness check
	n.live("Node.Inner")
	return n.raw
}

// Number returns the number of the node.
func (n Node) Number() int {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n.live("Node.Number")
	return int(C.SCIPnodeGetNumber(n.raw))
}

// TryDepth returns the depth of the node in the branch-and-bound tree.
func (n Node) TryDepth() (int, error) {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := n.checkLive("Node.Depth"); err != nil {
		return 0, err
	}
	return int(C.SCIPnodeGetDepth(n.raw)), nil
}

// Depth returns the depth of the node in the branch-and-bound tree.
func (n Node) Depth() int {
	v, err := n.TryDepth()
	must(err)
	return v
}

// LowerBound returns the lower bound of the node.
func (n Node) LowerBound() float64 {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n.live("Node.LowerBound")
	return float64(C.SCIPnodeGetLowerbound(n.raw))
}

// Parent returns the parent of the node and false if the node is the root node.
func (n Node) Parent() (Node, bool) {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n.live("Node.Parent")
	parent := C.SCIPnodeGetParent(n.raw)
	if parent == nil {
		return Node{}, false
	}
	return n.scip.newNode(parent), true
}

// NChildren returns the number of children of the node.
func (n Node) NChildren() int {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n.live("Node.NChildren")
	// SCIPgetNChildren reports the focus node's children only, and there is
	// a focus node only in stagesFocus (SCIPgetFocusNode is undefined elsewhere).
	if !stagesFocus.has(n.scip.stage()) || C.SCIPgetFocusNode(n.scip.raw) != n.raw {
		return 0
	}
	return int(C.SCIPgetNChildren(n.scip.raw))
}

// Children returns the children of the node.
func (n Node) Children() []Node {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n.live("Node.Children")
	c, err := n.TryChildren()
	must(err)
	return c
}

// TryChildren is Children returning an error instead of panicking. SCIP only
// exposes the focus node's children, so any other node is rejected; outside
// the solving stages there are none and it returns nil, nil.
func (n Node) TryChildren() ([]Node, error) {
	defer runtime.KeepAlive(n.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	m := Model{scip: n.scip}
	if err := m.checkHandle("Node.Children", "Node", n.raw != nil, n.scip, n.gen, false); err != nil {
		return nil, err
	}
	if err := n.deadNodeErr("Node.Children"); err != nil {
		return nil, err
	}
	// SCIPgetChildren has no node argument: it lists the focus node's
	// children, and a focus node exists only in stagesFocus.
	if !stagesFocus.has(n.scip.stage()) {
		return nil, nil
	}
	if C.SCIPgetFocusNode(n.scip.raw) != n.raw {
		return nil, m.invalid("Node.Children", RetcodeInvalidData, "children are only available for the focus node")
	}
	numChildren := int(C.SCIPgetNChildren(n.scip.raw))
	if numChildren == 0 {
		return nil, nil
	}
	var childNodesPtr **C.SCIP_NODE
	if err := m.call("Node.Children", C.SCIPgetChildren(n.scip.raw, &childNodesPtr, nil)); err != nil {
		return nil, err
	}
	children := make([]Node, 0, numChildren)
	for _, raw := range cSlice(childNodesPtr, numChildren) {
		children = append(children, n.scip.newNode(raw))
	}
	return children, nil
}

// checkLive is the Try-form counterpart of live: handleErr, then the
// deletion tombstone.
func (n Node) checkLive(op string) error {
	if e := handleErr(op, "Node", n.raw != nil, n.scip, n.gen, false, nil); e != nil {
		return e
	}
	return n.deadNodeErr(op)
}

// eventNodeRaw returns the node carried by a node event. Tests use it to
// match NODEDELETE against handles recorded at NODEFOCUSED; the public
// Event type has no Node accessor.
func eventNodeRaw(e Event) *C.SCIP_NODE {
	if e.raw == nil {
		return nil
	}
	return C.SCIPeventGetNode(e.raw)
}

func nRestarts(m Model) int {
	if m.scip == nil || m.scip.raw == nil {
		return 0
	}
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	n := int(C.SCIPgetNRuns(m.scip.raw)) - 1
	if n < 0 {
		return 0
	}
	return n
}

// cAt returns the i-th element of a C array, given a pointer to its first
// element. T is the element type (e.g. *C.SCIP_VAR for a SCIP_VAR** array).
func cAt[T any](p *T, i int) T {
	return *(*T)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + uintptr(i)*unsafe.Sizeof(*p)))
}

// cSlice reads the n elements of a C array, given a pointer to its first
// element. It always returns a non-nil slice, empty when n is 0; callers
// that document nil for "nothing here" (Node.TryChildren outside the solving
// stages) return before the walk.
func cSlice[T any](p *T, n int) []T {
	if n < 0 {
		n = 0
	}
	out := make([]T, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, cAt(p, i))
	}
	return out
}

// cVarAt returns the i-th SCIP_VAR* in a C array of variable pointers.
func cVarAt(arr **C.SCIP_VAR, i int) *C.SCIP_VAR { return cAt(arr, i) }

// cConsAt returns the i-th SCIP_CONS* in a C array of constraint pointers.
func cConsAt(arr **C.SCIP_CONS, i int) *C.SCIP_CONS { return cAt(arr, i) }

// cNodeAt returns the i-th SCIP_NODE* in a C array of node pointers.
func cNodeAt(arr **C.SCIP_NODE, i int) *C.SCIP_NODE { return cAt(arr, i) }

// cColAt returns the i-th SCIP_COL* in a C array of column pointers.
func cColAt(arr **C.SCIP_COL, i int) *C.SCIP_COL { return cAt(arr, i) }

// cDoubleAt returns the i-th double in a C array of doubles.
func cDoubleAt(arr *C.double, i int) float64 {
	return float64(cAt(arr, i))
}
