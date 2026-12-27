package scip

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func copySCIP(t *testing.T, source, target Model) {
	t.Helper()
	if _, err := source.scip.copyTo(target.scip); err != nil {
		t.Fatalf("SCIPcopy: %v", err)
	}
}

type mappingConshdlr struct {
	vars      []Variable
	copies    *atomic.Int32
	lookups   *atomic.Int32
	mapped    *atomic.Int32
	missing   *atomic.Int32
	sawTName  *atomic.Bool
	sawOrig   *atomic.Bool
	lastErr   *atomic.Value
	mu        sync.Mutex
	copyNames []string
}

func (h *mappingConshdlr) Copy() any {
	if h.copies != nil {
		h.copies.Add(1)
	}
	return &mappingConshdlr{
		vars:     h.vars,
		copies:   h.copies,
		lookups:  h.lookups,
		mapped:   h.mapped,
		missing:  h.missing,
		sawTName: h.sawTName,
		sawOrig:  h.sawOrig,
		lastErr:  h.lastErr,
	}
}

func (h *mappingConshdlr) Check(model Model, _ ConshdlrPlugin, _ Solution) bool {
	h.mapVars(model)
	return true
}

func (h *mappingConshdlr) Enforce(model Model, _ ConshdlrPlugin) ConshdlrResult {
	h.mapVars(model)
	return ConshdlrResultFeasible
}

func (h *mappingConshdlr) mapVars(model Model) {
	if len(h.vars) == 0 {
		return
	}
	for _, parent := range h.vars {
		if h.lookups != nil {
			h.lookups.Add(1)
		}
		v, ok, err := model.TryVarCopyOf(parent)
		if err != nil {
			if h.lastErr != nil {
				h.lastErr.Store(err)
			}
			continue
		}
		if !ok {
			if h.missing != nil {
				h.missing.Add(1)
			}
			continue
		}
		if h.mapped != nil {
			h.mapped.Add(1)
		}
		if h.sawTName != nil && len(v.Name()) >= 2 && v.Name()[:2] == "t_" {
			h.sawTName.Store(true)
		}
		if h.sawOrig != nil && parent.Name() == v.Name() {
			h.sawOrig.Store(true)
		}
		h.mu.Lock()
		h.copyNames = append(h.copyNames, v.Name())
		h.mu.Unlock()
	}
}

func TestVarCopyOfLookupOnCopiedProblem(t *testing.T) {
	source := createTestModel(t)
	x1, x2 := source.Vars()[0], source.Vars()[1]
	h := &mappingConshdlr{vars: []Variable{x1, x2}, lookups: new(atomic.Int32), mapped: new(atomic.Int32), sawTName: new(atomic.Bool)}
	source.IncludeConshdlr("mapcons", "", -1, -1, h)

	solved := source.Solve()
	if solved.Stage() != StageSolved {
		t.Fatalf("source stage %v", solved.Stage())
	}
	trans, ok := x1.Transformed()
	if !ok {
		t.Fatal("expected transformed parent variable")
	}
	if trans.Name() != "t_"+x1.Name() {
		t.Fatalf("SCIP 10 transformed name %q, want t_%s", trans.Name(), x1.Name())
	}

	target := testModel(t).HideOutput()
	copySCIP(t, solved, target)
	if target.Stage() != StageProblem {
		t.Fatalf("copy stage %v, want Problem", target.Stage())
	}
	// LNS/concurrent copies are made from the transformed problem, so the
	// copy's original variables keep the t_ names.
	foundT := false
	for _, v := range target.Vars() {
		if v.Name() == trans.Name() {
			foundT = true
		}
		if v.Name() == x1.Name() {
			t.Fatalf("copy kept original name %q; expected transformed name %q", v.Name(), trans.Name())
		}
	}
	if !foundT {
		t.Fatalf("copy is missing transformed name %q", trans.Name())
	}

	copyModel := Model{scip: callbackScip(target.scip.raw)}
	if err := setCopyParent(target.scip.raw, source.scip.raw); err != nil {
		t.Fatal(err)
	}
	defer forgetCopy(target.scip.raw)

	if _, _, err := copyModel.TryVarCopyOf(x1); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("VarCopyOf in Problem: %v", err)
	}

	target = target.Solve()
	copyModel = Model{scip: callbackScip(target.scip.raw)}
	got, ok, err := copyModel.TryVarCopyOf(x1)
	if err != nil || !ok {
		t.Fatalf("TryVarCopyOf original handle: %v %v", ok, err)
	}
	if !got.IsTransformed() {
		t.Fatal("VarCopyOf must return the copy's transformed variable")
	}
	if got.Name() != "t_"+trans.Name() {
		t.Fatalf("copy transformed name %q, want t_%s", got.Name(), trans.Name())
	}

	got2, ok := copyModel.VarCopyOf(trans)
	if !ok {
		t.Fatal("VarCopyOf transformed parent handle missed")
	}
	if got2.Name() != got.Name() {
		t.Fatalf("transformed parent mapped to %q, original mapped to %q", got2.Name(), got.Name())
	}
}

