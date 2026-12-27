# Changelog

All notable changes to scipgo are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- A `Dockerfile` and `.dockerignore` that install Go 1.25 and SCIP 10.1.1
  on Ubuntu 22.04, matching CI, so `make verify` and the examples run
  without a local SCIP install. The default command is `make verify`.
  The official SCIP Ubuntu package is `linux/amd64`; Apple Silicon hosts
  need `--platform=linux/amd64`.
- Exact modeling from Go: `AddVarExact` / `TryAddVarExact` and
  `AddConsExact` / `TryAddConsExact` take `*big.Rat` bounds, objective
  coefficients, row coefficients and sides. A `nil` lower bound or
  left-hand side is minus infinity; a `nil` upper bound or right-hand
  side is plus infinity. `AddVar` and `AddCons` still take `float64` and,
  in exact mode, fail with an error that names the exact methods.
- `ThreadSafe` reports whether the SCIP this program was built against
  was compiled with `SCIP_THREADSAFE`. Parallel `Solve` calls on
  independent models need a thread-safe build; the binding adds no
  locking of its own.
- `Model.TryVarCopyOf` and `Model.VarCopyOf` map a parent `Variable` to
  its counterpart in a sub-SCIP copy, for `Copyable` plugins. The lookup
  is by name from `StageTransformed` onward, tries the transformed name
  first, and reports a missing counterpart as `false`. Duplicate variable
  names in the copy are rejected. Nested transformed copies are resolved
  through the extra `t_` prefixes, and adding a variable invalidates the
  duplicate-name cache.
- Per-variable and per-row event catches: `EventhdlrPlugin.CatchVarEvent`,
  `DropVarEvent`, `CatchRowEvent` and `DropRowEvent`, with `Try*` forms.
  Bound, objective, domain and row-change events now reach `Execute`.
  `Event.Row` returns the row of a row event, and `Event.Var` covers every
  per-variable event type. Variable catches survive an internal restart
  during the same `Solve` call. Row catches are dropped at every solve
  exit, including a restart; remaining catches are dropped when the solve
  finally exits. A catch whose object SCIP freed is forgotten. Catches
  are accepted only on handlers registered through the binding.
- `SetLeakFunc` to replace the process-wide hook that reports a `Model`
  collected without `Free`. The default writes one line to stderr naming
  where the model was created; passing `nil` restores that default.
- Presolvers written in Go: the `Presolver` interface, `NewPresolver` and
  `IncludePresolver`. A Go presolver runs in SCIP's presolving rounds and
  reports reductions through the existing `PresolResult`.
- Plugin listing and lookup for the remaining kinds: `BranchRules` and
  `FindBranchRule` with `SetBranchRulePriority`; `Nodesels` with
  `SetNodeselStdPriority` and `SetNodeselMemSavePriority`; `Pricers` and
  `FindPricer`; `Conshdlrs` and `FindConshdlr`, with `EnfoPriority` and
  `CheckPriority` on the wrapper; `Eventhdlrs` and `FindEventhdlr`; and a
  read-only `PropagatorPlugin` (`Priority`, `Freq`, `Timing`, call
  statistics) via `Propagators` and `FindPropagator`.
- Propagators written in Go, on that same `PropagatorPlugin`: the
  `Propagator` interface, the optional `PropagatorPresol` hook,
  `NewPropagator` and `IncludePropagator`, and `TightenVarLb` /
  `TightenVarUb` for the bound changes a propagator applies.
  `PropResultDelayNode` reports a postponed node.
- `Row.Release` and `TryRelease` for promptly releasing a binding-created
  row that will not be added.
- Char parameters: `SetCharParam`, `TrySetCharParam`, `CharParam` and
  `TryCharParam`. `SetParam` accepts a `byte`, or an ASCII rune when the
  parameter is a char, and `GetParam` accepts a `*byte`. A rune that does
  not fit in one ASCII byte is `RetcodeInvalidData`.
- `EventMaskGlobal`, the bits SCIP delivers through its global event
  filter, and `EventMask.String`, which names the set bits.
