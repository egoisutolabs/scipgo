package scip

import (
	"errors"
	"sync/atomic"
	"testing"
)

type noopPresol struct{}

func (noopPresol) Presolve(Model, PresolverPlugin, int) PresolResult {
	return PresolResult{Status: PresolStatusDidNotFind}
}

type capPresolver struct {
	t      *testing.T
	v      Variable
	ub     float64
	plugin PresolverPlugin
	calls  int
	round  int
}

func (c *capPresolver) Presolve(model Model, presol PresolverPlugin, round int) PresolResult {
	c.calls++
	c.plugin = presol
	c.round = round
	if c.t != nil && c.calls == 1 {
		if presol.Name() != "capx" || presol.Desc() != "x <= 4" {
			c.t.Errorf("name/desc %q %q", presol.Name(), presol.Desc())
		}
		if presol.Priority() != 10000000 || presol.MaxRounds() != 5 {
			c.t.Errorf("settings priority %d maxrounds %d", presol.Priority(), presol.MaxRounds())
		}
	}
	// Presolve acts on the transformed variable. The original AddVar handle
	// is not the one whose bound SCIP solves with.
	v := c.v
	if tv, ok := c.v.Transformed(); ok {
		v = tv
	}
	infeas, tightened, err := model.TryTightenVarUb(v, c.ub)
	if err != nil {
		panic(err)
	}
	if infeas {
		return PresolResult{Status: PresolStatusCutoff}
	}
	if tightened {
		return PresolResult{Status: PresolStatusSuccess, NChgBds: 1}
	}
	return PresolResult{Status: PresolStatusDidNotFind}
}

func (c *capPresolver) Copy() any { return &capPresolver{v: c.v, ub: c.ub} }

func TestPresolverTightensBound(t *testing.T) {
	// Heuristics off: one that runs before presolving stores x = 10, and
	// that incumbent is still the best solution after the bound moves to 4.
	model := DefaultModel().HideOutput().SetHeuristics(ParamSettingOff).Maximize()
	defer model.Free()
	x := model.AddVar(0, 10, 1, "x", VarTypeInteger)
	// A constraint gives presolving a round to run in. It does not bind.
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 100, "c")
	hook := &capPresolver{t: t, v: x, ub: 4}
	// Above pseudoobj (6000000). Once a heuristic has a solution, pseudoobj
	// can prove the remainder cutoff and SCIP then skips every later
	// presolver.
	model.Add(NewPresolver(hook).
		Name("capx").
		Desc("x <= 4").
		Priority(10000000).
		MaxRounds(5).
		Timing(PresolTimingFast | PresolTimingMedium))

	solved := model.Solve()
	if solved.Status() != StatusOptimal || solved.ObjVal() != 4 {
		t.Fatalf("status %v obj %v, want Optimal 4", solved.Status(), solved.ObjVal())
	}
	if hook.calls == 0 || hook.plugin.NCalls() == 0 {
		t.Fatalf("calls %d plugin calls %d", hook.calls, hook.plugin.NCalls())
	}
	found, ok := solved.FindPresolver("capx")
	if !ok || found.NCalls() == 0 {
		t.Fatalf("FindPresolver capx: ok=%v calls=%d", ok, found.NCalls())
	}
}

func TestPresolverCutsOffInfeasibleBound(t *testing.T) {
	model := DefaultModel().HideOutput().SetHeuristics(ParamSettingOff).Maximize()
	defer model.Free()
	x := model.AddVar(0, 10, 1, "x", VarTypeInteger)
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 100, "c")
	model.Add(NewPresolver(&capPresolver{v: x, ub: -1}).
		Name("presolcut").
		Priority(10000000))
	if model.Solve().Status() != StatusInfeasible {
		t.Fatalf("got %v, want Infeasible", model.Status())
	}
}

type countingPresol struct{ calls *atomic.Int32 }

func (p countingPresol) Copy() any { return p }

func (p countingPresol) Presolve(Model, PresolverPlugin, int) PresolResult {
	p.calls.Add(1)
	return PresolResult{Status: PresolStatusDidNotFind}
}

type localPresol struct{ calls *atomic.Int32 }

func (p *localPresol) Presolve(Model, PresolverPlugin, int) PresolResult {
	p.calls.Add(1)
	return PresolResult{Status: PresolStatusDidNotFind}
}

