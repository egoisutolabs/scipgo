# Presolvers

A presolver reduces the problem before branch-and-bound: it tightens
domains, and, once those APIs exist, can fix variables, aggregate them and
delete constraints. Use one when the reduction belongs to the whole
problem rather than to a constraint type or a node.

`PresolverPlugin` already listed SCIP's built-in presolvers. A Go type
that implements `Presolver` is registered the same way as the other plugin
kinds and shows up in that list.

## Interface

```go
type Presolver interface {
	Presolve(model Model, presol PresolverPlugin, round int) PresolResult
}
```

`round` is the number of presolving rounds already done, so the first call
sees 0. The callback is not told which bit of the timing mask fired, or
how much other presolvers have changed since its last call. The mask it
was registered with is a builder setting; `PresolverPlugin` reports the
name, description, priority, round limit and call statistics.

`PresolResult` is the same struct a propagator's presolve hook returns:

| Status | Meaning |
| --- | --- |
| `PresolStatusSuccess` | Found a reduction |
| `PresolStatusDidNotFind` | Searched, found nothing |
| `PresolStatusDidNotRun` | Skipped |
| `PresolStatusCutoff` | The problem is infeasible |
| `PresolStatusUnbounded` | The problem is unbounded |
| `PresolStatusDelayed` | Documented by SCIP, rejected by SCIP 10 for this callback |

Returning `PresolStatusDelayed` fails the solve with a `*CallbackPanic`.
SCIP 10's presolver exec does not accept that code, despite the header
listing it.

The counts on `PresolResult` are the reductions this call performed. SCIP
adds them to its running totals. `TightenVarLb` and `TightenVarUb` do not
update those counters: a bound change has to be reported in
`PresolResult.NChgBds`.

## Registration

```go
model.Add(scip.NewPresolver(&cap{}).
	Name("capx").
	Desc("x <= 4").
	Priority(100000).                 // default
	MaxRounds(-1).                    // default: no limit
	Timing(scip.PresolTimingAlways))  // default
```

`Timing` is a mask; combine values with `|`:

| Timing | Called |
| --- | --- |
| `PresolTimingFast` | Fast methods |
| `PresolTimingMedium` | More expensive methods |
| `PresolTimingExhaustive` | Most expensive methods |
| `PresolTimingFinal` | Final round, after the others |

The default timing is `PresolTimingAlways` (fast, medium and exhaustive,
not the final round). A priority of 100000, the default, is the same
default a propagator's presolve hook uses. Built-in presolvers run in
descending priority order; raise the priority when the reduction has to
happen before a built-in one.

Names must be unique among presolvers, including SCIP's own.
`Presolvers` and `FindPresolver` return this same `PresolverPlugin`,
including for SCIP's built-in presolvers.

## Tightening a bound

```go
func (c *cap) Presolve(model scip.Model, _ scip.PresolverPlugin, _ int) scip.PresolResult {
	x := c.x
	if tx, ok := c.x.Transformed(); ok {
		x = tx
	}
	infeasible, tightened, err := model.TryTightenVarUb(x, 4)
	if err != nil {
		panic(err)
	}
	if infeasible {
		return scip.PresolResult{Status: scip.PresolStatusCutoff}
	}
	if !tightened {
		return scip.PresolResult{Status: scip.PresolStatusDidNotFind}
	}
	// The tightening calls do not update SCIP's presolve counters.
	return scip.PresolResult{Status: scip.PresolStatusSuccess, NChgBds: 1}
}
```

Tighten the variable from `Variable.Transformed` when it exists: during
presolving that is the variable the transformed problem solves with.

Built-in presolve methods at a higher priority can finish the problem
before a presolver at the default priority runs. `pseudoobj` (presolve
priority 6000000) does this once a heuristic has a solution it can prove
optimal, and SCIP then skips every later presolver. Raise `Priority` above
that when the reduction has to happen first. A heuristic that runs before
presolving can also store a solution that stays incumbent after the bound
moves, so turn heuristics off when the presolver's bound is supposed to be
the one the solver finds.

Give the variable a constraint that locks the bound you tighten. On an
unconstrained maximization, SCIP's `dualfix` propagator fixes the variable
at its upper bound, and a later tightening is infeasible.

Fixing, aggregating and deleting constraints (`SCIPfixVar`,
`SCIPaggregateVars`, `SCIPdelCons`) are not exposed yet, so a presolver
today tightens bounds and reports the counts.

## Copies

A presolver that implements `Copyable` is copied into sub-SCIPs. `Copy`
returns the value to include. See the
[plugin overview](README.md#copies-and-sub-scips).

Go presolvers are not marked safe for exact solving, so SCIP skips them
while exact mode is on.