- Opt-in row retention: `Row.Capture` / `TryCapture` take an extra SCIP
  capture so a handle can outlive the callback that obtained it, until
  the matching `Row.Release` / `TryRelease` or until `FreeTransform` /
  `Model.Free`. Capture is a refcount. Uncaptured rows keep the previous
  callback-scoped lifetime and the post-add release of the binding's
  create capture.

### Changed

- `Model.Free` is required to release a SCIP instance. Callback `Model`s
  and handles hold the instance strongly, and the `runtime.KeepAlive`
  pins that guarded finalizer-driven release are gone. The finalizer
  remains a leak reporter: it warns (or panics, through `SetLeakFunc`)
  when a model is collected without `Free`, and it does not free C
  memory.
- Solving no longer installs SCIP's Ctrl-C handler. `misc/catchctrlc` is
  off for every instance the binding creates, so a host that uses
  `signal.Notify` or `signal.NotifyContext` receives SIGINT during
  `Solve`, `SolveContext` and `SolveConcurrent`, and the solve carries
  on. Programs that relied on Ctrl-C ending the solve early with a
  usable incumbent should cancel a context instead:

  ```go
  ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
  defer stop()
  solved, err := model.SolveContext(ctx)
  ```

  `SetBoolParam("misc/catchctrlc", true)` restores SCIP's own handler.
- Support SCIP 10.1.1. CI and the installation docs pin that release
  (`scipoptsuite_10.1.1-1+jammy_amd64.deb` on Ubuntu 22.04). Header
  enums, return codes, event masks and stage checks used by the binding
  are unchanged from 10.0.2. `SCIPgetStatus` is now safe in the INIT
  stage; the binding still treats a fresh model as `StatusUnknown`.
  After a node limit past the root, SCIP 10.1.1 may leave the current
  node LP infeasible, so reduced costs are reported only while that LP
  is optimal.
- The deprecated `Presolver` alias for `PresolverPlugin` is withdrawn.
  `Presolver` is now the interface a Go presolver implements, matching
  the other plugin kinds. Use `PresolverPlugin` for the wrapper.
- Including an event handler whose `GetEventMask` contains bits outside
  `EventMaskGlobal` fails with `RetcodeInvalidData` naming those bits.
  `EventMaskDisabled` is still accepted. `GetEventMask` must be stable
  through `EVENTINIT`.

### Fixed

- Refuse `EnableExactSolving` and `TryEnableExactSolving(true)` on SCIP
  older than 10.1. SCIP 10.0.x exact mode can report a solvable problem as
  infeasible; the error names the loaded library version and the 10.1.0
  minimum. Turning exact mode off is not version-gated. Normal solving
  still works on every SCIP 10.
- Release a variable or constraint when a later create step fails, including
  a refused `SCIPaddVar` / `SCIPaddCons` and a coefficient or term that
  cannot be added. The caller still receives the original error. Freeing
  the model no longer warns that original objects were not released.
- Keep per-variable event catches across an internal SCIP restart during
  a single `Solve` call. Restart `EXITSOL` no longer drops those
  subscriptions, so handlers that catch once keep receiving bound events
  and `DropVarEvent` still finds the catch. Row catches are still dropped
  before SCIP frees the LP rows.
- Reject a `Node` handle after SCIP deletes the underlying node.
  `NODEDELETE` tombstones make every `Node` method and every `Model`
  method that takes a `Node` report `RetcodeInvalidCall` (`node was
  deleted`) instead of passing a dangling pointer to C. Live handles
  (the focus node, its parent, open nodes passed to `Nodesel.Comp`)
  behave as before. Tombstones are purged at `FreeTransform` and
  instance teardown.
- Release binding-owned row captures after adds and during teardown,
  including rows created by sub-SCIP callbacks. Retained rows remain
  inspectable through SCIP's own capture.
- Verify copied instances with non-copied native identity markers so
  same-root address reuse cannot release a previous copy's stale rows.
- Apply full row liveness checks in `Row.Inner`, including after
  `FreeTransform` or copy destruction purges release records.

## [0.3.0] - 2026-09-13

### Added

- Exact solving: `EnableExactSolving` on a fresh model runs the whole
  solve in rational arithmetic; `Solution.ValExact` and `ObjValExact`
  return `*big.Rat`.
