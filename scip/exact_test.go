package scip

import (
	"errors"
	"math/big"
	"strings"
	"testing"
)

func TestExactSolveSimple(t *testing.T) {
	model := testModel(t).
		EnableExactSolving().
		IncludeDefaultPlugins()
	defer model.Free()
	if _, err := model.ReadProb(testFile("simple.mps")); err != nil {
		t.Fatalf("read: %v", err)
	}
	model.HideOutput().Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v, want Optimal", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	obj := sol.ObjValExact()
	if obj.Cmp(big.NewRat(27, 1)) != 0 {
		t.Fatalf("ObjValExact = %s, want 27/1", obj.RatString())
	}
	if got, _ := obj.Float64(); got != model.ObjVal() {
		t.Fatalf("float projection %v != ObjVal %v", got, model.ObjVal())
	}
	for _, v := range model.Vars() {
		if _, err := sol.TryValExact(v); err != nil {
			t.Fatalf("ValExact(%s): %v", v.Name(), err)
		}
	}
}

// TestExactSolveP0201 checks a real MIP end to end in exact mode: the
// rational optimum is MIPLIB's documented value for p0201.
func TestExactSolveP0201(t *testing.T) {
	model := testModel(t).
		EnableExactSolving().
		IncludeDefaultPlugins()
	defer model.Free()
	if _, err := model.ReadProb(testFile("p0201.mps")); err != nil {
		t.Fatalf("read: %v", err)
	}
	model.HideOutput().Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	obj := sol.ObjValExact()
	if obj.Cmp(big.NewRat(7615, 1)) != 0 {
		t.Fatalf("ObjValExact = %s, want 7615/1", obj.RatString())
	}
}

// TestExactSolveSmallLP is the regression for SCIP 10.0.x exact mode, which
// reported this solvable problem as infeasible. On 10.1.0 and later the
// exact solve is Optimal with objective 0.
func TestExactSolveSmallLP(t *testing.T) {
	major, minor, tech := scipLibraryVersion()
	if exactSolvingVersionDetail(major, minor, tech) != "" {
		t.Skipf("exact solving requires SCIP %s or later; loaded library is %s",
			exactSolvingMinVersion, formatSCIPVersion(major, minor, tech))
	}
	model := testModel(t).
		EnableExactSolving().
		IncludeDefaultPlugins()
	defer model.Free()
	if _, err := model.ReadProb(testFile("small.lp")); err != nil {
		t.Fatalf("read: %v", err)
	}
	model.HideOutput().Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v, want Optimal", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	obj := sol.ObjValExact()
	if obj.Cmp(big.NewRat(0, 1)) != 0 {
		t.Fatalf("ObjValExact = %s, want 0/1", obj.RatString())
	}
}

// TestExactSolvingVersionCheck covers the version gate even when the suite
// runs on SCIP 10.1.1: older libraries are rejected with an *Error that
// names both the version found and the 10.1.0 minimum.
func TestExactSolvingVersionCheck(t *testing.T) {
	model := testModel(t)
	defer model.Free()
	cases := []struct {
		major, minor, tech int
		reject             bool
	}{
		{10, 0, 0, true},
		{10, 0, 3, true},
		{9, 2, 4, true},
		{10, 1, 0, false},
		{10, 1, 1, false},
		{11, 0, 0, false},
	}
	for _, tc := range cases {
		found := formatSCIPVersion(tc.major, tc.minor, tc.tech)
		err := model.exactSolvingVersionError(tc.major, tc.minor, tc.tech)
		if !tc.reject {
			if err != nil {
				t.Errorf("%s: unexpected rejection %v", found, err)
			}
			continue
		}
		e := asError(t, err)
		if e.Op != "EnableExactSolving" || !errors.Is(err, RetcodeInvalidCall) {
			t.Errorf("%s: unexpected error %+v", found, e)
		}
		if !strings.Contains(e.Detail, found) || !strings.Contains(e.Detail, exactSolvingMinVersion) {
			t.Errorf("%s: detail %q should name found version and minimum %s", found, e.Detail, exactSolvingMinVersion)
		}
	}
}

// TestDisableExactSolvingIgnoresVersion checks that turning exact mode off
// is not blocked by the 10.1 minimum.
func TestDisableExactSolvingIgnoresVersion(t *testing.T) {
	model := testModel(t)
	defer model.Free()
	if err := model.TryEnableExactSolving(false); err != nil {
		t.Fatalf("TryEnableExactSolving(false): %v", err)
	}
}

// TestEnableExactStageError checks the Init-stage rule is enforced before
// reaching C.
func TestEnableExactStageError(t *testing.T) {
	model := mustRead(t, testModel(t).IncludeDefaultPlugins(), testFile("simple.mps"))
	defer model.Free()
	err := model.TryEnableExactSolving(true)
	if err == nil || asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("want staging error, got %v", err)
	}
}

// TestValExactRequiresExactMode checks the non-exact case is rejected before
// reaching C: SCIP has no rational value to report and would crash.
func TestValExactRequiresExactMode(t *testing.T) {
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("simple.mps"))
	defer model.Free()
	model.Solve()
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	if _, err := sol.TryObjValExact(); err == nil || asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("want InvalidCall, got %v", err)
	}
	if _, err := sol.TryValExact(model.Vars()[0]); err == nil || asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("want InvalidCall, got %v", err)
	}
}
