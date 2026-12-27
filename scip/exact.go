package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"fmt"
	"math/big"
	"runtime"
	"unsafe"
)

// exactSolvingMinMajor and exactSolvingMinMinor are the oldest SCIP that
// exact mode is offered on. SCIP 10.0.x can report a solvable problem as
// infeasible in exact mode; 10.1.0 returns the correct status.
const (
	exactSolvingMinMajor   = 10
	exactSolvingMinMinor   = 1
	exactSolvingMinVersion = "10.1.0"
)

// scipLibraryVersion reports the loaded libscip version. The getters take
// no SCIP instance; they read the linked library.
func scipLibraryVersion() (major, minor, tech int) {
	return int(C.SCIPmajorVersion()), int(C.SCIPminorVersion()), int(C.SCIPtechVersion())
}

func formatSCIPVersion(major, minor, tech int) string {
	return fmt.Sprintf("%d.%d.%d", major, minor, tech)
}

// exactSolvingVersionDetail returns a detail string when major.minor.tech
// is older than 10.1, naming both the version found and the minimum
// required. An empty string means the version is new enough.
func exactSolvingVersionDetail(major, minor, tech int) string {
	if major > exactSolvingMinMajor || (major == exactSolvingMinMajor && minor >= exactSolvingMinMinor) {
		return ""
	}
	return fmt.Sprintf("exact solving requires SCIP %s or later; loaded library is %s",
		exactSolvingMinVersion, formatSCIPVersion(major, minor, tech))
}

// exactSolvingVersionError is the *Error TryEnableExactSolving returns when
// the given library version cannot run exact mode.
func (m Model) exactSolvingVersionError(major, minor, tech int) error {
	detail := exactSolvingVersionDetail(major, minor, tech)
	if detail == "" {
		return nil
	}
	return m.invalid("EnableExactSolving", RetcodeInvalidCall, detail)
}

// TryEnableExactSolving enables or disables SCIP's exact solving mode, in
// which the solver works in rational arithmetic end to end: LP solves,
// bounds and solutions carry no floating-point roundoff. SCIP only allows
// the switch in the Init stage — before plugins are included or a problem is
// created or read — so call it on a fresh Model; the whole solve then runs
// exact. Enabling requires SCIP 10.1.0 or later: 10.0.x can report a
// solvable problem as infeasible in exact mode, so TryEnableExactSolving(true)
// returns an *Error naming the loaded library version and the 10.1.0
// minimum. Disabling is not version-gated. In exact mode Solution.ValExact
// and Model.ObjValExact report the rational values; the float64 accessors
// return their projections.
func (m Model) TryEnableExactSolving(enable bool) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("EnableExactSolving"); err != nil {
		return err
	}
	if st := m.scip.stage(); st != StageInit {
		return m.invalid("EnableExactSolving", RetcodeInvalidCall,
			"exact solving mode can only be switched on a fresh model (stage Init)")
	}
	if enable {
		major, minor, tech := scipLibraryVersion()
		if err := m.exactSolvingVersionError(major, minor, tech); err != nil {
			return err
		}
	}
	return m.call("EnableExactSolving", C.scipgo_enableExact(m.scip.raw, cBool(enable)))
}

// EnableExactSolving enables SCIP's exact solving mode; see
// TryEnableExactSolving. It panics on failure.
func (m Model) EnableExactSolving() Model {
	must(m.TryEnableExactSolving(true))
	return m
}

// ratExact parses the helper's malloc'd string into a Rat and frees it;
// m is the model the error, if any, is reported through.
func (m Model) ratExact(op string, cs *C.char, err error) (*big.Rat, error) {
	if err != nil {
		return nil, err
	}
	if cs == nil {
		return nil, m.invalid(op, RetcodeError, "no exact value")
	}
	str := goString(cs)
	C.free(unsafe.Pointer(cs))
	r, ok := new(big.Rat).SetString(str)
	if !ok {
		return nil, m.invalid(op, RetcodeInvalidData, "unparsable rational "+str)
	}
	return r, nil
}