func TestVarCopyOfOriginalNameFallback(t *testing.T) {
	source := createTestModel(t)
	x1 := source.Vars()[0]
	target := testModel(t).HideOutput().IncludeDefaultPlugins().CreateProb("copy")
	if err := setCopyParent(target.scip.raw, source.scip.raw); err != nil {
		t.Fatal(err)
	}
	defer forgetCopy(target.scip.raw)
	copied := target.AddVar(0, Infinity, 3, x1.Name(), VarTypeInteger)
	target.AddVar(0, Infinity, 4, "x2", VarTypeInteger)
	target.AddCons([]Variable{copied, target.Vars()[1]}, []float64{2, 1}, NegInfinity, 100, "c1")
	target = target.Solve()

	copyModel := Model{scip: callbackScip(target.scip.raw)}
	got, ok, err := copyModel.TryVarCopyOf(x1)
	if err != nil || !ok {
		t.Fatalf("original-name fallback: ok=%v err=%v", ok, err)
	}
	if got.Name() != "t_"+x1.Name() {
		t.Fatalf("got %q, want t_%s", got.Name(), x1.Name())
	}
}

func TestVarCopyOfMissingVariable(t *testing.T) {
	source := createTestModel(t)
	x1 := source.Vars()[0]
	target := testModel(t).HideOutput().IncludeDefaultPlugins().CreateProb("copy")
	if err := setCopyParent(target.scip.raw, source.scip.raw); err != nil {
		t.Fatal(err)
	}
	defer forgetCopy(target.scip.raw)
	y := target.AddVar(0, 1, 1, "other", VarTypeBinary)
	target.AddCons([]Variable{y}, []float64{1}, 0, 1, "c")
	target = target.Solve()

	copyModel := Model{scip: callbackScip(target.scip.raw)}
	got, ok, err := copyModel.TryVarCopyOf(x1)
	if err != nil {
		t.Fatal(err)
	}
	if ok || got.Inner() != nil {
		t.Fatalf("missing variable: ok=%v var=%v", ok, got)
	}
}

func TestVarCopyOfDuplicateNames(t *testing.T) {
	source := testModel(t).HideOutput().IncludeDefaultPlugins().CreateProb("src")
	x := source.AddVar(0, 1, 1, "x", VarTypeBinary)
	source.AddCons([]Variable{x}, []float64{1}, 0, 1, "c")

	target := testModel(t).HideOutput().IncludeDefaultPlugins().CreateProb("copy")
	if err := setCopyParent(target.scip.raw, source.scip.raw); err != nil {
		t.Fatal(err)
	}
	defer forgetCopy(target.scip.raw)
	a := target.AddVar(0, 1, 1, "x", VarTypeBinary)
	target.AddVar(0, 1, 1, "x", VarTypeBinary)
	target.AddCons([]Variable{a}, []float64{1}, 0, 1, "c")
	target = target.Solve()

	copyModel := Model{scip: callbackScip(target.scip.raw)}
	_, _, err := copyModel.TryVarCopyOf(x)
	if !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("duplicate names: %v", err)
	}
	e := asError(t, err)
	if e.Op != "VarCopyOf" || e.Detail == "" {
		t.Fatalf("duplicate error %+v", e)
	}

	// The scan is cached: a second call reports the same error.
	_, _, err = copyModel.TryVarCopyOf(x)
	if !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("cached duplicate names: %v", err)
	}

	target = target.FreeTransform()
	target = target.Solve()
	copyModel = Model{scip: callbackScip(target.scip.raw)}
	_, _, err = copyModel.TryVarCopyOf(x)
	if !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("duplicate names after FreeTransform: %v", err)
	}
}

