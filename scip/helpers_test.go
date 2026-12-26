package scip

import (
	"path/filepath"
	"testing"
)

const testdata = "../data/test"

func testFile(name string) string { return filepath.Join(testdata, name) }

// testModel creates a Model that is freed when the test ends. Tests that
// drop a model on purpose to exercise the finalizer call NewModel directly.
func testModel(t testing.TB) Model {
	t.Helper()
	m := NewModel()
	t.Cleanup(m.Free)
	return m
}

func testDefaultModel(t testing.TB) Model {
	t.Helper()
	m := DefaultModel()
	t.Cleanup(m.Free)
	return m
}

func testMinimalModel(t testing.TB) Model {
	t.Helper()
	m := MinimalModel()
	t.Cleanup(m.Free)
	return m
}

func createTestModel(t testing.TB) Model {
	t.Helper()
	model := testModel(t).
		HideOutput().
		IncludeDefaultPlugins().
		CreateProb("test").
		Maximize()

	x1 := model.AddVar(0, Infinity, 3, "x1", VarTypeInteger)
	x2 := model.AddVar(0, Infinity, 4, "x2", VarTypeInteger)
	model.AddCons([]Variable{x1, x2}, []float64{2, 1}, NegInfinity, 100, "c1")
	model.AddCons([]Variable{x1, x2}, []float64{1, 2}, NegInfinity, 80, "c2")
	return model
}

func mustRead(t *testing.T, m Model, file string) Model {
	t.Helper()
	m2, err := m.ReadProb(file)
	if err != nil {
		t.Fatalf("read_prob %s: %v", file, err)
	}
	return m2
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && searchString(s, sub)
}

func searchString(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
