package scip

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type countingEventHdlr struct {
	mu      sync.Mutex
	counter int
}

func (h *countingEventHdlr) GetEventMask() EventMask {
	return EventMaskLpEvent | EventMaskNodeEvent
}

func (h *countingEventHdlr) Execute(_ Model, _ EventhdlrPlugin, _ Event) {
	h.mu.Lock()
	h.counter++
	h.mu.Unlock()
}

type maskEventHdlr struct{ mask EventMask }

func (h maskEventHdlr) GetEventMask() EventMask { return h.mask }

func (maskEventHdlr) Execute(Model, EventhdlrPlugin, Event) {}

func TestIncludeEventhdlrRejectsNonGlobalMask(t *testing.T) {
	model := testModel(t).HideOutput().CreateProb("mask")
	err := model.TryIncludeEventhdlr("badmask", "", maskEventHdlr{EventMaskBoundTightened})
	e := asError(t, err)
	if e.Op != "IncludeEventhdlr" || !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("include with bound bits = %+v, want IncludeEventhdlr RetcodeInvalidData", e)
	}
	if !strings.Contains(e.Detail, "EventMaskBoundTightened") {
		t.Fatalf("detail %q does not name EventMaskBoundTightened", e.Detail)
	}
}

func TestIncludeEventhdlrAcceptsGlobalAndDisabledMasks(t *testing.T) {
	model := testModel(t).HideOutput().CreateProb("mask")
	if err := model.TryIncludeEventhdlr("global", "", maskEventHdlr{EventMaskNodeFocused | EventMaskBestSolFound}); err != nil {
		t.Fatalf("include with global mask: %v", err)
	}
	if err := model.TryIncludeEventhdlr("disabled", "", maskEventHdlr{EventMaskDisabled}); err != nil {
		t.Fatalf("include with EventMaskDisabled: %v", err)
	}
}

