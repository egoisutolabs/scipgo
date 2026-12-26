package scip

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"
)

type nodeDataBranchRule struct{ t *testing.T }

func (r nodeDataBranchRule) Execute(model Model, _ BranchRulePlugin, candidates []BranchingCandidate) BranchingResult {
	node := model.FocusNode()
	if node.Number() == 1 {
		if node.Depth() != 0 {
			r.t.Error("root depth != 0")
		}
		if node.LowerBound() >= 6777.0 {
			r.t.Error("root lower bound too high")
		}
		if _, ok := node.Parent(); ok {
			r.t.Error("root has a parent")
		}
	} else {
		if node.Depth() <= 0 {
			r.t.Error("non-root depth <= 0")
		}
		if node.LowerBound() > 6777.0 {
			r.t.Error("node lower bound too high")
		}
		if _, ok := node.Parent(); !ok {
			r.t.Error("non-root has no parent")
		}
	}
	if len(node.Children()) != 0 {
		r.t.Error("node has children before branching")
	}
	return BranchOn(candidates[0])
}

func TestNodeAfterSolving(t *testing.T) {
	model := testModel(t)
	model, err := model.SetLongintParam("limits/nodes", 3)
	if err != nil {
		t.Fatal(err)
	}
	model = model.HideOutput().IncludeDefaultPlugins()
	model = mustRead(t, model, testFile("gen-ip054.mps"))
	model.Add(NewBranchRule(nodeDataBranchRule{t: t}))
	model.Solve()
}

type focusNodeHandler struct{ t *testing.T }

func (focusNodeHandler) GetEventMask() EventMask { return EventMaskNodeBranched }

func (h focusNodeHandler) Execute(model Model, _ EventhdlrPlugin, _ Event) {
	currentNode := model.FocusNode()
	if len(currentNode.Children()) == 0 {
		h.t.Error("node has no children after branching")
	}
}

func TestNodeAfterBranching(t *testing.T) {
	model := testModel(t)
	model, err := model.SetLongintParam("limits/nodes", 3)
	if err != nil {
		t.Fatal(err)
	}
	model = model.HideOutput().IncludeDefaultPlugins()
	model = mustRead(t, model, testFile("gen-ip054.mps"))
	model.Add(NewEventhdlr(focusNodeHandler{t: t}))
	model.Solve()
}

// retainFocusNodes stores every focus Node so a later call can prove the
// handle is rejected once SCIP has deleted the node.
type retainFocusNodes struct {
	nodes []Node
}

func (retainFocusNodes) GetEventMask() EventMask { return EventMaskNodeFocused }

func (h *retainFocusNodes) Execute(model Model, _ EventhdlrPlugin, _ Event) {
	h.nodes = append(h.nodes, model.FocusNode())
}

func TestRetainedNodeRejectedAfterDeletion(t *testing.T) {
	h := &retainFocusNodes{}
	// MinimalModel on p0201 finishes in well under a second and needs more
	// than 50 nodes; a completed solve deletes the remaining tree, including
	// the first (root) focus node.
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model.Add(NewEventhdlr(h).Name("retain-focus"))
	solved := model.Solve()
	defer solved.Free()
	if len(h.nodes) <= 50 {
		t.Fatalf("stored %d focus nodes, want more than 50", len(h.nodes))
	}
	first := h.nodes[0]
	expectErrorPanic(t, "Depth on deleted node", RetcodeInvalidCall, func() { first.Depth() })
	_, err := first.TryDepth()
	e := asError(t, err)
	if e.Retcode != RetcodeInvalidCall || e.Detail != "node was deleted" {
		t.Fatalf("TryDepth: %+v", e)
	}
	expectErrorPanic(t, "Number on deleted node", RetcodeInvalidCall, func() { first.Number() })
	expectErrorPanic(t, "LowerBound on deleted node", RetcodeInvalidCall, func() { first.LowerBound() })
	expectErrorPanic(t, "Parent on deleted node", RetcodeInvalidCall, func() { first.Parent() })
	expectErrorPanic(t, "NChildren on deleted node", RetcodeInvalidCall, func() { first.NChildren() })
	expectErrorPanic(t, "Inner on deleted node", RetcodeInvalidCall, func() { first.Inner() })
	if _, err := first.TryChildren(); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("TryChildren on deleted node: %v", err)
	}
	if err := solved.TrySetLbNode(&first, solved.Vars()[0], 0); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("SetLbNode on deleted node: %v", err)
	}
}

// liveFocusAndParent checks that the current focus node and its parent stay
// usable for the duration of the callback that obtained them.
type liveFocusAndParent struct{ t *testing.T }

func (liveFocusAndParent) GetEventMask() EventMask { return EventMaskNodeFocused }

func (h liveFocusAndParent) Execute(model Model, _ EventhdlrPlugin, _ Event) {
	node := model.FocusNode()
	_ = node.Depth()
	_ = node.Number()
	_ = node.LowerBound()
	if parent, ok := node.Parent(); ok {
		if parent.Depth() != node.Depth()-1 {
			h.t.Errorf("parent depth %d, child depth %d", parent.Depth(), node.Depth())
		}
		_ = parent.Number()
		_ = parent.LowerBound()
	} else if node.Depth() != 0 {
		h.t.Error("non-root focus node has no parent")
	}
}

