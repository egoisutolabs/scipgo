# Tree and LP access

What a plugin can see of the branch-and-bound tree and the LP relaxation
while a solve is running. Everything on this page is meaningful in the
Solving stage; outside it, the accessors return nil or report a
`*scip.Error`, never garbage.

## Nodes

```go
node := model.FocusNode() // the node being processed; panics if there is none
```

| Method | Returns |
| --- | --- |
| `Number` | The node's number, unique for the run and stable; use it as a key |
| `Depth` | Depth in the tree, 0 at the root |
| `LowerBound` | The node's dual bound |
| `Parent` | The parent, and false at the root |
| `NChildren`, `Children` | The children; `Children` is only available for the focus node |

The open nodes are reachable through the model: `Children`, `Siblings`
and `Leaves` list them by relation to the focus node; `BestNode`,
`BestChild`, `BestSibling`, `BestLeaf`, `PrioChild`, `PrioSibling` and
`BestBoundNode` pick one and return nil when there is none.
`NodeGetNAddedConss(&node)` counts the constraints attached to a node.

Bound changes for a specific node are made with `SetLbNode(&node, v, lb)`
and `SetUbNode(&node, v, ub)`, constraints with `AddConsNode(&node, cons)`
and, for the focus node, `AddConsLocal(cons)`. `CreateChild` creates a
child of the focus node; a [branch rule](plugins/branch-rules.md) uses it
for custom branching.

## The LP

| Method | Returns |
| --- | --- |
| `LpStatus` | `LPStatusOptimal`, `LPStatusInfeasible`, `LPStatusUnbounded`, `LPStatusIterLimit`, ... |
| `LpObjVal` | Objective value of the current LP |
| `CurrentVal(v)` | The variable's value in the current LP solution, or pseudo solution when no LP was solved |
| `NLpIterations` | Simplex iterations so far |
| `Eps`, `Eq`, `Lt`, `Le`, `Gt`, `Ge` | SCIP's epsilon and tolerance-aware comparisons |

Use the tolerance comparisons instead of `==` on LP values: `model.Eq(x,
1)` is true for `0.9999999`.

## Variables during the solve

`model.Vars()` returns the transformed variables, the ones the LP works
with. Each answers:

| Method | Returns |
| --- | --- |
| `LbLocal`, `UbLocal` | Bounds at the current node |
| `LbGlobal`, `UbGlobal` | Bounds valid everywhere |
| `Lb`, `Ub` | The local bounds |
| `Status` | `VarStatusColumn` for a variable in the LP, `VarStatusFixed`, `VarStatusAggregated`, ... |
| `IsActive`, `IsInLP`, `IsDeleted` | Status queries |
| `Col` | The LP column, if the variable is a column variable |
| `Redcost` | Reduced cost and whether one is available, which requires the node LP to be solved |
| `Transformed` | For an original variable: its transformed counterpart |

Presolving may fix, aggregate or delete variables, so the transformed set
differs from the original one. Hold on to the original `Variable` values
from model construction and call `Transformed` when you need the working
one; or resolve a branching candidate with `VarInProb`.

## Rows

A `Row` is a linear inequality in the LP: a constraint's row, a cut, or a
row you created.

| Method | Returns |
| --- | --- |
| `Name`, `Lhs`, `Rhs` | Identity and sides |
| `Cols`, `NNonZeroes` | The columns with nonzero coefficients |
| `Dual`, `FarkasDual` | Dual value in the current LP, or Farkas multiplier for an infeasible LP |
| `BasisStatus` | `BasisStatusBasic`, `BasisStatusLower`, `BasisStatusUpper`, `BasisStatusZero` |
| `IsInLP`, `IsInGlobalCutPool`, `LpPosition` | Where the row currently is |
| `IsLocal`, `IsModifiable`, `IsRemovable`, `IsIntegral` | Flags |
| `Age`, `ActiveLPCount`, `NLpSinceCreate`, `Depth`, `Rank` | Statistics SCIP keeps for cut management |
| `OriginType`, `Constraint` | Who created the row, and the constraint if it came from one |
| `SetCoeff`, `SetRank` | Mutators, for rows you created |
| `Capture`, `Release` | Opt-in retention past callback scope, and the matching drop |

A constraint's row is reached through `Constraint.Row`; for a linear
constraint `DualSol` and `FarkasDualSol` on the constraint itself are
shortcuts to the row's duals.