func TestPresolverCopy(t *testing.T) {
	copied := countingPresol{calls: new(atomic.Int32)}
	local := &localPresol{calls: new(atomic.Int32)}
	source := NewModel().HideOutput().IncludeDefaultPlugins()
	defer source.Free()
	source.Add(
		NewPresolver(copied).Name("copiedpresol").Priority(10000000),
		NewPresolver(local).Name("localpresol").Priority(10000000),
	)

	target := NewModel().HideOutput()
	defer target.Free()
	if _, err := source.scip.copyPluginsTo(target.scip); err != nil {
		t.Fatal(err)
	}
	target = target.CreateProb("copy").SetHeuristics(ParamSettingOff).Maximize()
	target.AddVar(0, 5, 1, "x", VarTypeInteger)
	target.AddCons([]Variable{target.Vars()[0]}, []float64{1}, NegInfinity, 100, "c")
	target.Solve()
	if copied.calls.Load() == 0 {
		t.Fatal("Copyable presolver did not run in the copy")
	}
	if local.calls.Load() != 0 {
		t.Fatal("non-Copyable presolver ran in the copy")
	}
}

type panickingPresol struct{}

func (panickingPresol) Presolve(Model, PresolverPlugin, int) PresolResult { panic("presol boom") }

func TestPresolverPanic(t *testing.T) {
	model := DefaultModel().HideOutput().Maximize()
	defer model.Free()
	x := model.AddVar(0, 1, 1, "x", VarTypeBinary)
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 1, "c")
	model.Add(NewPresolver(panickingPresol{}).Name("boom").Priority(10000000))
	_, err := model.TrySolve()
	var cp *CallbackPanic
	if !errors.As(err, &cp) || cp.Plugin != "presolver scip.panickingPresol" || cp.Value != "presol boom" {
		t.Fatalf("got %T %v", err, err)
	}
}

type delayedPresolver struct{}

func (delayedPresolver) Presolve(Model, PresolverPlugin, int) PresolResult {
	return PresolResult{Status: PresolStatusDelayed}
}

func TestPresolverRejectsDelayed(t *testing.T) {
	model := DefaultModel().HideOutput().Maximize()
	defer model.Free()
	x := model.AddVar(0, 1, 1, "x", VarTypeBinary)
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 1, "c")
	model.Add(NewPresolver(delayedPresolver{}).Name("delayed").Priority(10000000))
	_, err := model.TrySolve()
	var cp *CallbackPanic
	if !errors.As(err, &cp) || cp.Value != "Presolve returned Delayed, which SCIP 10 rejects from a presolver" {
		t.Fatalf("got %T %v", err, err)
	}
}

type negativeCountPresolver struct{}

func (negativeCountPresolver) Presolve(Model, PresolverPlugin, int) PresolResult {
	return PresolResult{Status: PresolStatusSuccess, NChgBds: -1}
}

func TestPresolverRejectsNegativeCount(t *testing.T) {
	model := DefaultModel().HideOutput().Maximize()
	defer model.Free()
	x := model.AddVar(0, 1, 1, "x", VarTypeBinary)
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 1, "c")
	model.Add(NewPresolver(negativeCountPresolver{}).Name("neg").Priority(10000000))
	_, err := model.TrySolve()
	var cp *CallbackPanic
	if !errors.As(err, &cp) {
		t.Fatalf("got %T %v", err, err)
	}
}

func TestIncludePresolverGuards(t *testing.T) {
	model := DefaultModel().HideOutput()
	defer model.Free()
	if err := model.TryIncludePresolver("p", "", 1, -1, PresolTimingAlways, nil); !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("nil: %v", err)
	}
	var typed *noopPresol
	if err := model.TryIncludePresolver("p", "", 1, -1, PresolTimingAlways, typed); !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("typed nil: %v", err)
	}
	model.IncludePresolver("same", "d", 1, -1, PresolTimingAlways, noopPresol{})
	if err := model.TryIncludePresolver("same", "", 1, -1, PresolTimingAlways, noopPresol{}); !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("duplicate: %v", err)
	}
	model.Free()
	if err := NewPresolver(noopPresol{}).Name("dead").TryAddTo(model); asError(t, err).Stage != StageFree {
		t.Fatalf("include on freed: %v", err)
	}
	var e *Error
	if err := model.TryIncludePresolver("dead", "", 1, -1, PresolTimingAlways, noopPresol{}); !errors.As(err, &e) {
		t.Fatalf("IncludePresolver on freed: %T %v", err, err)
	}
}

func TestPresolverPluginDiesWithModel(t *testing.T) {
	model := DefaultModel().HideOutput().SetHeuristics(ParamSettingOff).Maximize()
	x := model.AddVar(0, 10, 1, "x", VarTypeInteger)
	model.AddCons([]Variable{x}, []float64{1}, NegInfinity, 100, "c")
	hook := &capPresolver{v: x, ub: 4}
	model.Add(NewPresolver(hook).Name("capx").Desc("x <= 4").Priority(10000000))
	model.Solve()
	if hook.plugin.Name() != "capx" {
		t.Fatal("plugin not recorded")
	}
	model.Free()
	expectErrorPanic(t, "PresolverPlugin.Name", RetcodeInvalidCall, func() { hook.plugin.Name() })
	expectErrorPanic(t, "zero PresolverPlugin", RetcodeInvalidData, func() { (PresolverPlugin{}).Priority() })
}
