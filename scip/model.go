package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"context"
	"fmt"
	"runtime"
)

// Infinity is SCIP's notion of positive infinity.
const Infinity = 1e+20

// NegInfinity is SCIP's notion of negative infinity.
const NegInfinity = -1e+20

// scipInvalid mirrors SCIP's SCIP_INVALID macro (1e99).
const scipInvalid = 1e99

// Model represents an optimization model backed by a SCIP instance.
//
// Unlike russcip's Model<State> typestate, a single Go type is used for all
// lifecycle stages; Model.Stage reports the current one. Every Model method
// that can fail against SCIP comes in two forms: a Try* method that returns
// an error (*Error for a SCIP failure, *CallbackPanic for a panic inside a
// plugin callback), and a plain method that panics with that same error
// value. Use Try* in services and the plain form in scripts and tests.
// Mutators on Prober, Diver and Row panic with a Retcode on failure, and
// query methods (Status, NVars, ...) must not be called on a freed Model.
//
// Typical lifecycle:
//
//	model := scip.NewModel().HideOutput().IncludeDefaultPlugins().CreateProb("problem")
//	defer model.Free()
//	x := model.AddVar(0, 1, 1, "x", scip.VarTypeBinary)
//	solved := model.Solve()
type Model struct {
	scip *Scip
}

// must panics with err if it is non-nil; every panicking method is this over
// its Try* sibling.
func must(err error) {
	if err != nil {
		panic(err)
	}
}

// NewModel creates a new Model instance. It panics if the SCIP instance
// cannot be created.
func NewModel() Model {
	m, err := TryNewModel()
	must(err)
	return m
}

// TryNewModel tries to create a new Model instance.
func TryNewModel() (Model, error) {
	s, err := newScip()
	if err != nil {
		return Model{}, &Error{Op: "NewModel", Stage: StageInit, Retcode: err.(Retcode)}
	}
	return Model{scip: s}, nil
}

// DefaultModel creates a Model with default plugins included and a problem
// named "problem", mirroring Rust's Model::default().
func DefaultModel() Model {
	return NewModel().IncludeDefaultPlugins().CreateProb("problem")
}

// MinimalModel creates a Model with presolving, heuristics and separating
// turned off, useful for writing tests.
func MinimalModel() Model {
	return DefaultModel().
		SetPresolving(ParamSettingOff).
		SetHeuristics(ParamSettingOff).
		SetSeparating(ParamSettingOff)
}

// ------------------------------------------------------------- lifecycle

// TryIncludeDefaultPlugins includes all of SCIP's default plugins.
func (m Model) TryIncludeDefaultPlugins() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeDefaultPlugins"); err != nil {
		return m, err
	}
	return m, m.wrap("IncludeDefaultPlugins", m.scip.includeDefaultPlugins(), "")
}

// IncludeDefaultPlugins includes all of SCIP's default plugins. It panics on
// failure.
func (m Model) IncludeDefaultPlugins() Model {
	m, err := m.TryIncludeDefaultPlugins()
	must(err)
	return m
}

// TryCreateProb creates a new problem with the given name.
func (m Model) TryCreateProb(name string) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("CreateProb"); err != nil {
		return m, err
	}
	return m, m.wrap("CreateProb", m.scip.createProb(name), name)
}

// CreateProb creates a new problem with the given name. It panics on failure.
func (m Model) CreateProb(name string) Model {
	m, err := m.TryCreateProb(name)
	must(err)
	return m
}

// ReadProb reads a problem from the given file. On failure the zero Model is
// returned, matching russcip; the receiver itself may have entered the
// problem stage with a partially read problem if SCIP failed after creating
// it. FreeTransform does not discard that, so call CreateProb (or Free the
// model and create a new one) before reusing it.
func (m Model) ReadProb(filename string) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("ReadProb"); err != nil {
		return Model{}, err
	}
	if err := m.wrap("ReadProb", m.scip.readProb(filename), filename); err != nil {
		return Model{}, err
	}
	return m, nil
}

// TrySetObjSense sets the objective sense.
func (m Model) TrySetObjSense(sense ObjSense) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetObjSense"); err != nil {
		return m, err
	}
	if sense != ObjSenseMinimize && sense != ObjSenseMaximize {
		return m, m.invalid("SetObjSense", RetcodeInvalidData, "unknown objective sense")
	}
	return m, m.wrap("SetObjSense", m.scip.setObjSense(sense), "")
}

// SetObjSense sets the objective sense. It panics on failure.
func (m Model) SetObjSense(sense ObjSense) Model {
	m, err := m.TrySetObjSense(sense)
	must(err)
	return m
}

// TryMaximize sets the objective sense to maximize.
func (m Model) TryMaximize() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("Maximize"); err != nil {
		return m, err
	}
	return m, m.wrap("Maximize", m.scip.setObjSense(ObjSenseMaximize), "")
}

// TryMinimize sets the objective sense to minimize.
func (m Model) TryMinimize() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("Minimize"); err != nil {
		return m, err
	}
	return m, m.wrap("Minimize", m.scip.setObjSense(ObjSenseMinimize), "")
}

// Maximize sets the objective sense to maximize. It panics on failure.
func (m Model) Maximize() Model {
	m, err := m.TryMaximize()
	must(err)
	return m
}

// Minimize sets the objective sense to minimize. It panics on failure.
func (m Model) Minimize() Model {
	m, err := m.TryMinimize()
	must(err)
	return m
}

// TrySetObjIntegral informs SCIP that the objective value is always integral.
func (m Model) TrySetObjIntegral() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetObjIntegral"); err != nil {
		return m, err
	}
	return m, m.wrap("SetObjIntegral", m.scip.setObjIntegral(), "")
}