func TestEventMaskStringRoundTripsCombinedConstants(t *testing.T) {
	names := map[string]EventMask{
		"EventMaskDisabled":        EventMaskDisabled,
		"EventMaskVarAdded":        EventMaskVarAdded,
		"EventMaskVarDeleted":      EventMaskVarDeleted,
		"EventMaskVarFixed":        EventMaskVarFixed,
		"EventMaskVarUnlocked":     EventMaskVarUnlocked,
		"EventMaskObjChanged":      EventMaskObjChanged,
		"EventMaskGlbChanged":      EventMaskGlbChanged,
		"EventMaskGubChanged":      EventMaskGubChanged,
		"EventMaskLbTightened":     EventMaskLbTightened,
		"EventMaskLbRelaxed":       EventMaskLbRelaxed,
		"EventMaskUbTightened":     EventMaskUbTightened,
		"EventMaskUbRelaxed":       EventMaskUbRelaxed,
		"EventMaskGholeAdded":      EventMaskGholeAdded,
		"EventMaskGholeRemoved":    EventMaskGholeRemoved,
		"EventMaskLholeAdded":      EventMaskLholeAdded,
		"EventMaskLholeRemoved":    EventMaskLholeRemoved,
		"EventMaskImplAdded":       EventMaskImplAdded,
		"EventMaskTypeChanged":     EventMaskTypeChanged,
		"EventMaskImplTypeChanged": EventMaskImplTypeChanged,
		"EventMaskPresolveRound":   EventMaskPresolveRound,
		"EventMaskNodeFocused":     EventMaskNodeFocused,
		"EventMaskNodeFeasible":    EventMaskNodeFeasible,
		"EventMaskNodeInfeasible":  EventMaskNodeInfeasible,
		"EventMaskNodeBranched":    EventMaskNodeBranched,
		"EventMaskNodeDelete":      EventMaskNodeDelete,
		"EventMaskDualBoundImpr":   EventMaskDualBoundImpr,
		"EventMaskFirstLpSolved":   EventMaskFirstLpSolved,
		"EventMaskLpSolved":        EventMaskLpSolved,
		"EventMaskPoorSolFound":    EventMaskPoorSolFound,
		"EventMaskBestSolFound":    EventMaskBestSolFound,
		"EventMaskRowAddedSepa":    EventMaskRowAddedSepa,
		"EventMaskRowDeletedSepa":  EventMaskRowDeletedSepa,
		"EventMaskRowAddedLp":      EventMaskRowAddedLp,
		"EventMaskRowDeletedLp":    EventMaskRowDeletedLp,
		"EventMaskRowCoefChanged":  EventMaskRowCoefChanged,
		"EventMaskRowConstChanged": EventMaskRowConstChanged,
		"EventMaskRowSideChanged":  EventMaskRowSideChanged,
		"EventMaskSync":            EventMaskSync,
		"EventMaskGbdChanged":      EventMaskGbdChanged,
		"EventMaskLbChanged":       EventMaskLbChanged,
		"EventMaskUbChanged":       EventMaskUbChanged,
		"EventMaskBoundTightened":  EventMaskBoundTightened,
		"EventMaskBoundRelaxed":    EventMaskBoundRelaxed,
		"EventMaskBoundChanged":    EventMaskBoundChanged,
		"EventMaskGholeChanged":    EventMaskGholeChanged,
		"EventMaskLholeChanged":    EventMaskLholeChanged,
		"EventMaskHoleChanged":     EventMaskHoleChanged,
		"EventMaskDomChanged":      EventMaskDomChanged,
		"EventMaskVarChanged":      EventMaskVarChanged,
		"EventMaskVarEvent":        EventMaskVarEvent,
		"EventMaskNodeSolved":      EventMaskNodeSolved,
		"EventMaskNodeEvent":       EventMaskNodeEvent,
		"EventMaskLpEvent":         EventMaskLpEvent,
		"EventMaskSolFound":        EventMaskSolFound,
		"EventMaskSolEvent":        EventMaskSolEvent,
		"EventMaskRowChanged":      EventMaskRowChanged,
		"EventMaskRowEvent":        EventMaskRowEvent,
		"EventMaskGlobal":          EventMaskGlobal,
	}
	combined := []EventMask{
		EventMaskDisabled,
		EventMaskGbdChanged,
		EventMaskLbChanged,
		EventMaskUbChanged,
		EventMaskBoundTightened,
		EventMaskBoundRelaxed,
		EventMaskBoundChanged,
		EventMaskGholeChanged,
		EventMaskLholeChanged,
		EventMaskHoleChanged,
		EventMaskDomChanged,
		EventMaskVarChanged,
		EventMaskVarEvent,
		EventMaskNodeSolved,
		EventMaskNodeEvent,
		EventMaskLpEvent,
		EventMaskSolFound,
		EventMaskSolEvent,
		EventMaskRowChanged,
		EventMaskRowEvent,
		EventMaskGlobal,
		EventMaskNodeFocused | EventMaskBestSolFound,
		EventMaskLpEvent | EventMaskNodeEvent,
	}
	for _, m := range combined {
		s := m.String()
		var got EventMask
		if s != "EventMaskDisabled" {
			for _, part := range strings.Split(s, " | ") {
				bit, ok := names[part]
				if !ok {
					t.Fatalf("%#x String() = %q, unknown name %q", uint64(m), s, part)
				}
				got |= bit
			}
		}
		if got != m {
			t.Fatalf("%#x String() = %q round-trips to %#x", uint64(m), s, uint64(got))
		}
	}
}

func TestEventhdlr(t *testing.T) {
	h := &countingEventHdlr{}
	model := mustRead(t, testModel(t).
		HideOutput().
		IncludeDefaultPlugins(), testFile("simple.lp"))
	model.Add(NewEventhdlr(h).Name("CountingEventHdlr"))
	model.Solve()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.counter <= 1 {
		t.Fatalf("event handler ran %d times", h.counter)
	}
}

type internalSCIPEventHdlrTester struct{ t *testing.T }

func (internalSCIPEventHdlrTester) GetEventMask() EventMask {
	return EventMaskLpEvent | EventMaskNodeEvent
}

func (h internalSCIPEventHdlrTester) Execute(_ Model, eventhdlr EventhdlrPlugin, event Event) {
	if !(EventMaskLpEvent | EventMaskNodeEvent).Matches(event.EventType()) {
		h.t.Error("unexpected event type")
	}
	if eventhdlr.Name() != "InternalSCIPEventHdlrTester" {
		h.t.Errorf("handler name %q", eventhdlr.Name())
	}
	if _, ok := event.Var(); ok {
		h.t.Error("expected no variable for LP/node event")
	}
	if _, ok := event.Row(); ok {
		h.t.Error("expected no row for LP/node event")
	}
}

func TestInternalEventhdlr(t *testing.T) {
	model := mustRead(t, testModel(t).
		HideOutput().
		IncludeDefaultPlugins(), testFile("simple.lp"))
	model.Add(NewEventhdlr(internalSCIPEventHdlrTester{t: t}).Name("InternalSCIPEventHdlrTester"))
	model.Solve()
}