Create a row with the builder while solving:

```go
row := scip.NewRow().Name("cut").Le(1).Local(false).Removable(true).
	Source(scip.SourceSeparator(sepa)).AddToSolving(model)
row.SetCoeff(x, 1)
row.SetCoeff(y, 1)
infeasible := model.AddCut(row, false)
```

`Source` attributes the row to a separator, constraint handler or
constraint, which is what SCIP's statistics report. `SeparatorPlugin` and
`ConshdlrPlugin` also have `CreateEmptyRow` for the same purpose. Rows
can also be added to a probing or diving LP with `AddRow` on the session.

Ownership: the create call hands the binding one SCIP capture per row.
The binding releases that capture after a successful `AddCut`,
`Prober.AddRow` or `Diver.AddRow`. If SCIP retains the row, its own capture
keeps the row alive and inspectable; `AddCut` can also succeed after
filtering a cut without retaining it. A row created but never
added is released at `FreeTransform` or model free — or immediately with
`Row.Release`/`TryRelease` if you know it will not be added. Rows reached
through queries (`Constraint.Row`, `Col.Rows`) were never the binding's to
release and `TryRelease` refuses them; the same holds for a row that was
already added or released. A row whose final capture the binding dropped
deterministically — `Row.Release`, or the teardown of a row that was never
added — is dead: every further operation on its handle returns
`RetcodeInvalidCall`, even after the address is reused for a fresh row
(handles carry the incarnation of the allocation they saw). Retained rows
are not marked dead merely because the binding released its capture: SCIP's
capture keeps them inspectable while it uses them.

To keep a row past the callback that obtained it, call `Row.Capture` (or
`TryCapture`). Each successful `Capture` takes one extra SCIP capture and
must be paired with `Release` / `TryRelease`. Capture is a refcount, not
an idempotent flag: two captures need two releases. The captured handle
stays valid until the last matching `Release`, or until `FreeTransform` or
`Model.Free` drops any capture still outstanding. `Release` of an
uncaptured query row, and a second `Release` after the last capture is
gone, return an error and do not call `SCIPreleaseRow` unbalanced. If the
last capture was the one keeping the row alive, the handle is tombstoned
and every later method reports `RetcodeInvalidCall` (`row was released`).
Uncaptured rows keep the previous lifetime: the binding still releases its
create capture after a successful add, and query rows stay callback-scoped.

## Columns

A `Col` is a variable's column in the LP, reached with `Variable.Col`:

| Method | Returns |
| --- | --- |
| `Var`, `Index`, `VarProbindex` | Identity |
| `Lb`, `Ub`, `Obj` | Bounds and objective in the LP |
| `PrimalSol`, `Redcost` | LP value and reduced cost (with availability) |
| `BasisStatus`, `IsInLP`, `LpPos`, `LpDepth` | Position in the LP |
| `Rows`, `Vals`, `NNonZeros`, `NLpNonZeros` | The nonzero entries |
| `MinPrimalSol`, `MaxPrimalSol`, `Age`, `NStrongBranches`, `StrongBranchingNode` | History |
| `IsIntegral`, `IsRemovable` | Flags |

Rows, columns and nodes exist only inside the solve, and not necessarily
for all of it. SCIP releases an uncaptured row once it has left the LP and
the cut pool; the binding does not detect that earlier release, so keep an
uncaptured `Row` handle only while SCIP still exposes it, call
`Row.Capture` if the handle must live longer, and store the row's name
for later reference.

A `Node` is different: the binding watches SCIP's `NODEDELETE` event and
marks the handle dead when SCIP is about to free the node. Every `Node`
method, and every `Model` method that takes a `Node`, then reports
`RetcodeInvalidCall` with detail `node was deleted` instead of reading
freed memory. Processing a node does not by itself delete it: an inner
node stays live while it remains in the tree, and after a solve that
stops on a limit the open nodes and their ancestors are still usable.
A completed solve, a cut-off leaf, a finished subtree and a restart all
delete nodes, and the suite observes `NODEDELETE` for those cases.
`FreeTransform` also tears the tree down; handles from that transform
are already dead by generation, and the tombstone table is purged.
`Node.Number()` remains the stable key for anything you need after the
node is gone. After the solve ends but before `FreeTransform`, the LP
data is still there for statistics.