// SetObjIntegral informs SCIP that the objective value is always integral. It
// panics on failure.
func (m Model) SetObjIntegral() Model {
	m, err := m.TrySetObjIntegral()
	must(err)
	return m
}

// TrySolve solves the model. A panic inside a plugin callback is returned as
// a *CallbackPanic; a SCIP failure as an *Error. The model stays usable in
// either case.
func (m Model) TrySolve() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("Solve"); err != nil {
		return m, err
	}
	m.scip.clearInterrupt() // a leftover Interrupt from before this solve must not stop it
	return m.solveCore("Solve")
}

// solveCore is the solve call without interrupt-state handling, which the
// context-aware solves arrange themselves before their watcher exists. It
// also tries to include the interrupt forwarder, so the Go-side stop flag
// has a consumer even on a model built without IncludeDefaultPlugins.
func (m Model) solveCore(op string) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.scip.includeInterruptForwarder(); err != nil {
		return m, m.wrap(op, err, "")
	}
	err := m.scip.solve()
	if cp := callbackError(m.scip.raw); cp != nil {
		return m, cp
	}
	return m, m.wrap(op, err, "")
}

// Solve solves the model. It panics on failure, including with the
// *CallbackPanic of a plugin callback that panicked.
func (m Model) Solve() Model {
	m, err := m.TrySolve()
	must(err)
	return m
}

// TrySolveConcurrent solves the model using SCIP's concurrent solvers,
// leveraging multiple CPU cores when SCIP was built with thread support. The
// number of threads can be controlled with the parallel/maxnthreads
// parameter. Errors are reported as for TrySolve.
func (m Model) TrySolveConcurrent() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SolveConcurrent"); err != nil {
		return m, err
	}
	m.scip.clearInterrupt() // a leftover Interrupt from before this solve must not stop it
	return m.solveConcurrentCore("SolveConcurrent", nil)
}

// solveConcurrentCore is the concurrent solve call without interrupt-state
// handling; see solveCore. ctx, when non-nil, lets the wait for another
// model's concurrent solve to release SCIP's process-wide thread pool be
// abandoned when it is done, so a deadline is honored even while queued.
func (m Model) solveConcurrentCore(op string, ctx context.Context) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	var wait <-chan struct{}
	if ctx != nil {
		wait = ctx.Done()
	}
	abandoned, err := m.scip.solveConcurrent(wait)
	if abandoned {
		return m, m.cancelled(op, "context done while waiting for another concurrent solve to release SCIP's thread pool", ctx.Err())
	}
	if cp := callbackError(m.scip.raw); cp != nil {
		return m, cp
	}
	return m, m.wrap(op, err, "")
}

// SolveConcurrent solves the model using SCIP's concurrent solvers. Custom
// plugins reach the worker instances only if they implement Copyable, and
// their callbacks then run on the worker threads concurrently. It panics on
// failure.
func (m Model) SolveConcurrent() Model {
	m, err := m.TrySolveConcurrent()
	must(err)
	return m
}

// ------------------------------------------------------------- interruption

// Interrupt asks SCIP to stop the solve currently in progress at the next
// opportunity. The request is noticed between nodes, presolve rounds, LP
// iterations and pricing rounds; a single long operation — a big root LP, a
// slow plugin callback — delays the stop until it returns. Unlike every other
// Model method, Interrupt is safe to call from another goroutine while the
// solve runs; that is its purpose. It is a no-op when no solve is running, on
// a freed or zero Model, and a request left over from before a solve is
// discarded when the next one starts.
//
// A stopped solve returns normally with status StatusUserInterrupt and the
// model stays usable: the incumbent, if any, remains available and a new
// solve can be started. Calling Interrupt from inside a plugin callback is
// legal and stops the solve the callback is part of once it returns.
func (m Model) Interrupt() {
	if m.scip != nil {
		m.scip.interrupt()
	}
}

// SolveContext solves the model like TrySolve, stopping early when ctx is
// done. A context that is already cancelled or expired prevents SCIPsolve
// from being called at all. When the context stops the solve, the returned
// Model is the interrupted one — status StatusUserInterrupt, incumbent (if
// any) still available, usable after FreeTransform — and the error is an
// *Error with Op "SolveContext" wrapping the context error, so both
// errors.Is(err, context.DeadlineExceeded) and errors.Is(err, context.Canceled)
// work. The stop has the granularity described on Interrupt; if SCIP finishes
// before the request is noticed, the completed result is returned with a nil
// error. A panic inside a plugin callback is reported as for TrySolve.
func (m Model) SolveContext(ctx context.Context) (Model, error) {
	return m.solveContext(ctx, "SolveContext", func() (Model, error) {
		return m.solveCore("SolveContext")
	})
}

// SolveConcurrentContext is SolveContext for the concurrent solvers of
// SolveConcurrent; see both. Two caveats beyond those of SolveContext: a
// context that is done while another model's concurrent solve still holds
// SCIP's process-wide thread pool stops the wait for it (the solve never
// starts), and interruption relies on an event handler the binding includes
// automatically, so a model built without IncludeDefaultPlugins whose first
// solve is a concurrent one started from a stage past the problem stage
// cannot be stopped before it completes.
func (m Model) SolveConcurrentContext(ctx context.Context) (Model, error) {
	return m.solveContext(ctx, "SolveConcurrentContext", func() (Model, error) {
		return m.solveConcurrentCore("SolveConcurrentContext", ctx)
	})
}