// TryValExact returns the value of a variable in the solution as an exact
// rational. Only solutions of a solve in exact mode (see
// TryEnableExactSolving) carry rational values; on any other instance the
// call is rejected rather than crashing SCIP, which has no exact value to
// report.
func (s Solution) TryValExact(v Variable) (*big.Rat, error) {
	defer runtime.KeepAlive(s.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	m := Model{scip: s.scip}
	if err := m.checkHandle("Solution.ValExact", "Solution", s.raw != nil, s.scip, s.gen, s.orig); err != nil {
		return nil, err
	}
	if C.SCIPisExact(s.scip.raw) == 0 {
		return nil, m.invalid("Solution.ValExact", RetcodeInvalidCall, "solution was not produced by an exact solve")
	}
	if err := m.checkVars("Solution.ValExact", v); err != nil {
		return nil, err
	}
	var cs *C.char
	rc := C.scipgo_solValExact(s.scip.raw, s.raw, v.raw, &cs)
	return m.ratExact("Solution.ValExact", cs, m.call("Solution.ValExact", rc))
}

// ValExact returns the value of a variable in the solution as an exact
// rational; see TryValExact. It panics on failure.
func (s Solution) ValExact(v Variable) *big.Rat {
	r, err := s.TryValExact(v)
	must(err)
	return r
}

// TryObjValExact returns the objective value of the solution as an exact
// rational; see TryValExact for when that exists.
func (s Solution) TryObjValExact() (*big.Rat, error) {
	defer runtime.KeepAlive(s.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	m := Model{scip: s.scip}
	if err := m.checkHandle("Solution.ObjValExact", "Solution", s.raw != nil, s.scip, s.gen, s.orig); err != nil {
		return nil, err
	}
	if C.SCIPisExact(s.scip.raw) == 0 {
		return nil, m.invalid("Solution.ObjValExact", RetcodeInvalidCall, "solution was not produced by an exact solve")
	}
	var cs *C.char
	rc := C.scipgo_solOrigObjExact(s.scip.raw, s.raw, &cs)
	return m.ratExact("Solution.ObjValExact", cs, m.call("Solution.ObjValExact", rc))
}

// ObjValExact returns the objective value of the solution as an exact
// rational; see TryObjValExact. It panics on failure.
func (s Solution) ObjValExact() *big.Rat {
	r, err := s.TryObjValExact()
	must(err)
	return r
}

// ratString returns the text passed to SCIPrationalSetString. A nil bound or
// side is left as a nil C string so the helper can install infinity.
func ratString(r *big.Rat) *C.char {
	if r == nil {
		return nil
	}
	return cString(r.RatString())
}

func freeRatStrings(cs []*C.char) {
	for _, c := range cs {
		freeCString(c)
	}
}

func (m Model) requireExactMode(op, hint string) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if C.SCIPisExact(m.scip.raw) == 0 {
		return m.invalid(op, RetcodeInvalidCall, hint)
	}
	return nil
}

func (m Model) rejectFloatInExactMode(op, hint string) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if C.SCIPisExact(m.scip.raw) != 0 {
		return m.invalid(op, RetcodeInvalidCall, hint)
	}
	return nil
}

// Stages in which SCIP can create a variable with exact data and add it.
// SCIPcreateConsBasicExactLinear captures its variables before it reports an
// invalid stage, so exact adds also refuse a bad stage before reaching C.
func exactVarAddStage(st Stage) bool {
	switch st {
	case StageProblem, StageTransforming, StageInitPresolve, StagePresolving,
		StageExitPresolve, StagePresolved, StageSolving:
		return true
	}
	return false
}

func exactConsAddStage(st Stage) bool {
	switch st {
	case StageProblem, StageTransforming, StageInitPresolve, StagePresolving,
		StageExitPresolve, StagePresolved, StageInitSolve, StageSolving, StageExitSolve:
		return true
	}
	return false
}

func (m Model) guardExactAddStage(op string, ok bool) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if ok {
		return nil
	}
	return m.invalid(op, RetcodeInvalidCall, "cannot add exact data in this stage")
}

// TryAddVarExact adds a variable whose bounds and objective coefficient are
// exact rationals. A nil lb means minus infinity and a nil ub means plus
// infinity; a nil obj is RetcodeInvalidData. The model must already be in
// exact mode (see TryEnableExactSolving). During solving the transformed
// variable is returned, matching TryAddVar.
func (m Model) TryAddVarExact(lb, ub, obj *big.Rat, name string, varType VarType) (Variable, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("AddVarExact"); err != nil {
		return Variable{}, err
	}
	if err := m.requireExactMode("AddVarExact", "model is not in exact solving mode"); err != nil {
		return Variable{}, err
	}
	if !validVarType(varType) {
		return Variable{}, m.invalid("AddVarExact", RetcodeInvalidData, "unknown VarType")
	}
	if obj == nil {
		return Variable{}, m.invalid("AddVarExact", RetcodeInvalidData, "nil objective coefficient")
	}
	if err := m.guardExactAddStage("AddVarExact", exactVarAddStage(m.scip.stage())); err != nil {
		return Variable{}, err
	}
	var varPtr *C.SCIP_VAR
	var err error
	if m.scip.stage() == StageSolving {
		varPtr, err = m.scip.createVarExactSolving(lb, ub, obj, name, varType)
	} else {
		varPtr, err = m.scip.createVarExact(lb, ub, obj, name, varType)
	}
	if err != nil {
		return Variable{}, m.wrap("AddVarExact", err, name)
	}
	return m.scip.newVar(varPtr), nil
}

// AddVarExact adds a variable with exact rational data; see TryAddVarExact.
// It panics on failure.
func (m Model) AddVarExact(lb, ub, obj *big.Rat, name string, varType VarType) Variable {
	v, err := m.TryAddVarExact(lb, ub, obj, name, varType)
	must(err)
	return v
}

