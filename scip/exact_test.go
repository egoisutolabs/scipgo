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

func rat(n, d int64) *big.Rat { return big.NewRat(n, d) }

func exactBuildModel(t *testing.T) Model {
	t.Helper()
	return testModel(t).
		EnableExactSolving().
		HideOutput().
		IncludeDefaultPlugins().
		CreateProb("exact-build")
}

// TestExactBuildAndSolve builds a model entirely in Go and checks that
// exact mode reports the rational optimum.
func TestExactBuildAndSolve(t *testing.T) {
	model := exactBuildModel(t)
	model.Maximize()
	x := model.AddVarExact(rat(0, 1), nil, rat(3, 1), "x", VarTypeInteger)
	y := model.AddVarExact(rat(0, 1), nil, rat(4, 1), "y", VarTypeInteger)
	model.AddConsExact([]Variable{x, y}, []*big.Rat{rat(2, 1), rat(1, 1)}, nil, rat(100, 1), "c1")
	model.AddConsExact([]Variable{x, y}, []*big.Rat{rat(1, 1), rat(2, 1)}, nil, rat(80, 1), "c2")
	model.Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v, want Optimal", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	obj := sol.ObjValExact()
	if obj.Cmp(rat(200, 1)) != 0 {
		t.Fatalf("ObjValExact = %s, want 200/1", obj.RatString())
	}
	if sol.ValExact(x).Cmp(rat(40, 1)) != 0 || sol.ValExact(y).Cmp(rat(20, 1)) != 0 {
		t.Fatalf("solution x=%s y=%s, want 40 and 20", sol.ValExact(x).RatString(), sol.ValExact(y).RatString())
	}
}

// TestExactThirdCoefficient uses 1/3, which float64 cannot hold. The exact
// program min x s.t. x >= 1/3 has optimum 1/3. Rounding the bound through
// float64 yields a different rational, so ObjValExact would change.
func TestExactThirdCoefficient(t *testing.T) {
	rounded := new(big.Rat).SetFloat64(1.0 / 3.0)
	if rounded.Cmp(rat(1, 3)) == 0 {
		t.Fatal("float64(1/3) unexpectedly equals 1/3")
	}
	model := exactBuildModel(t)
	x := model.AddVarExact(nil, nil, rat(1, 1), "x", VarTypeContinuous)
	model.AddConsExact([]Variable{x}, []*big.Rat{rat(1, 1)}, rat(1, 3), nil, "third")
	model.Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v, want Optimal", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	if sol.ValExact(x).Cmp(rat(1, 3)) != 0 {
		t.Fatalf("x = %s, want 1/3", sol.ValExact(x).RatString())
	}
	if sol.ObjValExact().Cmp(rat(1, 3)) != 0 {
		t.Fatalf("ObjValExact = %s, want 1/3", sol.ObjValExact().RatString())
	}

	// The same coefficient in an integer row: (1/3)y <= 1, maximize y.
	model2 := exactBuildModel(t)
	model2.Maximize()
	y := model2.AddVarExact(rat(0, 1), rat(10, 1), rat(1, 1), "y", VarTypeInteger)
	model2.AddConsExact([]Variable{y}, []*big.Rat{rat(1, 3)}, nil, rat(1, 1), "third-int")
	model2.Solve()
	sol2, ok := model2.BestSol()
	if !ok {
		t.Fatal("no integer solution")
	}
	if sol2.ValExact(y).Cmp(rat(3, 1)) != 0 {
		t.Fatalf("y = %s, want 3/1", sol2.ValExact(y).RatString())
	}
}

// TestExactUnboundedAndOneSided checks nil bounds and sides mean infinity.
func TestExactUnboundedAndOneSided(t *testing.T) {
	model := exactBuildModel(t)
	x := model.AddVarExact(nil, nil, rat(1, 1), "x", VarTypeContinuous)
	y := model.AddVarExact(nil, rat(5, 1), rat(0, 1), "y", VarTypeContinuous)
	z := model.AddVarExact(rat(-2, 1), nil, rat(0, 1), "z", VarTypeContinuous)
	model.AddConsExact([]Variable{x}, []*big.Rat{rat(1, 1)}, rat(2, 1), rat(2, 1), "fix")
	model.AddConsExact([]Variable{y}, []*big.Rat{rat(1, 1)}, nil, rat(4, 1), "y-ub")
	model.AddConsExact([]Variable{z}, []*big.Rat{rat(1, 1)}, rat(-1, 1), nil, "z-lb")
	if x.Lb() > NegInfinity/2 || x.Ub() < Infinity/2 {
		t.Fatalf("unbounded x has bounds [%v, %v]", x.Lb(), x.Ub())
	}
	model.Solve()
	if model.Status() != StatusOptimal {
		t.Fatalf("status = %v, want Optimal", model.Status())
	}
	sol, ok := model.BestSol()
	if !ok {
		t.Fatal("no solution")
	}
	if sol.ValExact(x).Cmp(rat(2, 1)) != 0 {
		t.Fatalf("x = %s, want 2/1", sol.ValExact(x).RatString())
	}
	if sol.ObjValExact().Cmp(rat(2, 1)) != 0 {
		t.Fatalf("ObjValExact = %s, want 2/1", sol.ObjValExact().RatString())
	}
}