// solveContext is the shared shape of the context-aware solves: discard stale
// stop requests, watch ctx, interrupt on cancellation — re-issuing the
// request so it cannot be lost to solve startup — and attribute a
// UserInterrupt to the context only when the interrupt actually landed.
func (m Model) solveContext(ctx context.Context, op string, solve func() (Model, error)) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard(op); err != nil {
		return m, err
	}
	if err := ctx.Err(); err != nil {
		return m, m.cancelled(op, "context done before solve started", err)
	}
	// Reset stale state BEFORE the watcher exists: a cancellation observed
	// from here on is re-issued until the solve call returns, so neither
	// this reset nor SCIPsolve's own interrupt reset can wipe it.
	m.scip.clearInterrupt()
	solveDone := make(chan struct{})
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		m.scip.interruptWhile(solveDone)
	})
	solved, err := solve()
	close(solveDone)
	if !stop() {
		// The watcher fired. Wait for it to return so it is not issuing
		// interrupts at the next solve.
		<-done
		if err == nil && solved.scip.status() == StatusUserInterrupt {
			return solved, solved.cancelled(op, "solve interrupted by context cancellation", ctx.Err())
		}
	}
	return solved, err
}

// cancelled builds the *Error a cancelled solve reports.
func (m Model) cancelled(op, detail string, cause error) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	return &Error{Op: op, Stage: m.scip.stage(), Retcode: RetcodeError, Detail: detail, Cause: cause}
}

// TryFree releases the SCIP instance now instead of when the garbage
// collector gets to it. Plugins that hold a Variable, Constraint or Model of
// this instance keep it reachable forever, so call Free to break that cycle.
// Every handle sharing the instance is invalid afterwards. Freeing twice is a
// no-op.
func (m Model) TryFree() error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if m.scip == nil {
		return nil
	}
	if m.scip.weak {
		return m.invalid("Free", RetcodeInvalidCall, "the Model passed to a callback is owned by the running solve")
	}
	stage := m.scip.stage() // free() clears the instance, so read it first
	if err := m.scip.free(); err != nil {
		if rc, ok := err.(Retcode); ok {
			return &Error{Op: "Free", Stage: stage, Retcode: rc}
		}
		return &Error{Op: "Free", Stage: stage, Retcode: RetcodeError, Detail: err.Error()}
	}
	return nil
}

// Free releases the SCIP instance now; see TryFree. It panics on failure.
func (m Model) Free() { must(m.TryFree()) }

// TryFreeTransform frees the transformed problem and returns the model to
// the problem stage where variables and constraints can be added again,
// useful for iterated solving.
func (m Model) TryFreeTransform() (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("FreeTransform"); err != nil {
		return m, err
	}
	err := m.scip.freeTransform()
	if cp := callbackError(m.scip.raw); cp != nil {
		return m, cp
	}
	return m, m.wrap("FreeTransform", err, "")
}

// FreeTransform frees the transformed problem; see TryFreeTransform. It
// panics on failure.
func (m Model) FreeTransform() Model {
	m, err := m.TryFreeTransform()
	must(err)
	return m
}

// ------------------------------------------------------------- plugins

// FindHeuristic finds a primal heuristic by its name (e.g. "completesol"), giving
// access to its runtime statistics.
func (m Model) FindHeuristic(name string) (HeuristicPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindHeuristic"))
	raw := m.scip.findHeur(name)
	if raw == nil {
		return HeuristicPlugin{}, false
	}
	return HeuristicPlugin{raw: raw, scip: m.scip}, true
}