func TestVarCopyOfStageAndHandleGuards(t *testing.T) {
	source := createTestModel(t)
	x1 := source.Vars()[0]

	if _, _, err := source.TryVarCopyOf(x1); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("Problem stage: %v", err)
	}

	solved := source.Solve()
	got, ok, err := solved.TryVarCopyOf(x1)
	if err != nil || !ok {
		t.Fatalf("root lookup: ok=%v err=%v", ok, err)
	}
	if !got.IsTransformed() {
		t.Fatal("root lookup should return the transformed variable")
	}

	if _, _, err := solved.TryVarCopyOf(Variable{}); !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("zero parent: %v", err)
	}
	if _, _, err := (Model{}).TryVarCopyOf(x1); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("zero model: %v", err)
	}

	other := createTestModel(t).Solve()
	if _, _, err := solved.TryVarCopyOf(other.Vars()[0]); !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("unowned parent: %v", err)
	}

	closed := createTestModel(t)
	closedVar := closed.Vars()[0]
	closed.Free()
	if _, _, err := solved.TryVarCopyOf(closedVar); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("closed parent: %v", err)
	}

	solved.Free()
	expectErrorPanic(t, "VarCopyOf on freed model", RetcodeInvalidCall, func() { solved.VarCopyOf(x1) })
}

type cacheBumpHeur struct {
	parent    Variable
	collide   string
	firstOK   *atomic.Bool
	secondErr *atomic.Value
	ran       *atomic.Bool
}

func (h *cacheBumpHeur) Copy() any { return h }

func (h *cacheBumpHeur) Execute(model Model, _ HeuristicPlugin, _ HeurTiming, _ bool) HeurResult {
	if h.ran.Swap(true) {
		return HeurResultDidNotRun
	}
	bumpVarCopyCache(model, h.parent, h.collide, false, h.firstOK, h.secondErr)
	return HeurResultDidNotRun
}

type cacheBumpPricer struct {
	parent    Variable
	collide   string
	firstOK   *atomic.Bool
	secondErr *atomic.Value
	ran       *atomic.Bool
}

func (p *cacheBumpPricer) GenerateColumns(model Model, _ PricerPlugin, _ bool) PricerResult {
	if p.ran.Swap(true) {
		return PricerResult{State: PricerResultStateNoColumns}
	}
	bumpVarCopyCache(model, p.parent, p.collide, true, p.firstOK, p.secondErr)
	return PricerResult{State: PricerResultStateNoColumns}
}

func bumpVarCopyCache(model Model, parent Variable, collide string, priced bool, firstOK *atomic.Bool, secondErr *atomic.Value) {
	_, ok, err := model.TryVarCopyOf(parent)
	if err != nil {
		secondErr.Store(err)
		return
	}
	if ok {
		firstOK.Store(true)
	}
	if priced {
		model.AddPricedVar(0, 1, 0, collide, VarTypeBinary)
	} else {
		model.AddVar(0, 1, 0, collide, VarTypeBinary)
	}
	_, _, err = model.TryVarCopyOf(parent)
	if err != nil {
		secondErr.Store(err)
	}
}

func TestVarCopyOfInvalidatesCacheAfterAddVar(t *testing.T) {
	h := &cacheBumpHeur{firstOK: new(atomic.Bool), secondErr: new(atomic.Value), ran: new(atomic.Bool)}
	model := createTestModel(t)
	h.parent = model.Vars()[0]
	h.collide = h.parent.Name()
	model.IncludeHeur("cachebump", "", 1000000, 'c', 1, 0, -1, HeurTimingBeforeNode, false, h)
	model.Solve()
	if !h.ran.Load() {
		t.Fatal("heuristic never ran")
	}
	if !h.firstOK.Load() {
		t.Fatal("first VarCopyOf did not succeed")
	}
	err, _ := h.secondErr.Load().(error)
	if !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("VarCopyOf after colliding AddVar: %v", err)
	}
}

func TestVarCopyOfInvalidatesCacheAfterAddPricedVar(t *testing.T) {
	p := &cacheBumpPricer{firstOK: new(atomic.Bool), secondErr: new(atomic.Value), ran: new(atomic.Bool)}
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("simple.lp"))
	for _, c := range model.Conss() {
		model.SetConsModifiable(c, true)
	}
	p.parent = model.Vars()[0]
	p.collide = p.parent.Name()
	model.Add(NewPricer(p))
	model.Solve()
	if !p.ran.Load() {
		t.Fatal("pricer never ran")
	}
	if !p.firstOK.Load() {
		t.Fatal("first VarCopyOf did not succeed")
	}
	err, _ := p.secondErr.Load().(error)
	if !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("VarCopyOf after colliding AddPricedVar: %v", err)
	}
}

