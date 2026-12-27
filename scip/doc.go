// Copyright (c) 2026 Egoisuto Labs. MIT License, see LICENSE.
// Ported from russcip (https://github.com/scipopt/russcip), Apache-2.0.

// Package scip is a Go binding for SCIP, the solver for mixed integer
// (nonlinear) programming from Zuse Institute Berlin.
//
// It links against an installed libscip through cgo; SCIP 10 is required and
// is not bundled. The API follows the Rust crate russcip closely: a Model is
// built with AddVar/AddCons or the builder types (NewVar, NewCons, NewRow),
// solved with Solve, and queried for solutions and statistics.
//
//	model := scip.DefaultModel().Minimize()
//	defer model.Free()
//	x := model.AddVar(0, 1, 1, "x", scip.VarTypeBinary)
//	y := model.AddVar(0, 1, 2, "y", scip.VarTypeBinary)
//	model.AddCons([]scip.Variable{x, y}, []float64{1, 1}, 1, 1, "c")
//	solved := model.Solve()
//	fmt.Println(solved.Status(), solved.ObjVal())
//
// Nonlinear constraints are stated as expression trees: Variable.Expr, Const,
// Sum, Product, Pow and friends build an Expr, and Model.AddConsNonlinear or
// ConsBuilder.Expression adds it. ParseExpr accepts SCIP's own syntax.
//
// Custom plugins (BranchRule, Conshdlr, Eventhdlr, Heuristic, Nodesel,
// Pricer, Presolver, Propagator, Separator) are Go interfaces registered
// through Model.Add or the Include* methods. A plugin that also implements
// Copyable is copied into the sub-SCIPs SCIP creates for LNS heuristics and
// SolveConcurrent workers. VarCopyOf maps a parent variable onto that copy.
// Panics inside a callback are captured and re-raised from the enclosing Solve.
//
// SCIP's log can be routed into Go per model — SetLogFunc delivers whole
// lines to a callback, SetLogWriter and SetLogger adapt it to an io.Writer
// or a *slog.Logger — and must be installed before the problem is
// transformed (stage Init or Problem, i.e. before the first Solve). Error
// messages are process-global instead: SetErrorLogFunc redirects them for
// the whole process. See docs/logging.md in the repository.
//
// Every Model method that can fail against SCIP has two forms. The Try*
// method returns an error: an *Error carrying the operation, SCIP stage and
// Retcode for a solver failure, or a *CallbackPanic when a plugin callback
// panicked during a solve. The plain method panics with that same value.
// errors.Is(err, scip.RetcodeInvalidCall) works on either. Calls on a freed
// Model, on a handle whose transformed problem was released by
// FreeTransform, on a handle from another model, or in a stage SCIP does not
// permit for that query, produce an *Error rather than undefined behaviour
// inside SCIP; queries panic with it, Try* forms return it.
//
// The guides under docs/ in the repository cover installation, modeling,
// solving, plugins and the rest in more depth than this overview.
//
// A Model and every handle derived from it belong to one goroutine. SCIP
// instances are released by Model.Free. A model collected without Free is
// reported as a leak through SetLeakFunc (one line on stderr by default)
// and then freed by a finalizer. Concurrent solves are serialised
// across goroutines because SCIP's thread pool is a process-wide global.
//
// # Stopping a solve
//
// Interrupt asks a running solve to stop at the next opportunity and is the
// one Model method safe to call from another goroutine. SolveContext and
// SolveConcurrentContext wrap that in a context.Context: when it is done they
// stop the solve and return the context error wrapped in an *Error alongside
// the interrupted model, whose status is StatusUserInterrupt and whose
// incumbent, if any, is still available. A stop is noticed between nodes,
// presolve rounds, LP iterations and pricing rounds; the workers of a
// concurrent solve, which are separate SCIP instances stopped through a
// relayed event handler, at node, presolve-round and LP-solve boundaries
// instead, since SCIP emits no events inside their pricing loops. A single
// long operation, such as a big root LP or a slow plugin callback, delays it
// until that operation returns, and a plugin can check its own context
// between callbacks. A concurrent solve is stopped through an event handler
// the binding includes automatically; one caveat applies, documented on
// SolveConcurrentContext.
package scip
