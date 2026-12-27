package scip

import (
	"errors"
	"testing"
)

func firstLiveRow(t *testing.T, model Model) Row {
	t.Helper()
	for _, c := range model.Conss() {
		if row, ok := c.Row(); ok {
			return row
		}
	}
	for _, v := range model.Vars() {
		col, ok := v.Col()
		if !ok {
			continue
		}
		if rows := col.Rows(); len(rows) > 0 {
			return rows[0]
		}
	}
	t.Fatal("no live LP row")
	return Row{}
}

type captureRowHandler struct {
	row      Row
	captured bool
}

func (h *captureRowHandler) GetEventMask() EventMask { return EventMaskFirstLpSolved }

func (h *captureRowHandler) Execute(model Model, _ EventhdlrPlugin, _ Event) {
	if h.captured {
		return
	}
	row, ok := model.Conss()[0].Row()
	if !ok {
		return
	}
	row.Capture()
	h.row = row
	h.captured = true
}

func TestCaptureRowInCallbackAndUseLater(t *testing.T) {
	h := &captureRowHandler{}
	model := rowTestModel(t)
	defer model.Free()
	model.Add(NewEventhdlr(h).Name("capture-row"))
	solved := model.Solve()
	if !h.captured {
		t.Fatal("callback never captured a row")
	}
	if h.row.Name() == "" {
		t.Fatal("captured row has no name after the callback")
	}
	if !h.row.IsInLP() && h.row.NNonZeroes() == 0 {
		t.Fatal("captured row is not inspectable after the solve")
	}
	if got := capturedRowCount(solved.scip.raw); got != 1 {
		t.Fatalf("captured rows = %d, want 1", got)
	}
	h.row.Release()
	if got := capturedRowCount(solved.scip.raw); got != 0 {
		t.Fatalf("captured rows after Release = %d, want 0", got)
	}
	if err := h.row.TryRelease(); err == nil || !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("second Release of query row = %v, want RetcodeInvalidData", err)
	}
}

func TestCaptureKeepsRowAliveAfterCreateCaptureDropped(t *testing.T) {
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("simple.mps"))
	defer model.Free()
	model.Solve()
	row := NewRow().Name("captured_only_hold").AddTo(model)
	row.Capture()
	// Drop the binding's create capture: without the user hold this would
	// free the row, because nothing else references a never-added cut.
	if !releaseOwnedRow(model.scip, row.raw) {
		t.Fatal("binding create capture was not released")
	}
	if row.Name() != "captured_only_hold" {
		t.Fatalf("captured row died after the create capture was dropped: %q", row.Name())
	}
	row.Release()
	expectErrorPanic(t, "row after last user Release", RetcodeInvalidCall, func() { row.Name() })
	if err := row.TryRelease(); err == nil || !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("double Release after free = %v, want RetcodeInvalidCall", err)
	}
}

func TestReleaseUncapturedQueryRow(t *testing.T) {
	model := rowTestModel(t).Solve()
	defer model.Free()
	row := firstLiveRow(t, model)
	if err := row.TryRelease(); err == nil || !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("Release of uncaptured query row = %v, want RetcodeInvalidData", err)
	}
	if row.Name() == "" {
		t.Fatal("uncaptured query row should stay usable after a refused Release")
	}
}

func TestMultipleCapturesAreRefcounted(t *testing.T) {
	model := rowTestModel(t).Solve()
	defer model.Free()
	row := firstLiveRow(t, model)
	row.Capture()
	row.Capture()
	if got := capturedRowCount(model.scip.raw); got != 1 {
		t.Fatalf("tracked rows = %d, want 1", got)
	}
	row.Release()
	if row.Name() == "" {
		t.Fatal("row died after dropping only one of two captures")
	}
	if err := row.TryRelease(); err != nil {
		t.Fatalf("second Release of double capture: %v", err)
	}
	if err := row.TryRelease(); err == nil || !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("third Release = %v, want RetcodeInvalidData", err)
	}
}

func TestCaptureThenNeverAddedRelease(t *testing.T) {
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("simple.mps"))
	defer model.Free()
	model.Solve()
	row := NewRow().Name("captured_unadded").AddTo(model)
	row.Capture()
	row.Release() // drops the user capture; the create capture remains
	if row.Name() != "captured_unadded" {
		t.Fatal("never-added row died after dropping only the user capture")
	}
	row.Release() // drops the binding's create capture
	expectErrorPanic(t, "never-added row after create Release", RetcodeInvalidCall, func() { row.Name() })
}

func TestFreeTransformReleasesOutstandingCaptures(t *testing.T) {
	h := &captureRowHandler{}
	model := rowTestModel(t)
	defer model.Free()
	model.Add(NewEventhdlr(h).Name("capture-row-transform"))
	solved := model.Solve()
	if !h.captured {
		t.Fatal("callback never captured a row")
	}
	solved.FreeTransform()
	if got := capturedRowCount(solved.scip.raw); got != 0 {
		t.Fatalf("captures after FreeTransform = %d, want 0", got)
	}
	expectErrorPanic(t, "captured row after FreeTransform", RetcodeInvalidCall, func() { h.row.Name() })
}

func TestFreeReleasesOutstandingCaptures(t *testing.T) {
	h := &captureRowHandler{}
	model := rowTestModel(t)
	model.Add(NewEventhdlr(h).Name("capture-row-free"))
	solved := model.Solve()
	if !h.captured {
		t.Fatal("callback never captured a row")
	}
	raw := solved.scip.raw
	solved.Free()
	if got := capturedRowCount(raw); got != 0 {
		t.Fatalf("captures after Free = %d, want 0", got)
	}
	expectErrorPanic(t, "captured row after Free", RetcodeInvalidCall, func() { h.row.Name() })
}

func TestCaptureOnFreedAndZeroRow(t *testing.T) {
	var zero Row
	if err := zero.TryCapture(); err == nil || !errors.Is(err, RetcodeInvalidData) {
		t.Fatalf("Capture of zero row = %v, want RetcodeInvalidData", err)
	}
	model := rowTestModel(t).Solve()
	row := firstLiveRow(t, model)
	model.Free()
	if err := row.TryCapture(); err == nil || !errors.Is(err, RetcodeInvalidCall) {
		t.Fatalf("Capture after Free = %v, want RetcodeInvalidCall", err)
	}
}

func TestUncapturedAddStillReleasesBindingCapture(t *testing.T) {
	resetRowCount(t)
	model := mustRead(t, testModel(t).HideOutput().IncludeDefaultPlugins(), testFile("p0201.mps"))
	defer model.Free()
	model.Solve()
	row := NewRow().Name("uncaptured_after_add").Local(true).AddTo(model)
	for _, v := range model.Vars() {
		row.SetCoeff(v, 1)
	}
	model.AddCut(row, true)
	if got := rowCount(); got != 1 {
		t.Fatalf("binding capture released %d times, want 1", got)
	}
	if got := capturedRowCount(model.scip.raw); got != 0 {
		t.Fatalf("uncaptured add recorded %d user captures", got)
	}
}