// Heuristics returns all primal heuristics included in the model.
func (m Model) Heuristics() []HeuristicPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Heuristics"))
	n := int(C.SCIPgetNHeurs(m.scip.raw))
	out := make([]HeuristicPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetHeurs(m.scip.raw), n) {
		out = append(out, HeuristicPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// Separators returns all separators included in the model.
func (m Model) Separators() []SeparatorPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Separators"))
	n := int(C.SCIPgetNSepas(m.scip.raw))
	out := make([]SeparatorPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetSepas(m.scip.raw), n) {
		out = append(out, SeparatorPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindSeparator finds a separator by name.
func (m Model) FindSeparator(name string) (SeparatorPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindSeparator"))
	raw := m.scip.findSepa(name)
	if raw == nil {
		return SeparatorPlugin{}, false
	}
	return SeparatorPlugin{raw: raw, scip: m.scip}, true
}

// Presolvers returns all presolvers included in the model.
func (m Model) Presolvers() []PresolverPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Presolvers"))
	n := int(C.SCIPgetNPresols(m.scip.raw))
	out := make([]PresolverPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetPresols(m.scip.raw), n) {
		out = append(out, PresolverPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindPresolver finds a presolver by name.
func (m Model) FindPresolver(name string) (PresolverPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindPresolver"))
	raw := m.scip.findPresol(name)
	if raw == nil {
		return PresolverPlugin{}, false
	}
	return PresolverPlugin{raw: raw, scip: m.scip}, true
}

// Nodesels returns all node selectors included in the model.
func (m Model) Nodesels() []NodeselPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Nodesels"))
	n := int(C.SCIPgetNNodesels(m.scip.raw))
	out := make([]NodeselPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetNodesels(m.scip.raw), n) {
		out = append(out, NodeselPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindNodesel finds an included node selector by its name (e.g. "bfs"),
// giving access to its priorities and statistics.
func (m Model) FindNodesel(name string) (NodeselPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindNodesel"))
	raw := m.scip.findNodesel(name)
	if raw == nil {
		return NodeselPlugin{}, false
	}
	return NodeselPlugin{raw: raw, scip: m.scip}, true
}

// BranchRules returns all branching rules included in the model.
func (m Model) BranchRules() []BranchRulePlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("BranchRules"))
	n := int(C.SCIPgetNBranchrules(m.scip.raw))
	out := make([]BranchRulePlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetBranchrules(m.scip.raw), n) {
		out = append(out, BranchRulePlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindBranchRule finds a branching rule by its name (e.g. "relpscost").
func (m Model) FindBranchRule(name string) (BranchRulePlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindBranchRule"))
	raw := m.scip.findBranchrule(name)
	if raw == nil {
		return BranchRulePlugin{}, false
	}
	return BranchRulePlugin{raw: raw, scip: m.scip}, true
}

// Pricers returns all variable pricers included in the model.
func (m Model) Pricers() []PricerPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Pricers"))
	n := int(C.SCIPgetNPricers(m.scip.raw))
	out := make([]PricerPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetPricers(m.scip.raw), n) {
		out = append(out, PricerPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindPricer finds a variable pricer by its name.
func (m Model) FindPricer(name string) (PricerPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindPricer"))
	raw := m.scip.findPricer(name)
	if raw == nil {
		return PricerPlugin{}, false
	}
	return PricerPlugin{raw: raw, scip: m.scip}, true
}

// Conshdlrs returns all constraint handlers included in the model.
func (m Model) Conshdlrs() []ConshdlrPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Conshdlrs"))
	n := int(C.SCIPgetNConshdlrs(m.scip.raw))
	out := make([]ConshdlrPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetConshdlrs(m.scip.raw), n) {
		out = append(out, ConshdlrPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindConshdlr finds a constraint handler by its name (e.g. "linear").
func (m Model) FindConshdlr(name string) (ConshdlrPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindConshdlr"))
	raw := m.scip.findConshdlr(name)
	if raw == nil {
		return ConshdlrPlugin{}, false
	}
	return ConshdlrPlugin{raw: raw, scip: m.scip}, true
}

// Eventhdlrs returns all event handlers included in the model.
func (m Model) Eventhdlrs() []EventhdlrPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Eventhdlrs"))
	n := int(C.SCIPgetNEventhdlrs(m.scip.raw))
	out := make([]EventhdlrPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetEventhdlrs(m.scip.raw), n) {
		out = append(out, EventhdlrPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindEventhdlr finds an event handler by its name (e.g. "softtimelimit").
func (m Model) FindEventhdlr(name string) (EventhdlrPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindEventhdlr"))
	raw := m.scip.findEventhdlr(name)
	if raw == nil {
		return EventhdlrPlugin{}, false
	}
	return EventhdlrPlugin{raw: raw, scip: m.scip}, true
}

// Propagators returns all propagators included in the model.
func (m Model) Propagators() []PropagatorPlugin {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Propagators"))
	n := int(C.SCIPgetNProps(m.scip.raw))
	out := make([]PropagatorPlugin, 0, n)
	for _, raw := range cSlice(C.SCIPgetProps(m.scip.raw), n) {
		out = append(out, PropagatorPlugin{raw: raw, scip: m.scip})
	}
	return out
}

// FindPropagator finds a propagator by its name (e.g. "probing").
func (m Model) FindPropagator(name string) (PropagatorPlugin, bool) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("FindPropagator"))
	raw := m.scip.findProp(name)
	if raw == nil {
		return PropagatorPlugin{}, false
	}
	return PropagatorPlugin{raw: raw, scip: m.scip}, true
}

// TrySetHeuristicPriority sets the priority of a primal heuristic.
func (m Model) TrySetHeuristicPriority(h HeuristicPlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetHeuristicPriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetHeuristicPriority", "HeuristicPlugin", h.raw != nil, h.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetHeuristicPriority", C.SCIPsetHeurPriority(m.scip.raw, h.raw, C.int(priority)))
}

// SetHeuristicPriority sets the priority of a primal heuristic. It panics on failure.
func (m Model) SetHeuristicPriority(h HeuristicPlugin, priority int32) {
	must(m.TrySetHeuristicPriority(h, priority))
}

// TrySetSeparatorPriority sets the priority of a separator.
func (m Model) TrySetSeparatorPriority(s SeparatorPlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetSeparatorPriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetSeparatorPriority", "SeparatorPlugin", s.raw != nil, s.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetSeparatorPriority", C.SCIPsetSepaPriority(m.scip.raw, s.raw, C.int(priority)))
}

// SetSeparatorPriority sets the priority of a separator. It panics on failure.
func (m Model) SetSeparatorPriority(s SeparatorPlugin, priority int32) {
	must(m.TrySetSeparatorPriority(s, priority))
}

// TrySetPresolverPriority sets the priority of a presolver.
func (m Model) TrySetPresolverPriority(p PresolverPlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetPresolverPriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetPresolverPriority", "PresolverPlugin", p.raw != nil, p.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetPresolverPriority", C.SCIPsetPresolPriority(m.scip.raw, p.raw, C.int(priority)))
}

// SetPresolverPriority sets the priority of a presolver. It panics on failure.
func (m Model) SetPresolverPriority(p PresolverPlugin, priority int32) {
	must(m.TrySetPresolverPriority(p, priority))
}

// TrySetBranchRulePriority sets the priority of a branching rule.
func (m Model) TrySetBranchRulePriority(b BranchRulePlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetBranchRulePriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetBranchRulePriority", "BranchRulePlugin", b.raw != nil, b.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetBranchRulePriority", C.SCIPsetBranchrulePriority(m.scip.raw, b.raw, C.int(priority)))
}

// SetBranchRulePriority sets the priority of a branching rule. It panics on failure.
func (m Model) SetBranchRulePriority(b BranchRulePlugin, priority int32) {
	must(m.TrySetBranchRulePriority(b, priority))
}

// TrySetNodeselStdPriority sets the standard priority of a node selector.
func (m Model) TrySetNodeselStdPriority(n NodeselPlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetNodeselStdPriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetNodeselStdPriority", "NodeselPlugin", n.raw != nil, n.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetNodeselStdPriority", C.SCIPsetNodeselStdPriority(m.scip.raw, n.raw, C.int(priority)))
}

// SetNodeselStdPriority sets the standard priority of a node selector. It panics on failure.
func (m Model) SetNodeselStdPriority(n NodeselPlugin, priority int32) {
	must(m.TrySetNodeselStdPriority(n, priority))
}

// TrySetNodeselMemSavePriority sets the memory-saving priority of a node selector.
func (m Model) TrySetNodeselMemSavePriority(n NodeselPlugin, priority int32) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetNodeselMemSavePriority"); err != nil {
		return err
	}
	if err := m.checkHandle("SetNodeselMemSavePriority", "NodeselPlugin", n.raw != nil, n.scip, genNone, true); err != nil {
		return err
	}
	return m.call("SetNodeselMemSavePriority", C.SCIPsetNodeselMemsavePriority(m.scip.raw, n.raw, C.int(priority)))
}

// SetNodeselMemSavePriority sets the memory-saving priority of a node selector. It panics on failure.
func (m Model) SetNodeselMemSavePriority(n NodeselPlugin, priority int32) {
	must(m.TrySetNodeselMemSavePriority(n, priority))
}

// TryIncludeBranchRule includes a new branch rule in the model.
func (m Model) TryIncludeBranchRule(name, desc string, priority, maxdepth int32, maxbounddist float64, rule BranchRule) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeBranchRule"); err != nil {
		return err
	}
	if isNilInterface(rule) {
		return m.invalid("IncludeBranchRule", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludeBranchRule", m.scip.includeBranchRule(name, desc, priority, maxdepth, maxbounddist, rule), name)
}

// IncludeBranchRule includes a new branch rule in the model. It panics on
// failure, e.g. when a rule with the same name exists.
func (m Model) IncludeBranchRule(name, desc string, priority, maxdepth int32, maxbounddist float64, rule BranchRule) {
	must(m.TryIncludeBranchRule(name, desc, priority, maxdepth, maxbounddist, rule))
}

// TryIncludeNodesel includes a new node selector in the model.
func (m Model) TryIncludeNodesel(name, desc string, stdPriority, memSavePriority int32, nodesel Nodesel) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeNodesel"); err != nil {
		return err
	}
	if isNilInterface(nodesel) {
		return m.invalid("IncludeNodesel", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludeNodesel", m.scip.includeNodesel(name, desc, stdPriority, memSavePriority, nodesel), name)
}

// IncludeNodesel includes a new node selector in the model. It panics on failure.
func (m Model) IncludeNodesel(name, desc string, stdPriority, memSavePriority int32, nodesel Nodesel) {
	must(m.TryIncludeNodesel(name, desc, stdPriority, memSavePriority, nodesel))
}

// TryIncludeHeur includes a new primal heuristic in the model.
func (m Model) TryIncludeHeur(name, desc string, priority int32, dispchar byte, freq, freqofs, maxdepth int32, timing HeurTiming, usessubscip bool, heur Heuristic) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeHeur"); err != nil {
		return err
	}
	if isNilInterface(heur) {
		return m.invalid("IncludeHeur", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludeHeur", m.scip.includeHeur(name, desc, priority, dispchar, freq, freqofs, maxdepth, timing, usessubscip, heur), name)
}

// IncludeHeur includes a new primal heuristic in the model. It panics on failure.
func (m Model) IncludeHeur(name, desc string, priority int32, dispchar byte, freq, freqofs, maxdepth int32, timing HeurTiming, usessubscip bool, heur Heuristic) {
	must(m.TryIncludeHeur(name, desc, priority, dispchar, freq, freqofs, maxdepth, timing, usessubscip, heur))
}

// TryIncludeSeparator includes a new separator in the model.
func (m Model) TryIncludeSeparator(name, desc string, priority, freq int32, maxbounddist float64, usesubscip, delay bool, sep Separator) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeSeparator"); err != nil {
		return err
	}
	if isNilInterface(sep) {
		return m.invalid("IncludeSeparator", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludeSeparator", m.scip.includeSeparator(name, desc, priority, freq, maxbounddist, usesubscip, delay, sep), name)
}

// IncludeSeparator includes a new separator in the model. It panics on failure.
func (m Model) IncludeSeparator(name, desc string, priority, freq int32, maxbounddist float64, usesubscip, delay bool, sep Separator) {
	must(m.TryIncludeSeparator(name, desc, priority, freq, maxbounddist, usesubscip, delay, sep))
}

// TryIncludeEventhdlr includes a new event handler in the model.
// GetEventMask must be a subset of EventMaskGlobal, or EventMaskDisabled;
// any other bit is RetcodeInvalidData naming those bits. GetEventMask must
// stay stable through EVENTINIT.
func (m Model) TryIncludeEventhdlr(name, desc string, eventhdlr Eventhdlr) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeEventhdlr"); err != nil {
		return err
	}
	if isNilInterface(eventhdlr) {
		return m.invalid("IncludeEventhdlr", RetcodeInvalidData, "nil plugin")
	}
	if stray := strayGlobalEventBits(eventhdlr.GetEventMask()); stray != 0 {
		return m.invalid("IncludeEventhdlr", RetcodeInvalidData, nonGlobalEventMaskDetail(stray))
	}
	return m.wrap("IncludeEventhdlr", m.scip.includeEventhdlr(name, desc, eventhdlr), name)
}

// IncludeEventhdlr includes a new event handler in the model. It panics on failure.
// See TryIncludeEventhdlr for the GetEventMask rule.
func (m Model) IncludeEventhdlr(name, desc string, eventhdlr Eventhdlr) {
	must(m.TryIncludeEventhdlr(name, desc, eventhdlr))
}

// TryIncludePricer includes a new pricer in the model and activates it.
func (m Model) TryIncludePricer(name, desc string, priority int32, delay bool, pricer Pricer) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludePricer"); err != nil {
		return err
	}
	if isNilInterface(pricer) {
		return m.invalid("IncludePricer", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludePricer", m.scip.includePricer(name, desc, priority, delay, pricer), name)
}

// IncludePricer includes a new pricer in the model and activates it. It
// panics on failure.
func (m Model) IncludePricer(name, desc string, priority int32, delay bool, pricer Pricer) {
	must(m.TryIncludePricer(name, desc, priority, delay, pricer))
}

// TryIncludeConshdlr includes a custom constraint handler in the model.
// Besides Check and Enforce, the handler may implement ConshdlrEnfoPS,
// ConshdlrSepa and ConshdlrProp; those callbacks are registered only when
// present.
func (m Model) TryIncludeConshdlr(name, desc string, enfopriority, checkpriority int32, conshdlr Conshdlr) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludeConshdlr"); err != nil {
		return err
	}
	if isNilInterface(conshdlr) {
		return m.invalid("IncludeConshdlr", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludeConshdlr", m.scip.includeConshdlr(name, desc, enfopriority, checkpriority, defaultConshdlrOpts, conshdlr), name)
}

// IncludeConshdlr includes a custom constraint handler in the model; see
// TryIncludeConshdlr. It panics on failure.
func (m Model) IncludeConshdlr(name, desc string, enfopriority, checkpriority int32, conshdlr Conshdlr) {
	must(m.TryIncludeConshdlr(name, desc, enfopriority, checkpriority, conshdlr))
}

// TryIncludePropagator includes a propagator. prop may also implement
// PropagatorPresol, in which case PresolveProp runs during presolving, and
// Copyable, in which case the propagator is copied into sub-SCIPs. The value
// Copy returns is what the copy includes, so optional interfaces are detected
// on that value.
//
// priority >= 0 runs before constraint handlers and < 0 after them. freq is
// the depth frequency (1 every node, 0 root only, -1 never). timing selects
// the node-loop points. presolPriority, presolMaxRounds (-1 for no limit)
// and presolTiming apply to the presolve hook and are ignored when prop does
// not implement PropagatorPresol.
func (m Model) TryIncludePropagator(name, desc string, priority, freq int32, delay bool, timing PropTiming, presolPriority, presolMaxRounds int32, presolTiming PresolTiming, prop Propagator) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludePropagator"); err != nil {
		return err
	}
	if isNilInterface(prop) {
		return m.invalid("IncludePropagator", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludePropagator", m.scip.includePropagator(name, desc, priority, freq, delay, timing, presolPriority, presolMaxRounds, presolTiming, prop), name)
}

// IncludePropagator includes a propagator in the model; see
// TryIncludePropagator. It panics on failure.
func (m Model) IncludePropagator(name, desc string, priority, freq int32, delay bool, timing PropTiming, presolPriority, presolMaxRounds int32, presolTiming PresolTiming, prop Propagator) {
	must(m.TryIncludePropagator(name, desc, priority, freq, delay, timing, presolPriority, presolMaxRounds, presolTiming, prop))
}

// TryIncludePresolver includes a presolver. p may also implement Copyable,
// in which case the presolver is copied into sub-SCIPs. The value Copy
// returns is what the copy includes.
//
// priority >= 0 runs before constraint-handler presolving and < 0 after it.
// maxrounds is how many presolving rounds the presolver joins (-1 for no
// limit). timing selects the presolving rounds.
func (m Model) TryIncludePresolver(name, desc string, priority, maxrounds int32, timing PresolTiming, p Presolver) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IncludePresolver"); err != nil {
		return err
	}
	if isNilInterface(p) {
		return m.invalid("IncludePresolver", RetcodeInvalidData, "nil plugin")
	}
	return m.wrap("IncludePresolver", m.scip.includePresolver(name, desc, priority, maxrounds, timing, p), name)
}

// IncludePresolver includes a presolver in the model; see
// TryIncludePresolver. It panics on failure.
func (m Model) IncludePresolver(name, desc string, priority, maxrounds int32, timing PresolTiming, p Presolver) {
	must(m.TryIncludePresolver(name, desc, priority, maxrounds, timing, p))
}

// TryAdd adds builders (variables, constraints, rows, plugins) to the model,
// discarding any return value, and stops at the first failure. Use the
// builders' TryAddTo methods when the created object is needed.
func (m Model) TryAdd(items ...any) error {
	for _, it := range items {
		var err error
		switch b := it.(type) {
		case VarBuilder:
			_, err = b.TryAddTo(m)
		case ConsBuilder:
			_, err = b.TryAddTo(m)
		case RowBuilder:
			_, err = b.TryAddTo(m)
		case BranchRuleBuilder:
			err = b.TryAddTo(m)
		case PricerBuilder:
			err = b.TryAddTo(m)
		case EventhdlrBuilder:
			err = b.TryAddTo(m)
		case HeuristicBuilder:
			err = b.TryAddTo(m)
		case SeparatorBuilder:
			err = b.TryAddTo(m)
		case NodeselBuilder:
			err = b.TryAddTo(m)
		case PropagatorBuilder:
			err = b.TryAddTo(m)
		case PresolverBuilder:
			err = b.TryAddTo(m)
		default:
			err = m.invalid("Add", RetcodeInvalidData, fmt.Sprintf("cannot add a value of type %T", it))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Add adds builders to the model; see TryAdd. It panics on failure.
func (m Model) Add(items ...any) { must(m.TryAdd(items...)) }

// ------------------------------------------------------------- generic API

// Inner returns a pointer to the SCIP instance, for use with raw C API calls.
func (m Model) Inner() *C.SCIP { return m.scip.raw }

// ScipPtr is an alias for Inner.
func (m Model) ScipPtr() *C.SCIP { return m.Inner() }

// TryStatus returns the status of the optimization model.
func (m Model) TryStatus() (Status, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("Status"); err != nil {
		return StatusUnknown, err
	}
	return m.scip.status(), nil
}

// Status returns the status of the optimization model. It panics with *Error
// on a freed model.
func (m Model) Status() Status {
	s, err := m.TryStatus()
	must(err)
	return s
}

// PrintVersion prints the version of SCIP used by the optimization model.
func (m Model) PrintVersion() {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("PrintVersion"))
	m.scip.printVersion()
}

// ------------------------------------------------------------- parameters

// TrySetDisplayVerbosity sets the display/verblevel parameter.
func (m Model) TrySetDisplayVerbosity(level int32) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetDisplayVerbosity"); err != nil {
		return m, err
	}
	return m, m.wrap("SetDisplayVerbosity", m.scip.setIntParam("display/verblevel", level), "display/verblevel")
}

// SetDisplayVerbosity sets the display/verblevel parameter. It panics on failure.
func (m Model) SetDisplayVerbosity(level int32) Model {
	m, err := m.TrySetDisplayVerbosity(level)
	must(err)
	return m
}

// ShowOutput shows the output of the optimization model by setting the
// display/verblevel parameter to its default value 4.
func (m Model) ShowOutput() Model { return m.SetDisplayVerbosity(4) }

// HideOutput hides the output of the optimization model by setting the
// display/verblevel parameter to 0.
func (m Model) HideOutput() Model { return m.SetDisplayVerbosity(0) }

// TrySetTimeLimit sets the time limit for the optimization model, in seconds.
func (m Model) TrySetTimeLimit(timeLimit float64) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetTimeLimit"); err != nil {
		return m, err
	}
	return m, m.wrap("SetTimeLimit", m.scip.setRealParam("limits/time", timeLimit), "limits/time")
}

