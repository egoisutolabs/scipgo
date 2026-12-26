package scip

/*
#include "helpers.h"
*/
import "C"

import "runtime"

// Presolver reduces the problem during SCIP's presolving rounds. SCIP
// calls Presolve with the current round number (0 in the first round).
// Implementations that hold mutable state should use a pointer receiver.
//
// A presolver may also implement Copyable, to be copied into sub-SCIPs.
// The callback receives the same PresolverPlugin that Presolvers and
// FindPresolver return.
//
// Presolve's result counts are the reductions this call performed.
// TightenVarLb and TightenVarUb do not update them: a bound change has to
// be reported in PresolResult.NChgBds or SCIP will not count it.
type Presolver interface {
	Presolve(model Model, presol PresolverPlugin, round int) PresolResult
}

// PresolverPlugin is a wrapper for a SCIP presolver plugin. Obtain one via
// Model.FindPresolver or Model.Presolvers, or receive it in a Presolver
// callback.
type PresolverPlugin struct {
	raw  *C.SCIP_PRESOL
	scip *Scip // keeps the owning instance alive and identifies it
}

// live panics with *Error unless the wrapper is usable; see handleErr.
func (h PresolverPlugin) live(op string) {
	mustLive(op, "PresolverPlugin", h.raw != nil, h.scip, genNone, true)
}

// Inner returns the raw pointer to the underlying SCIP_PRESOL.
func (p PresolverPlugin) Inner() *C.SCIP_PRESOL { return p.raw }

// Name returns the name of the presolver.
func (p PresolverPlugin) Name() string {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.Name")
	return goString(C.SCIPpresolGetName(p.raw))
}

// Desc returns the description of the presolver.
func (p PresolverPlugin) Desc() string {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.Desc")
	return goString(C.SCIPpresolGetDesc(p.raw))
}

// Priority returns the priority of the presolver.
func (p PresolverPlugin) Priority() int32 {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.Priority")
	return int32(C.SCIPpresolGetPriority(p.raw))
}

// MaxRounds returns the maximal number of presolving rounds the presolver
// participates in; -1 means no limit.
func (p PresolverPlugin) MaxRounds() int32 {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.MaxRounds")
	return int32(C.SCIPpresolGetMaxrounds(p.raw))
}

// NCalls returns the number of times the presolver was called.
func (p PresolverPlugin) NCalls() int {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.NCalls")
	return int(C.SCIPpresolGetNCalls(p.raw))
}

// Time returns the time spent in the presolver, in seconds.
func (p PresolverPlugin) Time() float64 {
	defer runtime.KeepAlive(p.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	p.live("PresolverPlugin.Time")
	return float64(C.SCIPpresolGetTime(p.raw))
}