func TestFocusNodeAndParentUsableInCallback(t *testing.T) {
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model.Add(NewEventhdlr(liveFocusAndParent{t: t}).Name("live-focus"))
	model.Solve()
}

type lowerBoundNodesel struct{}

func (lowerBoundNodesel) Select(model Model) *Node { return model.BestNode() }

func (lowerBoundNodesel) Comp(node1, node2 Node) int {
	switch {
	case node1.LowerBound() < node2.LowerBound():
		return -1
	case node1.LowerBound() > node2.LowerBound():
		return 1
	default:
		return 0
	}
}

func TestNodeselCompReadsLowerBound(t *testing.T) {
	solve := func(custom bool) (Status, float64) {
		model := MinimalModel().HideOutput()
		model = mustRead(t, model, testFile("p0201.mps"))
		if custom {
			model.Add(NewNodesel(lowerBoundNodesel{}).Name("lb-nodesel").Desc("orders by lower bound"))
		}
		solved := model.Solve()
		status, obj := solved.Status(), solved.ObjVal()
		solved.Free()
		return status, obj
	}
	wantStatus, wantObj := solve(false)
	gotStatus, gotObj := solve(true)
	if gotStatus != wantStatus {
		t.Fatalf("status %v, want %v", gotStatus, wantStatus)
	}
	if gotObj != wantObj {
		t.Fatalf("objective %v, want %v", gotObj, wantObj)
	}
}

// copyRetainNodes stores focus nodes inside a Copyable handler running in a
// concurrent worker and, on a later callback of the same copy, checks that
// an earlier handle is rejected once SCIP deleted that node.
type copyRetainNodes struct {
	mu      sync.Mutex
	nodes   []Node
	sawDead *atomic.Bool
	events  *atomic.Int32
}

func (h *copyRetainNodes) GetEventMask() EventMask { return EventMaskNodeFocused }

func (h *copyRetainNodes) Execute(model Model, _ EventhdlrPlugin, _ Event) {
	h.events.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	// The root stays live until the worker finishes, so scan every earlier
	// handle: a cut-off or finished subtree node is deleted while later
	// nodes are still being focused.
	for _, n := range h.nodes {
		if _, err := n.TryDepth(); err != nil {
			var e *Error
			if errors.As(err, &e) && e.Retcode == RetcodeInvalidCall && e.Detail == "node was deleted" {
				h.sawDead.Store(true)
				break
			}
		}
	}
	h.nodes = append(h.nodes, model.FocusNode())
}

func (h *copyRetainNodes) Copy() any {
	return &copyRetainNodes{sawDead: h.sawDead, events: h.events}
}

func TestRetainedNodeRejectedInConcurrentWorker(t *testing.T) {
	h := &copyRetainNodes{sawDead: new(atomic.Bool), events: new(atomic.Int32)}
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model.IncludeEventhdlr("copy-retain", "", h)
	model, err := model.SetIntParam("parallel/maxnthreads", 2)
	if err != nil {
		t.Fatal(err)
	}
	solved := model.SolveConcurrent()
	defer solved.Free()
	if h.events.Load() == 0 {
		t.Fatal("copyable handler never ran")
	}
	if !h.sawDead.Load() {
		t.Fatal("retained node in a concurrent worker was not reported deleted")
	}
}

func TestNodeTombstonesPurgedAfterFreeTransform(t *testing.T) {
	h := &retainFocusNodes{}
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model.Add(NewEventhdlr(h).Name("retain-purge"))
	solved := model.Solve()
	if deadNodeCount(solved.scip.raw) == 0 {
		t.Fatal("expected tombstones after a solve that deleted nodes")
	}
	raw := solved.scip.raw
	solved = solved.FreeTransform()
	if n := deadNodeCount(raw); n != 0 {
		t.Fatalf("tombstones after FreeTransform: %d, want 0", n)
	}
	solved.Free()
	if n := deadNodeCount(raw); n != 0 {
		t.Fatalf("tombstones after Free: %d, want 0", n)
	}
}

// nodeDeleteCover records NODEFOCUSED, NODEINFEASIBLE and NODEDELETE so the
// suite can check whether SCIP reports every free, including cut-off nodes
// and nodes dropped at a restart.
type nodeDeleteCover struct {
	mu         sync.Mutex
	focused    map[uintptr]int64
	deleted    map[uintptr]int
	infeasible map[uintptr]bool
	nFocus     int
	nDelete    int
	nInfeas    int
}

func newNodeDeleteCover() *nodeDeleteCover {
	return &nodeDeleteCover{
		focused:    make(map[uintptr]int64),
		deleted:    make(map[uintptr]int),
		infeasible: make(map[uintptr]bool),
	}
}