// SetTimeLimit sets the time limit in seconds. It panics on failure.
func (m Model) SetTimeLimit(timeLimit float64) Model {
	m, err := m.TrySetTimeLimit(timeLimit)
	must(err)
	return m
}

// TrySetMemoryLimit sets the memory limit for the optimization model, in MB.
func (m Model) TrySetMemoryLimit(memoryLimit float64) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetMemoryLimit"); err != nil {
		return m, err
	}
	return m, m.wrap("SetMemoryLimit", m.scip.setRealParam("limits/memory", memoryLimit), "limits/memory")
}

// SetMemoryLimit sets the memory limit in MB. It panics on failure.
func (m Model) SetMemoryLimit(memoryLimit float64) Model {
	m, err := m.TrySetMemoryLimit(memoryLimit)
	must(err)
	return m
}

// SetStrParam sets a SCIP string parameter.
func (m Model) SetStrParam(param, value string) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetStrParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetStrParam", m.scip.setStrParam(param, value), param)
}

// SetBoolParam sets a SCIP boolean parameter.
func (m Model) SetBoolParam(param string, value bool) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetBoolParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetBoolParam", m.scip.setBoolParam(param, value), param)
}

// SetIntParam sets a SCIP integer parameter.
func (m Model) SetIntParam(param string, value int32) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetIntParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetIntParam", m.scip.setIntParam(param, value), param)
}

