package scip

/*
#include "helpers.h"
*/
import "C"

import (
	"runtime"
	"sync"
)

// varCopyNameState is the one-time duplicate-name scan of a copy (or of a
// model used as a copy target). SCIPfindVar returns one match silently when
// names collide, so VarCopyOf refuses the lookup once a duplicate is seen.
type varCopyNameState struct {
	inc     uint64
	checked bool
	dup     string
}

var varCopyNames = struct {
	sync.Mutex
	m map[*C.SCIP]varCopyNameState
}{m: make(map[*C.SCIP]varCopyNameState)}

func forgetVarCopyNames(scip *C.SCIP) {
	if scip == nil {
		return
	}
	varCopyNames.Lock()
	delete(varCopyNames.m, scip)
	varCopyNames.Unlock()
}

// copyTo copies source into target with SCIPcopy, including plugins. Used by
// tests that need a real transformed-problem copy with t_ variable names.
func (s *Scip) copyTo(target *Scip) (bool, error) {
	defer runtime.KeepAlive(s.root())      // pin the strong instance, not a weak wrapper, until the C call returns
	defer runtime.KeepAlive(target.root()) // pin the target instance across SCIPcopy
	suffix := cString("")
	defer freeCString(suffix)
	var valid C.uint
	err := retcodeError(C.SCIPcopy(s.raw, target.raw, nil, nil, suffix, 1, 1, 0, 1, &valid))
	return valid != 0, err
}

// TryVarCopyOf returns the counterpart of parent in this model, which is
// typically a sub-SCIP copy. The lookup is by name: SCIP copies a variable
// under the source variable's name, and LNS and concurrent copies are made
// from the parent's transformed variables (named t_<orig> in SCIP 10). The
// transformed name is tried first, then the original name.
//
// The bool is false when the name is absent from the copy (presolve removed
// the variable, or it was relaxation-only and was not copied). Duplicate
// variable names in the copy make the match ambiguous and are reported as
// RetcodeInvalidData. parent must belong to this model's root instance.
//
// The call is permitted from StageTransformed onward, once the copy has a
// problem. Copy itself runs before the copy's variables exist, so resolve
// handles from a later callback of the copy and keep them in the value
// Copy returned.
func (m Model) TryVarCopyOf(parent Variable) (Variable, bool, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if parent.scip != nil {
		defer runtime.KeepAlive(parent.scip.root()) // pin the parent instance across name and transform lookups
	}
	if err := m.query("VarCopyOf", stagesTransformed); err != nil {
		return Variable{}, false, err
	}
	if err := m.checkParentVar("VarCopyOf", parent); err != nil {
		return Variable{}, false, err
	}
	if err := m.ensureUniqueCopyVarNames("VarCopyOf"); err != nil {
		return Variable{}, false, err
	}
	found, err := m.findCopyOf(parent)
	if err != nil {
		return Variable{}, false, m.wrap("VarCopyOf", err, parent.safeName())
	}
	if found == nil {
		return Variable{}, false, nil
	}
	trans, err := m.scip.transformedVar(found)
	if err != nil {
		return Variable{}, false, m.wrap("VarCopyOf", err, parent.safeName())
	}
	if trans == nil {
		return Variable{}, false, nil
	}
	return m.scip.newVar(trans), true, nil
}

// VarCopyOf returns the counterpart of parent in this model; see TryVarCopyOf.
// It panics with *Error on failure.
func (m Model) VarCopyOf(parent Variable) (Variable, bool) {
	v, ok, err := m.TryVarCopyOf(parent)
	must(err)
	return v, ok
}

// checkParentVar validates parent for VarCopyOf. Unlike checkHandle, a parent
// handle is expected to belong to the copy's root instance, not to the copy.
func (m Model) checkParentVar(op string, parent Variable) error {
	if e := handleErr(op, "Variable", parent.raw != nil, parent.scip, parent.gen, parent.orig, nil); e != nil {
		return e
	}
	if parent.scip == nil || parent.scip.raw == nil || m.scip == nil || m.scip.raw == nil {
		return m.invalid(op, RetcodeInvalidData, "Variable does not belong to the copy's root instance")
	}
	if parent.scip.raw != rootScip(m.scip.raw) {
		return m.invalid(op, RetcodeInvalidData, "Variable does not belong to the copy's root instance")
	}
	return nil
}

func (m Model) ensureUniqueCopyVarNames(op string) error {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	raw := m.scip.raw
	inc := copyIncarnation(raw)
	varCopyNames.Lock()
	st, ok := varCopyNames.m[raw]
	varCopyNames.Unlock()
	if ok && st.checked && st.inc == inc {
		if st.dup != "" {
			return m.invalid(op, RetcodeInvalidData, "duplicate variable name "+st.dup)
		}
		return nil
	}
	dup := m.scip.duplicateVarName()
	varCopyNames.Lock()
	varCopyNames.m[raw] = varCopyNameState{inc: inc, checked: true, dup: dup}
	varCopyNames.Unlock()
	if dup != "" {
		return m.invalid(op, RetcodeInvalidData, "duplicate variable name "+dup)
	}
	return nil
}

// findCopyOf looks up parent in m by name: transformed name first, then the
// original name. LNS and concurrent copies keep the source transformed names.
func (m Model) findCopyOf(parent Variable) (*C.SCIP_VAR, error) {
	defer runtime.KeepAlive(m.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	if parent.scip != nil {
		defer runtime.KeepAlive(parent.scip.root())
	}
	transName, origName, err := parentCopyNames(parent)
	if err != nil {
		return nil, err
	}
	if transName != "" {
		if found := m.scip.findVar(transName); found != nil {
			return found, nil
		}
	}
	if origName != "" && origName != transName {
		if found := m.scip.findVar(origName); found != nil {
			return found, nil
		}
	}
	return nil, nil
}

// parentCopyNames returns the transformed and original names of parent.
// SCIP 10 names a transformed variable t_<original>.
func parentCopyNames(parent Variable) (transName, origName string, err error) {
	defer runtime.KeepAlive(parent.scip.root()) // pin the strong instance, not a weak wrapper, until the C call returns
	owner := parent.scip
	name := owner.varName(parent.raw)
	if C.SCIPvarIsTransformed(parent.raw) != 0 {
		transName = name
		if len(name) >= 2 && name[:2] == "t_" {
			origName = name[2:]
		}
		return transName, origName, nil
	}
	origName = name
	if stagesGetTransformedVar.has(owner.stage()) {
		trans, err := owner.transformedVar(parent.raw)
		if err != nil {
			return "", "", err
		}
		if trans != nil {
			transName = owner.varName(trans)
		}
	}
	return transName, origName, nil
}
