package scip

import (
	"bytes"
	"errors"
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

// TestRefusedAddReleasesCreatedObjects makes SCIP refuse a new constraint and
// a new variable in exact mode, then checks that Free prints no "not released"
// warning and that the caller still sees the original errors.
func TestRefusedAddReleasesCreatedObjects(t *testing.T) {
	var consErr, varErr error
	stderr := captureFd2(t, func() {
		m := NewModel().EnableExactSolving().HideOutput().IncludeDefaultPlugins()
		if _, err := m.ReadProb(testFile("simple.lp")); err != nil {
			t.Errorf("read: %v", err)
			m.Free()
			return
		}
		_, consErr = m.TryAddCons(m.Vars()[:1], []float64{1}, NegInfinity, 1, "extra")
		_, varErr = m.TryAddVar(0, 1, 1, "y", VarTypeBinary)
		m.Free()
	})

	if consErr == nil {
		t.Fatal("TryAddCons in exact mode succeeded, want SCIP_INVALIDDATA")
	}
	if got := consErr.Error(); got != "scip: AddCons in stage Problem: SCIP_INVALIDDATA (extra)" {
		t.Fatalf("TryAddCons error = %q, want original SCIP_INVALIDDATA", got)
	}
	e := asError(t, consErr)
	if e.Op != "AddCons" || e.Stage != StageProblem || !errors.Is(consErr, RetcodeInvalidData) || e.Detail != "extra" {
		t.Fatalf("TryAddCons error fields = %+v", e)
	}

	if varErr == nil {
		t.Fatal("TryAddVar in exact mode succeeded, want SCIP_INVALIDDATA")
	}
	if got := varErr.Error(); got != "scip: AddVar in stage Problem: SCIP_INVALIDDATA (y)" {
		t.Fatalf("TryAddVar error = %q, want original SCIP_INVALIDDATA", got)
	}
	e = asError(t, varErr)
	if e.Op != "AddVar" || e.Stage != StageProblem || !errors.Is(varErr, RetcodeInvalidData) || e.Detail != "y" {
		t.Fatalf("TryAddVar error fields = %+v", e)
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