// SetLongintParam sets a SCIP long integer parameter.
func (m Model) SetLongintParam(param string, value int64) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetLongintParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetLongintParam", m.scip.setLongintParam(param, value), param)
}

// SetRealParam sets a SCIP real parameter.
func (m Model) SetRealParam(param string, value float64) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetRealParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetRealParam", m.scip.setRealParam(param, value), param)
}

// TrySetCharParam sets a SCIP char parameter. value is a single byte;
// a character constant such as 'd' is accepted when it fits in a byte.
func (m Model) TrySetCharParam(param string, value byte) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetCharParam"); err != nil {
		return m, err
	}
	return m, m.wrap("SetCharParam", m.scip.setCharParam(param, value), param)
}

// SetCharParam sets a SCIP char parameter. It returns the error, as the
// other Set*Param methods do, because an unknown name or a rejected value
// is a normal outcome. TrySetCharParam is the same call.
func (m Model) SetCharParam(param string, value byte) (Model, error) {
	return m.TrySetCharParam(param, value)
}

// TryStrParam returns the value of a SCIP string parameter.
func (m Model) TryStrParam(param string) (string, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("StrParam"); err != nil {
		return "", err
	}
	v, err := m.scip.strParam(param)
	return v, m.wrap("StrParam", err, param)
}