func branchingCatchModel(t *testing.T) (Model, Variable, Variable) {
	t.Helper()
	model := testMinimalModel(t).HideOutput().Maximize()
	x := model.AddVar(0, 1, 1, "x", VarTypeBinary)
	y := model.AddVar(0, 1, 1, "y", VarTypeBinary)
	model.AddCons([]Variable{x, y}, []float64{1, 1}, NegInfinity, 1.5, "cap")
	return model, x, y
}

// boundCatchHdlr catches bound-tightening events on every transformed
// variable from the first node event.
type boundCatchHdlr struct {
	caught     bool
	boundHits  int
	liveTrans  bool
	dropAfter  int
	dropped    bool
	afterDrop  int
	orig       Variable
	origErr    error
	globalErr  error
	strayErr   error
	stageErr   error
	leaveCatch bool
}

func (h *boundCatchHdlr) GetEventMask() EventMask {
	// Global catch only; bound events arrive through CatchVarEvent.
	return EventMaskNodeFocused
}

func (h *boundCatchHdlr) Execute(model Model, hdlr EventhdlrPlugin, event Event) {
	switch {
	case event.EventType().Matches(EventMaskNodeFocused):
		if h.dropAfter > 0 && h.caught && h.boundHits > 0 && !h.dropped {
			for _, v := range model.Vars() {
				hdlr.DropVarEvent(v, EventMaskBoundTightened)
			}
			h.dropped = true
			return
		}
		if h.caught {
			return
		}
		h.caught = true
		if h.orig.Inner() != nil {
			h.origErr = hdlr.TryCatchVarEvent(h.orig, EventMaskBoundTightened)
		}
		if vars := model.Vars(); len(vars) > 0 {
			h.globalErr = hdlr.TryCatchVarEvent(vars[0], EventMaskNodeFocused)
			h.strayErr = hdlr.TryCatchVarEvent(vars[0], EventMaskBoundTightened|EventMaskNodeFocused)
		}
		for _, v := range model.Vars() {
			hdlr.CatchVarEvent(v, EventMaskBoundTightened)
		}
	case event.EventType().Matches(EventMaskBoundTightened):
		if h.dropped {
			h.afterDrop++
			return
		}
		h.boundHits++
		if v, ok := event.Var(); ok && v.IsTransformed() {
			_ = v.Name()
			h.liveTrans = true
		}
	}
}

func TestCatchVarEventDeliversBoundEvents(t *testing.T) {
	h := &boundCatchHdlr{}
	model, _, _ := branchingCatchModel(t)
	model.Add(NewEventhdlr(h).Name("boundcatch"))
	model.Solve()
	if h.boundHits < 1 {
		t.Fatalf("got %d bound events, want at least one", h.boundHits)
	}
	if !h.liveTrans {
		t.Fatal("Event.Var did not return a live transformed variable")
	}
}

func TestDropVarEventStopsDelivery(t *testing.T) {
	h := &boundCatchHdlr{dropAfter: 1}
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("gen-ip054.mps"))
	model, err := model.SetLongintParam("limits/nodes", 40)
	if err != nil {
		t.Fatal(err)
	}
	model.Add(NewEventhdlr(h).Name("bounddrop"))
	model.Solve()
	if !h.dropped {
		t.Fatal("handler never dropped its catches")
	}
	if h.afterDrop != 0 {
		t.Fatalf("got %d bound events after DropVarEvent, want 0", h.afterDrop)
	}
}

type nativeCatchHdlr struct {
	err error
}

func (h *nativeCatchHdlr) GetEventMask() EventMask { return EventMaskNodeFocused }

func (h *nativeCatchHdlr) Execute(model Model, _ EventhdlrPlugin, event Event) {
	if !event.EventType().Matches(EventMaskNodeFocused) || h.err != nil {
		return
	}
	native, ok := model.FindEventhdlr("linear")
	if !ok {
		h.err = errors.New("linear event handler missing")
		return
	}
	vars := model.Vars()
	if len(vars) == 0 {
		h.err = errors.New("no transformed variables")
		return
	}
	h.err = native.TryCatchVarEvent(vars[0], EventMaskBoundTightened)
}

func TestCatchVarEventRejectsNativeHandler(t *testing.T) {
	h := &nativeCatchHdlr{}
	model, _, _ := branchingCatchModel(t)
	model.Add(NewEventhdlr(h).Name("nativereject"))
	model.Solve()
	if h.err == nil || !errors.Is(h.err, RetcodeInvalidData) {
		t.Fatalf("native handler catch = %v, want RetcodeInvalidData", h.err)
	}
	if e := asError(t, h.err); e.Detail != "native event handler; catch events only on a Go handler" {
		t.Fatalf("native handler detail %q", e.Detail)
	}
}