- Log routing per model: `SetLogFunc`, `SetLogWriter` and `SetLogger`
  deliver SCIP's output as whole lines to a callback, an `io.Writer` or a
  `*slog.Logger`. `SetErrorLogFunc` redirects SCIP's process-global error
  messages.
- Stopping a solve: `Interrupt` is safe to call from another goroutine;
  `SolveContext` and `SolveConcurrentContext` stop when a
  `context.Context` is done and return the interrupted model with its
  incumbent.
- Heuristic attribution: `CreateSolFor`, `CreateOrigSolFor` and
  `CreatePartialSolFor` record the creating heuristic on a solution;
  `Solution.Heuristic` reads it back. `HeuristicPlugin` reports
  `NBestSolsFound`.
- An error-returning `Try` form of every fallible method, alongside the
  panicking form. `*Error` carries the operation, stage, return code and
  detail; `*CallbackPanic` carries a panic recovered from a plugin
  callback.
- Query guards: every getter and handle method checks the model's
  liveness and the current stage before calling SCIP, and reports an
  `*Error` instead of letting SCIP continue into undefined behaviour.
  Liveness is judged by instance and problem generation, so handles from
  freed models, replaced problems, released transformed problems and
  other models are all detected.
- Guides under `docs/`, a contributing guide, this changelog, and
  runnable examples on pkg.go.dev.

### Fixed

- `BranchingCandidate.Frac` is SCIP's fractionality, in `[0, 1)`; it was
  a signed remainder and negative for negative LP values.
- `scip.SetParam` and `scip.GetParam` report every failure as `*Error`,
  including an unsupported Go type and an `int` outside the `int32` range,
  like the typed methods.
- `Prober.SolveLp`, `Prober.SolveLpWithPricing` and `Diver.SolveLp` report
  an LP solver error as `*Error` instead of a bare `Retcode`.

### Changed

- Plugin families are named after one stem each: `Heuristic`,
  `Separator`, `Nodesel`, `Eventhdlr`, `Conshdlr`, across interfaces,
  builders, wrappers and `Include*` methods. The former names remain as
  deprecated aliases.
- `AddSol` takes a `*Solution` and invalidates it.
- Plugin callbacks receive a cached wrapper for their model instead of
  allocating one per call.

### Deprecated

- `NewHeur`, `HeurBuilder`, `HeurPlugin`, `Heur`, `Heurs`, `FindHeur`,
  `SetHeurPriority`, `NewSepa`, `SepaBuilder`, `SourceSepa`,
  `SetSepaPriority`, `SetPresolPriority`, `Presolver`, `NodeSel`,
  `NodeSelBuilder`, `EventHdlrBuilder` and their `Try` forms, in favour
  of the unified names. They will be removed in v1.0.0.

## [0.2.1] - 2026-09-03

### Changed

- The plugin wrapper types carry a `Plugin` suffix: `BranchRulePlugin`,
  `ConshdlrPlugin`, `EventhdlrPlugin`, `NodeselPlugin`, `PricerPlugin`,
  `SeparatorPlugin`, `HeuristicPlugin`, `PresolverPlugin`. The
  `SCIP`-prefixed names from 0.2.0 remain as deprecated aliases.
- The cgo boundary helpers moved from `ffi.go` to `cgo.go`.

## [0.2.0] - 2026-09-03

### Added

- Nonlinear constraints: the `Expr` tree with `Variable.Expr`, `Const`,
  `Sum`, `Product`, `Pow` and the other SCIP expression handlers,
  `ParseExpr` for SCIP's text syntax, `AddConsNonlinear`, and
  `ConsBuilder.Expression`.
- Getters for SCIP's built-in plugins: `Heuristics`, `Separators`,
  `Presolvers`, `FindHeuristic`, `FindSeparator`, `FindPresolver`, with
  priorities, frequencies and call statistics.

## [0.1.0] - 2026-09-03

### Added

- Initial port of russcip: the `Model` API, variable, constraint and row
  builders, the seven plugin kinds, probing and diving, the datastore,
  concurrent solving, and the example programs.

[0.3.0]: https://github.com/egoisutolabs/scipgo/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/egoisutolabs/scipgo/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/egoisutolabs/scipgo/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/egoisutolabs/scipgo/releases/tag/v0.1.0
