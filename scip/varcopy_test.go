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

	copyModel := Model{scip: weakScip(target.scip.raw)}
	if err := setCopyParent(target.scip.raw, source.scip.raw); err != nil {
		t.Fatal(err)
	}
	defer forgetCopy(target.scip.raw)

	if _, _, err := copyModel.TryVarCopyOf(x1); !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("VarCopyOf in Problem: %v", err)
	}

	target = target.Solve()
	copyModel = Model{scip: weakScip(target.scip.raw)}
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

	copyModel := Model{scip: weakScip(target.scip.raw)}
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

	copyModel := Model{scip: weakScip(target.scip.raw)}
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

	copyModel := Model{scip: weakScip(target.scip.raw)}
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
	copyModel = Model{scip: weakScip(target.scip.raw)}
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