// StrParam returns the value of a SCIP string parameter. It panics on failure.
func (m Model) StrParam(param string) string {
	v, err := m.TryStrParam(param)
	must(err)
	return v
}

// TryBoolParam returns the value of a SCIP boolean parameter.
func (m Model) TryBoolParam(param string) (bool, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("BoolParam"); err != nil {
		return false, err
	}
	v, err := m.scip.boolParam(param)
	return v, m.wrap("BoolParam", err, param)
}

// BoolParam returns the value of a SCIP boolean parameter. It panics on failure.
func (m Model) BoolParam(param string) bool {
	v, err := m.TryBoolParam(param)
	must(err)
	return v
}

// TryIntParam returns the value of a SCIP integer parameter.
func (m Model) TryIntParam(param string) (int32, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("IntParam"); err != nil {
		return 0, err
	}
	v, err := m.scip.intParam(param)
	return v, m.wrap("IntParam", err, param)
}

// IntParam returns the value of a SCIP integer parameter. It panics on failure.
func (m Model) IntParam(param string) int32 {
	v, err := m.TryIntParam(param)
	must(err)
	return v
}

// TryLongintParam returns the value of a SCIP long integer parameter.
func (m Model) TryLongintParam(param string) (int64, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("LongintParam"); err != nil {
		return 0, err
	}
	v, err := m.scip.longintParam(param)
	return v, m.wrap("LongintParam", err, param)
}

