package scip

import (
	"bytes"
	"errors"
	"math/big"
	"os"
	"strings"
	"syscall"
	"testing"
)

// captureFd2 redirects file descriptor 2 — which SCIP's free-time warnings
// write to — to a pipe for the duration of fn, and returns what was written.
func captureFd2(t *testing.T, fn func()) string {
	t.Helper()
	saved, err := syscall.Dup(2)
	if err != nil {
		t.Fatalf("dup: %v", err)
	}
	defer func() {
		if err := syscall.Close(saved); err != nil && !os.IsNotExist(err) {
			t.Fatalf("close saved fd: %v", err)
		}
	}()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	if err := syscall.Dup2(int(w.Fd()), 2); err != nil {
		t.Fatalf("dup2: %v", err)
	}
	fn()
	// Restore fd 2 before closing w: Dup2 left a second write end on stderr,
	// and ReadFrom would otherwise wait forever for EOF.
	if err := syscall.Dup2(saved, 2); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatalf("read: %v", err)
	}
	return buf.String()
}

// TestRefusedAddReleasesCreatedObjects refuses a new constraint and a new
// variable in exact mode, then checks that Free prints no "not released"
// warning and that the caller still sees the original errors. Float adds
// fail in the binding before C; exact adds after Solve are refused by SCIP
// and must still release the capture they created.
func TestRefusedAddReleasesCreatedObjects(t *testing.T) {
	var consErr, varErr, lateConsErr, lateVarErr error
	stderr := captureFd2(t, func() {
		m := NewModel().EnableExactSolving().HideOutput().IncludeDefaultPlugins()
		if _, err := m.ReadProb(testFile("simple.lp")); err != nil {
			t.Errorf("read: %v", err)
			m.Free()
			return
		}
		_, consErr = m.TryAddCons(m.Vars()[:1], []float64{1}, NegInfinity, 1, "extra")
		_, varErr = m.TryAddVar(0, 1, 1, "y", VarTypeBinary)
		orig := m.OrigVars()
		m.Solve()
		_, lateConsErr = m.TryAddConsExact(orig[:1], []*big.Rat{big.NewRat(1, 1)}, nil, big.NewRat(1, 1), "late")
		_, lateVarErr = m.TryAddVarExact(big.NewRat(0, 1), big.NewRat(1, 1), big.NewRat(1, 1), "late", VarTypeBinary)
		m.Free()
	})

	if consErr == nil {
		t.Fatal("TryAddCons in exact mode succeeded")
	}
	e := asError(t, consErr)
	if e.Op != "AddCons" || e.Stage != StageProblem || !errors.Is(consErr, RetcodeInvalidCall) {
		t.Fatalf("TryAddCons error fields = %+v", e)
	}
	if !strings.Contains(e.Detail, "TryAddConsExact") || !strings.Contains(e.Detail, "AddConsExact") {
		t.Fatalf("TryAddCons detail %q should name the exact methods", e.Detail)
	}

	if varErr == nil {
		t.Fatal("TryAddVar in exact mode succeeded")
	}
	e = asError(t, varErr)
	if e.Op != "AddVar" || e.Stage != StageProblem || !errors.Is(varErr, RetcodeInvalidCall) {
		t.Fatalf("TryAddVar error fields = %+v", e)
	}
	if !strings.Contains(e.Detail, "TryAddVarExact") || !strings.Contains(e.Detail, "AddVarExact") {
		t.Fatalf("TryAddVar detail %q should name the exact methods", e.Detail)
	}

	if lateConsErr == nil {
		t.Fatal("TryAddConsExact after solve succeeded")
	}
	if lateVarErr == nil {
		t.Fatal("TryAddVarExact after solve succeeded")
	}

	if strings.Contains(stderr, "not released") {
		t.Fatalf("Free warned about unreleased objects:\n%s", stderr)
	}
}

// TestExactReadFreeWithoutRefusedAdd prints no release warning, matching the
// issue's control case.
func TestExactReadFreeWithoutRefusedAdd(t *testing.T) {
	stderr := captureFd2(t, func() {
		m := NewModel().EnableExactSolving().HideOutput().IncludeDefaultPlugins()
		if _, err := m.ReadProb(testFile("simple.lp")); err != nil {
			t.Errorf("read: %v", err)
			m.Free()
			return
		}
		m.Free()
	})
	if strings.Contains(stderr, "not released") {
		t.Fatalf("Free warned about unreleased objects:\n%s", stderr)
	}
}