func (h *nodeDeleteCover) GetEventMask() EventMask {
	return EventMaskNodeFocused | EventMaskNodeInfeasible | EventMaskNodeDelete
}

func (h *nodeDeleteCover) Execute(model Model, _ EventhdlrPlugin, event Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case event.EventType().Matches(EventMaskNodeDelete):
		raw := uintptr(unsafe.Pointer(eventNodeRaw(event)))
		h.deleted[raw]++
		h.nDelete++
	case event.EventType().Matches(EventMaskNodeFocused):
		n := model.FocusNode()
		h.focused[uintptr(unsafe.Pointer(n.raw))] = int64(n.Number())
		h.nFocus++
	case event.EventType().Matches(EventMaskNodeInfeasible):
		n := model.FocusNode()
		h.infeasible[uintptr(unsafe.Pointer(n.raw))] = true
		h.nInfeas++
	}
}

func TestNodeDeleteCoversFreesDuringSolving(t *testing.T) {
	h := newNodeDeleteCover()
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model.Add(NewEventhdlr(h).Name("delete-cover"))
	solved := model.Solve()
	defer solved.Free()

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nFocus <= 50 || h.nDelete == 0 || h.nInfeas == 0 {
		t.Fatalf("focus=%d delete=%d infeas=%d", h.nFocus, h.nDelete, h.nInfeas)
	}

	var missingFocus, missingCutoff int
	for ptr := range h.focused {
		if h.deleted[ptr] == 0 {
			missingFocus++
		}
	}
	for ptr := range h.infeasible {
		if h.deleted[ptr] == 0 {
			missingCutoff++
		}
	}
	t.Logf("focus=%d delete=%d infeas=%d missingFocus=%d missingCutoff=%d",
		h.nFocus, h.nDelete, h.nInfeas, missingFocus, missingCutoff)
	if missingFocus != 0 {
		t.Errorf("%d focused nodes were not reported by NODEDELETE after a completed solve", missingFocus)
	}
	if missingCutoff != 0 {
		t.Errorf("%d cut-off nodes were not reported by NODEDELETE", missingCutoff)
	}
}

func TestNodeDeleteDuringIncompleteSearch(t *testing.T) {
	h := newNodeDeleteCover()
	model := MinimalModel().HideOutput()
	model = mustRead(t, model, testFile("p0201.mps"))
	model, err := model.SetLongintParam("limits/nodes", 40)
	if err != nil {
		t.Fatal(err)
	}
	model.Add(NewEventhdlr(h).Name("delete-incomplete"))
	solved := model.Solve()
	defer solved.Free()

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nDelete == 0 {
		t.Fatal("expected NODEDELETE for nodes SCIP freed during an incomplete search")
	}
	open := map[uintptr]bool{}
	for _, n := range solved.Leaves() {
		open[uintptr(unsafe.Pointer(n.raw))] = true
	}
	for _, n := range solved.Children() {
		open[uintptr(unsafe.Pointer(n.raw))] = true
	}
	for _, n := range solved.Siblings() {
		open[uintptr(unsafe.Pointer(n.raw))] = true
	}
	if focus, err := solved.TryFocusNode(); err == nil {
		open[uintptr(unsafe.Pointer(focus.raw))] = true
		if parent, ok := focus.Parent(); ok {
			open[uintptr(unsafe.Pointer(parent.raw))] = true
		}
	}
	var missingCutoff int
	for ptr := range h.infeasible {
		if h.deleted[ptr] == 0 && !open[ptr] {
			missingCutoff++
		}
	}
	t.Logf("incomplete focus=%d delete=%d infeas=%d open=%d missingCutoff=%d",
		h.nFocus, h.nDelete, h.nInfeas, len(open), missingCutoff)
	if missingCutoff != 0 {
		t.Errorf("%d cut-off nodes were neither still open nor reported by NODEDELETE", missingCutoff)
	}
}

func TestNodeDeleteCoversRestartFrees(t *testing.T) {
	h := newNodeDeleteCover()
	model := NewModel().HideOutput().IncludeDefaultPlugins()
	model = mustRead(t, model, testFile("p0201.mps"))
	model, err := model.SetIntParam("conflict/restartnum", 1)
	if err != nil {
		t.Fatal(err)
	}
	model, err = model.SetIntParam("limits/restarts", 2)
	if err != nil {
		t.Fatal(err)
	}
	model.Add(NewEventhdlr(h).Name("delete-restart"))
	solved := model.Solve()
	defer solved.Free()

	if nRestarts(solved) == 0 {
		t.Fatal("expected at least one restart")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t.Logf("restarts=%d focus=%d delete=%d", nRestarts(solved), h.nFocus, h.nDelete)
	if h.nDelete == 0 {
		t.Fatal("NODEDELETE never fired across a restart")
	}
	var missing int
	for ptr := range h.focused {
		if h.deleted[ptr] == 0 {
			// The last run may stop on the restart limit with its current
			// focus node still in the tree.
			missing++
		}
	}
	if missing > 1 {
		t.Errorf("%d focused nodes across a restart were not reported by NODEDELETE", missing)
	}
}