// LongintParam returns the value of a SCIP long integer parameter. It panics
// on failure.
func (m Model) LongintParam(param string) int64 {
	v, err := m.TryLongintParam(param)
	must(err)
	return v
}

// TryRealParam returns the value of a SCIP real parameter.
func (m Model) TryRealParam(param string) (float64, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("RealParam"); err != nil {
		return 0, err
	}
	v, err := m.scip.realParam(param)
	return v, m.wrap("RealParam", err, param)
}

// RealParam returns the value of a SCIP real parameter. It panics on failure.
func (m Model) RealParam(param string) float64 {
	v, err := m.TryRealParam(param)
	must(err)
	return v
}

// TryCharParam returns the value of a SCIP char parameter.
func (m Model) TryCharParam(param string) (byte, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("CharParam"); err != nil {
		return 0, err
	}
	v, err := m.scip.charParam(param)
	return v, m.wrap("CharParam", err, param)
}

// CharParam returns the value of a SCIP char parameter. It panics on failure.
func (m Model) CharParam(param string) byte {
	v, err := m.TryCharParam(param)
	must(err)
	return v
}

// TrySetPresolving sets the presolving emphasis.
func (m Model) TrySetPresolving(presolving ParamSetting) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetPresolving"); err != nil {
		return m, err
	}
	if presolving < ParamSettingDefault || presolving > ParamSettingOff {
		return m, m.invalid("SetPresolving", RetcodeInvalidData, "unknown ParamSetting")
	}
	return m, m.wrap("SetPresolving", m.scip.setPresolving(presolving), "")
}

// SetPresolving sets the presolving emphasis. It panics on failure.
func (m Model) SetPresolving(presolving ParamSetting) Model {
	m, err := m.TrySetPresolving(presolving)
	must(err)
	return m
}

// TrySetSeparating sets the separating emphasis.
func (m Model) TrySetSeparating(separating ParamSetting) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetSeparating"); err != nil {
		return m, err
	}
	if separating < ParamSettingDefault || separating > ParamSettingOff {
		return m, m.invalid("SetSeparating", RetcodeInvalidData, "unknown ParamSetting")
	}
	return m, m.wrap("SetSeparating", m.scip.setSeparating(separating), "")
}

// SetSeparating sets the separating emphasis. It panics on failure.
func (m Model) SetSeparating(separating ParamSetting) Model {
	m, err := m.TrySetSeparating(separating)
	must(err)
	return m
}

// TrySetHeuristics sets the heuristics emphasis.
func (m Model) TrySetHeuristics(heuristics ParamSetting) (Model, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("SetHeuristics"); err != nil {
		return m, err
	}
	if heuristics < ParamSettingDefault || heuristics > ParamSettingOff {
		return m, m.invalid("SetHeuristics", RetcodeInvalidData, "unknown ParamSetting")
	}
	return m, m.wrap("SetHeuristics", m.scip.setHeuristics(heuristics), "")
}

// SetHeuristics sets the heuristics emphasis. It panics on failure.
func (m Model) SetHeuristics(heuristics ParamSetting) Model {
	m, err := m.TrySetHeuristics(heuristics)
	must(err)
	return m
}

// ------------------------------------------------------------- numerics

// Eq checks equality using tolerance.
func (m Model) Eq(a, b float64) bool {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Eq"))
	return C.SCIPisEQ(m.scip.raw, C.double(a), C.double(b)) != 0
}

// Lt checks if a is less than b using tolerance.
func (m Model) Lt(a, b float64) bool {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Lt"))
	return C.SCIPisLT(m.scip.raw, C.double(a), C.double(b)) != 0
}

// Le checks if a is less than or equal to b using tolerance.
func (m Model) Le(a, b float64) bool {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Le"))
	return C.SCIPisLE(m.scip.raw, C.double(a), C.double(b)) != 0
}

// Gt checks if a is greater than b using tolerance.
func (m Model) Gt(a, b float64) bool {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Gt"))
	return C.SCIPisGT(m.scip.raw, C.double(a), C.double(b)) != 0
}

// Ge checks if a is greater than or equal to b using tolerance.
func (m Model) Ge(a, b float64) bool {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Ge"))
	return C.SCIPisGE(m.scip.raw, C.double(a), C.double(b)) != 0
}

// Eps returns SCIP's epsilon value.
func (m Model) Eps() float64 {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	must(m.guard("Eps"))
	return float64(C.SCIPepsilon(m.scip.raw))
}