// TryAddConsExact adds the linear constraint lhs <= sum(coefs*vars) <= rhs
// with exact rational coefficients and sides. A nil lhs means minus infinity
// and a nil rhs means plus infinity; a nil coefficient is
// RetcodeInvalidData. The model must already be in exact mode (see
// TryEnableExactSolving).
func (m Model) TryAddConsExact(vars []Variable, coefs []*big.Rat, lhs, rhs *big.Rat, name string) (Constraint, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if err := m.guard("AddConsExact"); err != nil {
		return Constraint{}, err
	}
	if err := m.requireExactMode("AddConsExact", "model is not in exact solving mode"); err != nil {
		return Constraint{}, err
	}
	if err := m.checkVars("AddConsExact", vars...); err != nil {
		return Constraint{}, err
	}
	if len(vars) != len(coefs) {
		return Constraint{}, m.invalid("AddConsExact", RetcodeInvalidData,
			fmt.Sprintf("number of variables (%d) and coefficients (%d) differ", len(vars), len(coefs)))
	}
	for i, c := range coefs {
		if c == nil {
			return Constraint{}, m.invalid("AddConsExact", RetcodeInvalidData,
				fmt.Sprintf("nil coefficient at index %d", i))
		}
	}
	if err := m.guardExactAddStage("AddConsExact", exactConsAddStage(m.scip.stage())); err != nil {
		return Constraint{}, err
	}
	raw, err := m.scip.createConsExact(vars, coefs, lhs, rhs, name)
	return m.cons("AddConsExact", name, raw, err)
}

// AddConsExact adds a linear constraint with exact rational data; see
// TryAddConsExact. It panics on failure.
func (m Model) AddConsExact(vars []Variable, coefs []*big.Rat, lhs, rhs *big.Rat, name string) Constraint {
	c, err := m.TryAddConsExact(vars, coefs, lhs, rhs, name)
	must(err)
	return c
}

func (s *Scip) createVarExact(lb, ub, obj *big.Rat, name string, varType VarType) (*C.SCIP_VAR, error) {
	defer runtime.KeepAlive(s.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	cn := cString(name)
	defer freeCString(cn)
	clb := ratString(lb)
	defer freeCString(clb)
	cub := ratString(ub)
	defer freeCString(cub)
	cobj := ratString(obj)
	defer freeCString(cobj)
	var varPtr *C.SCIP_VAR
	if err := retcodeError(C.scipgo_createVarExact(s.raw, &varPtr, cn, clb, cub, cobj, varType.toC())); err != nil {
		return nil, err
	}
	if err := s.addVar(varPtr); err != nil {
		return nil, err
	}
	forgetVarCopyNames(s.raw)
	return varPtr, nil
}

func (s *Scip) createVarExactSolving(lb, ub, obj *big.Rat, name string, varType VarType) (*C.SCIP_VAR, error) {
	defer runtime.KeepAlive(s.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	cn := cString(name)
	defer freeCString(cn)
	clb := ratString(lb)
	defer freeCString(clb)
	cub := ratString(ub)
	defer freeCString(cub)
	cobj := ratString(obj)
	defer freeCString(cobj)
	var varPtr *C.SCIP_VAR
	if err := retcodeError(C.scipgo_createVarExact(s.raw, &varPtr, cn, clb, cub, cobj, varType.toC())); err != nil {
		return nil, err
	}
	if err := s.addVar(varPtr); err != nil {
		return nil, err
	}
	var transVar *C.SCIP_VAR
	if err := retcodeError(C.SCIPgetTransformedVar(s.raw, varPtr, &transVar)); err != nil {
		return s.varFailed(varPtr, err)
	}
	mustOK(C.SCIPreleaseVar(s.raw, &varPtr))
	forgetVarCopyNames(s.raw)
	return transVar, nil
}

func (s *Scip) createConsExact(vars []Variable, coefs []*big.Rat, lhs, rhs *big.Rat, name string) (*C.SCIP_CONS, error) {
	defer runtime.KeepAlive(s.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	cn := cString(name)
	defer freeCString(cn)
	clhs := ratString(lhs)
	defer freeCString(clhs)
	crhs := ratString(rhs)
	defer freeCString(crhs)

	coefStrs := make([]*C.char, len(coefs))
	for i, c := range coefs {
		coefStrs[i] = cString(c.RatString())
	}
	defer freeRatStrings(coefStrs)

	var ccoefs **C.char
	if len(coefStrs) > 0 {
		ccoefs = &coefStrs[0]
	}
	var cons *C.SCIP_CONS
	if err := retcodeError(C.scipgo_createConsExactLinear(s.raw, &cons, cn,
		C.int(len(vars)), cVarSlice(vars), ccoefs, clhs, crhs)); err != nil {
		return nil, err
	}
	cons, err := s.addCons(cons)
	if err != nil {
		return nil, err
	}
	if C.SCIPgetStage(s.raw) == C.SCIP_STAGE_SOLVING {
		kept := cons
		mustOK(C.SCIPreleaseCons(s.raw, &cons))
		return kept, nil
	}
	return cons, nil
}