func TestExactAddRejectsInvalidInput(t *testing.T) {
	model := exactBuildModel(t)
	x := model.AddVarExact(rat(0, 1), rat(1, 1), rat(1, 1), "x", VarTypeContinuous)

	if _, err := model.TryAddVarExact(rat(0, 1), rat(1, 1), nil, "bad", VarTypeContinuous); err == nil {
		t.Fatal("nil obj succeeded")
	} else if e := asError(t, err); e.Retcode != RetcodeInvalidData || e.Op != "AddVarExact" {
		t.Fatalf("nil obj: %+v", e)
	}

	if _, err := model.TryAddConsExact([]Variable{x}, []*big.Rat{nil}, rat(0, 1), rat(1, 1), "nilcoef"); err == nil {
		t.Fatal("nil coefficient succeeded")
	} else if e := asError(t, err); e.Retcode != RetcodeInvalidData || e.Op != "AddConsExact" {
		t.Fatalf("nil coef: %+v", e)
	}

	if _, err := model.TryAddConsExact([]Variable{x}, []*big.Rat{rat(1, 1), rat(2, 1)}, nil, rat(1, 1), "mismatch"); err == nil {
		t.Fatal("mismatched lengths succeeded")
	} else if e := asError(t, err); e.Retcode != RetcodeInvalidData || e.Op != "AddConsExact" {
		t.Fatalf("mismatch: %+v", e)
	}

	plain := testModel(t).HideOutput().IncludeDefaultPlugins().CreateProb("plain")
	if _, err := plain.TryAddVarExact(rat(0, 1), rat(1, 1), rat(1, 1), "x", VarTypeContinuous); err == nil {
		t.Fatal("TryAddVarExact on a non-exact model succeeded")
	} else if e := asError(t, err); e.Retcode != RetcodeInvalidCall || e.Op != "AddVarExact" {
		t.Fatalf("non-exact var: %+v", e)
	}
	if _, err := plain.TryAddConsExact(nil, nil, rat(0, 1), rat(1, 1), "c"); err == nil {
		t.Fatal("TryAddConsExact on a non-exact model succeeded")
	} else if e := asError(t, err); e.Retcode != RetcodeInvalidCall || e.Op != "AddConsExact" {
		t.Fatalf("non-exact cons: %+v", e)
	}
}

func TestFloatAddRejectedInExactMode(t *testing.T) {
	model := exactBuildModel(t)
	_, err := model.TryAddVar(0, 1, 1, "x", VarTypeBinary)
	if err == nil {
		t.Fatal("TryAddVar in exact mode succeeded")
	}
	e := asError(t, err)
	if e.Op != "AddVar" || e.Retcode != RetcodeInvalidCall {
		t.Fatalf("TryAddVar: %+v", e)
	}
	if !strings.Contains(e.Detail, "TryAddVarExact") || !strings.Contains(e.Detail, "AddVarExact") {
		t.Fatalf("TryAddVar detail %q should name the exact methods", e.Detail)
	}

	x := model.AddVarExact(rat(0, 1), rat(1, 1), rat(1, 1), "x", VarTypeBinary)
	_, err = model.TryAddCons([]Variable{x}, []float64{1}, NegInfinity, 1, "c")
	if err == nil {
		t.Fatal("TryAddCons in exact mode succeeded")
	}
	e = asError(t, err)
	if e.Op != "AddCons" || e.Retcode != RetcodeInvalidCall {
		t.Fatalf("TryAddCons: %+v", e)
	}
	if !strings.Contains(e.Detail, "TryAddConsExact") || !strings.Contains(e.Detail, "AddConsExact") {
		t.Fatalf("TryAddCons detail %q should name the exact methods", e.Detail)
	}
}

func TestExactAddFreedAndSolved(t *testing.T) {
	model := exactBuildModel(t)
	x := model.AddVarExact(rat(0, 1), rat(1, 1), rat(1, 1), "x", VarTypeBinary)
	model.AddConsExact([]Variable{x}, []*big.Rat{rat(1, 1)}, nil, rat(1, 1), "c")
	model.Solve()
	if _, err := model.TryAddVarExact(rat(0, 1), rat(1, 1), rat(0, 1), "late", VarTypeBinary); err == nil {
		t.Fatal("TryAddVarExact after solve succeeded")
	} else if asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("wrong-stage var: %v", err)
	}
	if _, err := model.TryAddConsExact([]Variable{x}, []*big.Rat{rat(1, 1)}, nil, rat(1, 1), "late"); err == nil {
		t.Fatal("TryAddConsExact after solve succeeded")
	} else if asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("wrong-stage cons: %v", err)
	}

	freed := NewModel().EnableExactSolving().IncludeDefaultPlugins().CreateProb("freed")
	freed.Free()
	if _, err := freed.TryAddVarExact(rat(0, 1), rat(1, 1), rat(1, 1), "x", VarTypeBinary); err == nil {
		t.Fatal("TryAddVarExact on a freed model succeeded")
	} else if asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("freed var: %v", err)
	}
	if _, err := freed.TryAddConsExact(nil, nil, nil, rat(1, 1), "c"); err == nil {
		t.Fatal("TryAddConsExact on a freed model succeeded")
	} else if asError(t, err).Retcode != RetcodeInvalidCall {
		t.Fatalf("freed cons: %v", err)
	}
}