func TestCatchVarEventRejectsOriginalAndGlobalMask(t *testing.T) {
	model, x, _ := branchingCatchModel(t)
	h := &boundCatchHdlr{orig: x}
	model.Add(NewEventhdlr(h).Name("boundreject"))
	model.Solve()

	if h.origErr == nil || !errors.Is(h.origErr, RetcodeInvalidData) {
		t.Fatalf("original variable catch = %v, want RetcodeInvalidData", h.origErr)
	}
	if e := asError(t, h.origErr); e.Detail != "original variable; use the transformed handle" {
		t.Fatalf("original variable detail %q", e.Detail)
	}
	if h.globalErr == nil || !errors.Is(h.globalErr, RetcodeInvalidData) {
		t.Fatalf("global-only mask catch = %v, want RetcodeInvalidData", h.globalErr)
	}
	if h.strayErr == nil || !errors.Is(h.strayErr, RetcodeInvalidData) {
		t.Fatalf("stray-bit mask catch = %v, want RetcodeInvalidData", h.strayErr)
	}

	model = model.FreeTransform()
	plugin, ok := model.FindEventhdlr("boundreject")
	if !ok {
		t.Fatal("handler missing after FreeTransform")
	}
	err := plugin.TryCatchVarEvent(x, EventMaskBoundTightened)
	if err == nil || !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("Problem-stage catch = %v, want RetcodeInvalidCall", err)
	}
}

func TestOutstandingCatchesDroppedAtExitsol(t *testing.T) {
	h := &boundCatchHdlr{leaveCatch: true}
	model, _, _ := branchingCatchModel(t)
	model.Add(NewEventhdlr(h).Name("boundleave"))
	model.Solve()
	if !h.caught {
		t.Fatal("handler never caught variable events")
	}
	model = model.FreeTransform()
	model.Solve()
}

type rowCatchHdlr struct {
	caughtRows atomic.Int32
	rowEvents  atomic.Int32
	seenRow    atomic.Bool
}

func (h *rowCatchHdlr) GetEventMask() EventMask {
	return EventMaskLpSolved
}

func (h *rowCatchHdlr) Execute(model Model, hdlr EventhdlrPlugin, event Event) {
	if event.EventType().Matches(EventMaskRowChanged) {
		h.rowEvents.Add(1)
		if r, ok := event.Row(); ok {
			_ = r.Name()
			h.seenRow.Store(true)
		}
		return
	}
	if !event.EventType().Matches(EventMaskLpSolved) {
		return
	}
	for _, v := range model.Vars() {
		col, ok := v.Col()
		if !ok {
			continue
		}
		for _, r := range col.Rows() {
			if err := hdlr.TryCatchRowEvent(r, EventMaskRowChanged); err == nil {
				h.caughtRows.Add(1)
			}
		}
	}
}

type agingCutSeparator struct{}

func (agingCutSeparator) ExecuteLP(model Model, sep SeparatorPlugin) SeparationResult {
	vars := model.Vars()
	if len(vars) == 0 {
		return SeparationResultDidNotRun
	}
	row := NewRow().
		Name("aging-cut").
		Le(1).
		Local(true).
		Modifiable(false).
		Removable(true).
		Source(SourceSeparator(sep)).
		AddTo(model)
	row.SetCoeff(vars[0], 1)
	model.AddCut(row, false)
	return SeparationResultSeparated
}

