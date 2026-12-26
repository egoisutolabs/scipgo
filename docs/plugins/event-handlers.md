# Event handlers

An event handler is called when something happens during the solve: a node
is focused, an LP is solved, a new incumbent is found. Use one to collect
statistics, drive a progress display, or react to a new solution.

`Eventhdlrs` lists every event handler in the model, including SCIP's
`softtimelimit`, `estim` and `solvingphase`. `FindEventhdlr` fetches one
by name.

## Interface

```go
type Eventhdlr interface {
	// GetEventMask returns the global events to subscribe to.
	GetEventMask() EventMask
	// Execute is called once per event.
	Execute(model Model, eventhdlr EventhdlrPlugin, event Event)
}
```

The mask is a bit set; combine values with `|`. The binding subscribes
with SCIP's global catch when the solve starts, so the events that arrive
are the global ones. `EventMaskGlobal` is that set; `GetEventMask` must
be a subset of it. `IncludeEventhdlr` and `TryIncludeEventhdlr` reject
any other bit with `RetcodeInvalidData` and a detail that names the
offending bits (`EventMask.String`). `EventMaskDisabled` is allowed: the
handler then receives events only through per-object catches.
`GetEventMask` must return the same mask at include time and at
`EVENTINIT`; a later mask with bits outside `EventMaskGlobal` is
rejected as well. Users can write `m & EventMaskGlobal` to keep only
the global bits.

| Mask | Fires when |
| --- | --- |
| `EventMaskNodeFocused` | A node becomes the focus node |
| `EventMaskNodeFeasible`, `EventMaskNodeInfeasible`, `EventMaskNodeBranched` | A node is finished: its LP was feasible, it was cut off, or it was branched on. `EventMaskNodeSolved` is their union |
| `EventMaskNodeDelete` | A node is deleted from the tree |
| `EventMaskFirstLpSolved`, `EventMaskLpSolved` | The node's first LP, or any LP, was solved. `EventMaskLpEvent` is the union |
| `EventMaskBestSolFound`, `EventMaskPoorSolFound` | A new incumbent, or a feasible but worse solution, was found. `EventMaskSolFound` is the union |
| `EventMaskPresolveRound` | A presolving round finished |
| `EventMaskVarAdded` | A variable was added to the transformed problem |
| `EventMaskDualBoundImpr` | The global dual bound improved |
| `EventMaskRowAddedSepa`, `EventMaskRowDeletedSepa` | A row was added to or removed from SCIP's separation storage |
| `EventMaskRowAddedLp`, `EventMaskRowDeletedLp` | A row was added to or removed from the LP |
| `EventMaskSync` | A concurrent-solve synchronisation happened |

`GetEventMask` is the global subscription. Per-variable events, such as
bound changes, objective changes and `EventMaskVarDeleted`, and per-row
coefficient, constant and side changes are delivered only after the
handler catches them on a specific `Variable` or `Row`; see below.

`Event.EventType` says which event fired, `EventMask.Matches` tests it,
`EventMask.String` names the set bits, `Event.Var` returns the variable
for a variable event, and `Event.Row` returns the row for a row event.

## Registration

```go
model.Add(scip.NewEventhdlr(handler).Name("progress").Desc("logs incumbents"))
```

There are no priorities or frequencies; every registered handler receives
every event in its mask.

## Example: watching incumbents

```go
type incumbents struct {
	seen []float64
}

func (h *incumbents) GetEventMask() scip.EventMask { return scip.EventMaskBestSolFound }

func (h *incumbents) Execute(model scip.Model, _ scip.EventhdlrPlugin, _ scip.Event) {
	if sol, ok := model.BestSol(); ok {
		h.seen = append(h.seen, sol.ObjVal())
	}
}
```

After the solve, `h.seen` holds the sequence of incumbent objective values,
in the order they were found. `examples/node_event_handler` does the same
for `EventMaskNodeFocused` and checks the count against `NNodes`.

## Per-variable and per-row events

Bound, objective, hole, implication, type, unlock and deletion events
belong to one transformed variable. Coefficient, constant and side
changes belong to one row. Subscribe from inside any callback of the
handler:

```go
func (h *bounds) Execute(model scip.Model, hdlr scip.EventhdlrPlugin, event scip.Event) {
	if event.EventType() == scip.EventMaskNodeFocused && !h.caught {
		h.caught = true
		for _, v := range model.Vars() {
			hdlr.CatchVarEvent(v, scip.EventMaskBoundTightened)
		}
		return
	}
	if event.EventType().Matches(scip.EventMaskBoundTightened) {
		if v, ok := event.Var(); ok {
			h.seen = append(h.seen, v.Name())
		}
	}
}
```

`CatchVarEvent`, `DropVarEvent`, `CatchRowEvent` and `DropRowEvent` have
`Try*` forms that return `error`. They apply only to a handler registered
through this binding: a wrapper from `FindEventhdlr` or `Eventhdlrs` for
one of SCIP's own handlers is `RetcodeInvalidData`. The variable must be a
transformed handle: an original-problem `Variable` is `RetcodeInvalidData`.
The mask must contain only the matching per-object bits (`EventMaskVarChanged`
for variables, `EventMaskRowChanged` for rows). The call is permitted from
`Transforming` through `FreeTrans`.

The binding records every catch. Variable catches survive an internal
SCIP restart during the same `Solve` call, so a handler that subscribed
once with the `!h.caught` pattern keeps receiving bound and other
per-variable events after the restart, and `DropVarEvent` still finds
the catch. Row catches are dropped at every solve exit, including a
restart, because SCIP then resets the LP and the cut pool. Remaining
catches are dropped when the solve finally exits, so `FreeTransform`
stays valid even if the handler never unsubscribes. If SCIP frees the
variable or row first, the binding forgets that catch and does not drop
it against freed memory. After a restart, catch rows again if the
handler still needs their events.

A handler that implements `Copyable` is copied into sub-SCIPs without its
catches. The copy re-catches from its own first global callback, using the
copy's variables and rows.

## Notes

- The handler runs synchronously in the solver; keep it fast.
- Reading the tree in a node event is fine: `model.FocusNode()` is the
  node the event is about for `EventMaskNodeFocused`.
- A handler that implements `Copyable` is copied into sub-SCIPs and
  concurrent workers and receives their events too, on their threads.
  Without `Copy` it sees only the main solve, which is usually what a
  progress display wants. Per-object catches are not copied with it; the
  copy re-establishes them itself.
- The binding registers event handlers of its own: `scipgo_interrupt`
  relays `Interrupt` into concurrent workers, and `scipgo_nodes` records
  `NODEDELETE` so a retained `Node` reports an error after SCIP frees it.
  Those names are reserved.