func TestVarCopyOfNestedTransformedCopies(t *testing.T) {
	source := createTestModel(t)
	x1 := source.Vars()[0]
	h := &mappingConshdlr{vars: []Variable{x1}}
	source.IncludeConshdlr("mapcons", "", -1, -1, h)
	solved := source.Solve()

	copy1 := testModel(t).HideOutput()
	copySCIP(t, solved, copy1)
	copy1 = copy1.Solve()
	mid, ok, err := Model{scip: callbackScip(copy1.scip.raw)}.TryVarCopyOf(x1)
	if err != nil || !ok {
		t.Fatalf("copy1 lookup: ok=%v err=%v", ok, err)
	}

	copy2 := testModel(t).HideOutput()
	copySCIP(t, copy1, copy2)
	if copy2.Stage() != StageProblem {
		t.Fatalf("copy2 stage %v", copy2.Stage())
	}
	foundNested := false
	wantOrig := "t_" + mid.Name()
	for _, v := range copy2.Vars() {
		if v.Name() == mid.Name() || v.Name() == wantOrig {
			foundNested = true
		}
	}
	if !foundNested {
		t.Fatalf("nested copy is missing counterpart of %q (looked for %q)", mid.Name(), wantOrig)
	}

	copy2 = copy2.Solve()
	nested := Model{scip: callbackScip(copy2.scip.raw)}
	got, ok, err := nested.TryVarCopyOf(x1)
	if err != nil || !ok {
		t.Fatalf("nested lookup of root variable: ok=%v err=%v", ok, err)
	}
	if !got.IsTransformed() {
		t.Fatal("nested lookup must return the transformed variable")
	}
	if got.Name() != "t_"+mid.Name() && got.Name() != "t_t_"+mid.Name() {
		t.Fatalf("nested copy name %q, mid copy name %q", got.Name(), mid.Name())
	}

	gotMid, ok, err := nested.TryVarCopyOf(mid)
	if err != nil || !ok {
		t.Fatalf("nested lookup of intermediate handle: ok=%v err=%v", ok, err)
	}
	if gotMid.Name() != got.Name() {
		t.Fatalf("intermediate handle mapped to %q, root mapped to %q", gotMid.Name(), got.Name())
	}
}

func TestCopyablePluginVarCopyOfInSubscip(t *testing.T) {
	h := &mappingConshdlr{
		copies:   new(atomic.Int32),
		lookups:  new(atomic.Int32),
		mapped:   new(atomic.Int32),
		sawTName: new(atomic.Bool),
		lastErr:  new(atomic.Value),
	}
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("gen-ip054.mps"))
	h.vars = model.Vars()
	model.IncludeConshdlr("mapcons", "", 1000000, 1000000, h)
	model, _ = model.SetLongintParam("limits/nodes", 40)
	model.Solve()
	if h.copies.Load() == 0 {
		t.Fatal("Copyable handler was not copied into an LNS sub-SCIP")
	}
	if err, _ := h.lastErr.Load().(error); err != nil {
		t.Fatalf("VarCopyOf in LNS copy: %v", err)
	}
	if h.mapped.Load() == 0 {
		t.Fatal("VarCopyOf never mapped a parent variable in an LNS copy")
	}
	if !h.sawTName.Load() {
		t.Fatal("LNS copy lookup did not return a transformed variable name")
	}
}

func TestCopyablePluginVarCopyOfConcurrent(t *testing.T) {
	h := &mappingConshdlr{
		copies:   new(atomic.Int32),
		lookups:  new(atomic.Int32),
		mapped:   new(atomic.Int32),
		sawTName: new(atomic.Bool),
		lastErr:  new(atomic.Value),
	}
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("gen-ip054.mps"))
	h.vars = model.Vars()
	model.IncludeConshdlr("mapcons", "", 1000000, 1000000, h)
	model, _ = model.SetIntParam("parallel/maxnthreads", 2)
	model, _ = model.SetLongintParam("limits/nodes", 30)
	model.SolveConcurrent()
	if h.copies.Load() == 0 {
		t.Fatal("plugin was not copied into the concurrent workers")
	}
	if err, _ := h.lastErr.Load().(error); err != nil {
		t.Fatalf("VarCopyOf in concurrent worker: %v", err)
	}
	if h.mapped.Load() == 0 {
		t.Fatal("VarCopyOf never mapped a parent variable in a concurrent worker")
	}
	if !h.sawTName.Load() {
		t.Fatal("concurrent copy lookup did not return a transformed variable name")
	}
}