func TestRowCatchSurvivesRowFreeAndExitsol(t *testing.T) {
	h := &rowCatchHdlr{}
	model := testMinimalModel(t).HideOutput().Maximize()
	model = model.SetSeparating(ParamSettingDefault)
	x := model.AddVar(0, 1, 1, "x", VarTypeBinary)
	y := model.AddVar(0, 1, 1, "y", VarTypeBinary)
	z := model.AddVar(0, 1, 1, "z", VarTypeBinary)
	model.AddCons([]Variable{x, y, z}, []float64{1, 1, 1}, NegInfinity, 2.5, "cap")
	model.Add(NewSeparator(agingCutSeparator{}).Name("agingcuts").Freq(1))
	model.Add(NewEventhdlr(h).Name("rowcatch"))
	model, err := model.SetLongintParam("limits/nodes", 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.TrySolve(); err != nil {
		t.Fatalf("solve with outstanding row catches: %v", err)
	}
	if h.caughtRows.Load() == 0 {
		t.Fatal("handler never caught a row event")
	}
}

type copyCatchHdlr struct {
	caught bool
}

func (h *copyCatchHdlr) GetEventMask() EventMask { return EventMaskNodeFocused }

func (h *copyCatchHdlr) Execute(model Model, hdlr EventhdlrPlugin, event Event) {
	if !event.EventType().Matches(EventMaskNodeFocused) || h.caught {
		return
	}
	h.caught = true
	for _, v := range model.Vars() {
		hdlr.CatchVarEvent(v, EventMaskBoundTightened)
	}
}

func (h *copyCatchHdlr) Copy() any { return &copyCatchHdlr{} }

func TestCopyableHandlerRetainedCatchesConcurrent(t *testing.T) {
	h := &copyCatchHdlr{}
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("gen-ip054.mps"))
	model.Add(NewEventhdlr(h).Name("copycatch"))
	model, err := model.SetIntParam("parallel/maxnthreads", 2)
	if err != nil {
		t.Fatal(err)
	}
	model, err = model.SetLongintParam("limits/nodes", 30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.TrySolveConcurrent(); err != nil {
		t.Fatalf("concurrent solve with retained catches: %v", err)
	}
}

// restartCatchHdlr follows the documented !caught pattern: it subscribes
// to every transformed variable on the first node event and never
// re-registers. After an internal SCIP restart it records whether bound
// events still arrive and whether DropVarEvent still finds the catch.
type restartCatchHdlr struct {
	caught           bool
	boundBefore      int
	boundAfter       int
	sawRestart       bool
	dropAfterRestart error
	droppedAfter     bool
	caughtRows       int
	rowEventsAfter   int
}

func (h *restartCatchHdlr) GetEventMask() EventMask {
	return EventMaskNodeFocused | EventMaskLpSolved
}

func (h *restartCatchHdlr) Execute(model Model, hdlr EventhdlrPlugin, event Event) {
	if nRestarts(model) > 0 {
		h.sawRestart = true
	}
	switch {
	case event.EventType().Matches(EventMaskBoundTightened):
		if h.sawRestart {
			h.boundAfter++
		} else {
			h.boundBefore++
		}
	case event.EventType().Matches(EventMaskRowChanged):
		if h.sawRestart {
			h.rowEventsAfter++
		}
	case event.EventType().Matches(EventMaskLpSolved):
		for _, v := range model.Vars() {
			col, ok := v.Col()
			if !ok {
				continue
			}
			for _, r := range col.Rows() {
				if err := hdlr.TryCatchRowEvent(r, EventMaskRowChanged); err == nil {
					h.caughtRows++
				}
			}
		}
	case event.EventType().Matches(EventMaskNodeFocused):
		if h.sawRestart && h.caught && !h.droppedAfter {
			vars := model.Vars()
			if len(vars) > 0 {
				h.dropAfterRestart = hdlr.TryDropVarEvent(vars[0], EventMaskBoundTightened)
				h.droppedAfter = true
			}
			return
		}
		if h.caught {
			return
		}
		h.caught = true
		for _, v := range model.Vars() {
			hdlr.CatchVarEvent(v, EventMaskBoundTightened)
		}
	}
}

func TestVarCatchesSurviveInternalRestart(t *testing.T) {
	h := &restartCatchHdlr{}
	model := testModel(t).HideOutput().IncludeDefaultPlugins()
	model = mustRead(t, model, testFile("p0201.mps"))
	model, err := model.SetIntParam("conflict/restartnum", 1)
	if err != nil {
		t.Fatal(err)
	}
	model, err = model.SetIntParam("limits/restarts", 2)
	if err != nil {
		t.Fatal(err)
	}
	model.Add(NewEventhdlr(h).Name("restartcatch"))
	if _, err := model.TrySolve(); err != nil {
		t.Fatalf("solve with catches across restart: %v", err)
	}
	if nRestarts(model) == 0 {
		t.Fatal("expected at least one internal restart")
	}
	if !h.caught {
		t.Fatal("handler never caught variable events")
	}
	if !h.sawRestart {
		t.Fatal("handler never observed a callback after the restart")
	}
	if h.boundAfter < 1 {
		t.Fatalf("got %d bound events after restart, want at least one without re-registering", h.boundAfter)
	}
	if !h.droppedAfter {
		t.Fatal("handler never attempted DropVarEvent after the restart")
	}
	if h.dropAfterRestart != nil {
		t.Fatalf("DropVarEvent after restart: %v", h.dropAfterRestart)
	}
	if h.caughtRows == 0 {
		t.Fatal("handler never caught a row event")
	}

	model = model.FreeTransform()
	if _, err := model.TrySolve(); err != nil {
		t.Fatalf("second solve after FreeTransform: %v", err)
	}
}
