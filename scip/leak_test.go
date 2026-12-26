package scip

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// suiteLeakFunc swallows leak reports from tests that drop a model without
// Free. Collectability tests install their own collector and restore this
// hook so the rest of the suite prints no leak lines.
func suiteLeakFunc(string) {}

func TestMain(m *testing.M) {
	SetLeakFunc(suiteLeakFunc)
	os.Exit(m.Run())
}

// collectLeaks installs a collecting leak hook and restores the suite hook
// in cleanup. The returned function snapshots the messages collected so far.
func collectLeaks(t *testing.T) func() []string {
	t.Helper()
	// Flush finalizers left by earlier tests into the suite hook before this
	// test starts collecting.
	for i := 0; i < 3; i++ {
		runtime.GC()
	}
	var mu sync.Mutex
	var msgs []string
	SetLeakFunc(func(msg string) {
		mu.Lock()
		msgs = append(msgs, msg)
		mu.Unlock()
	})
	t.Cleanup(func() { SetLeakFunc(suiteLeakFunc) })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := make([]string, len(msgs))
		copy(out, msgs)
		return out
	}
}

func leaksNaming(msgs []string, files ...string) []string {
	var out []string
	for _, msg := range msgs {
		for _, file := range files {
			if strings.Contains(msg, file+":") {
				out = append(out, msg)
				break
			}
		}
	}
	return out
}

// waitForLeak waits until the collector has at least one message, forcing GC
// so the finalizer can run.
func waitForLeak(t *testing.T, snapshot func() []string) []string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.GC()
		if msgs := snapshot(); len(msgs) > 0 {
			return msgs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("dropped model produced no leak message")
	return nil
}

func TestDroppedModelReportsLeak(t *testing.T) {
	snapshot := collectLeaks(t)
	drop := func() {
		model := NewModel().HideOutput()
		_ = model.Stage()
	}
	drop()
	msgs := leaksNaming(waitForLeak(t, snapshot), "leak_test.go")
	if len(msgs) == 0 {
		t.Fatal("dropped model produced no leak message naming leak_test.go")
	}
	if !strings.Contains(msgs[0], "was not freed; call Model.Free") {
		t.Fatalf("leak message %q missing expected wording", msgs[0])
	}
}

func TestFreedModelDoesNotReportLeak(t *testing.T) {
	snapshot := collectLeaks(t)
	drop := func() {
		model := NewModel().HideOutput()
		model.Free()
	}
	drop()
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if msgs := leaksNaming(snapshot(), "leak_test.go"); len(msgs) != 0 {
		t.Fatalf("freed model reported a leak: %q", msgs)
	}
}

func TestWeakWrapperDoesNotReportLeak(t *testing.T) {
	snapshot := collectLeaks(t)
	drop := func() {
		model := NewModel().HideOutput()
		w := weakScip(model.scip.raw)
		if w == nil || !w.weak {
			t.Fatal("expected a weak wrapper")
		}
		model.Free()
		runtime.KeepAlive(w)
	}
	drop()
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if msgs := leaksNaming(snapshot(), "leak_test.go"); len(msgs) != 0 {
		t.Fatalf("weak wrapper or freed model reported a leak: %q", msgs)
	}
}

func TestSetLeakFuncNilRestoresStderr(t *testing.T) {
	// Flush finalizers left by earlier tests into the suite hook first.
	for i := 0; i < 3; i++ {
		runtime.GC()
	}
	waitLeakIdle()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	t.Cleanup(func() {
		SetLeakFunc(suiteLeakFunc)
		waitLeakIdle()
		os.Stderr = old
		_ = r.Close()
		_ = w.Close()
	})

	SetLeakFunc(nil)

	drop := func() {
		model := NewModel().HideOutput()
		_ = model.Stage()
	}
	drop()

	var mu sync.Mutex
	var buf bytes.Buffer
	readDone := make(chan error, 1)
	go func() {
		tmp := make([]byte, 256)
		for {
			n, err := r.Read(tmp)
			if n > 0 {
				mu.Lock()
				buf.Write(tmp[:n])
				mu.Unlock()
			}
			if err != nil {
				readDone <- err
				return
			}
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	sawLeak := false
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.GC()
		mu.Lock()
		got := buf.String()
		mu.Unlock()
		if strings.Contains(got, "was not freed; call Model.Free") {
			sawLeak = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Switch off the stderr writer and wait for any in-flight default hook
	// before restoring os.Stderr, so the race detector does not see a write
	// of that global concurrent with defaultLeakFunc reading it.
	SetLeakFunc(suiteLeakFunc)
	waitLeakIdle()
	os.Stderr = old
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-readDone; err != nil && err != io.EOF {
		t.Fatal(err)
	}
	mu.Lock()
	got := buf.String()
	mu.Unlock()
	if !sawLeak || !strings.Contains(got, "was not freed; call Model.Free") {
		t.Fatalf("SetLeakFunc(nil) did not restore stderr; got %q", got)
	}
	if !strings.Contains(got, "leak_test.go:") {
		t.Fatalf("stderr leak line %q does not name leak_test.go", got)
	}
}

func TestLeakHookMayCallSetLeakFunc(t *testing.T) {
	for i := 0; i < 3; i++ {
		runtime.GC()
	}
	waitLeakIdle()

	done := make(chan struct{})
	SetLeakFunc(func(string) {
		SetLeakFunc(suiteLeakFunc)
		close(done)
	})
	t.Cleanup(func() { SetLeakFunc(suiteLeakFunc) })

	drop := func() {
		model := NewModel().HideOutput()
		_ = model.Stage()
	}
	drop()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.GC()
		select {
		case <-done:
			return
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("leak hook deadlocked or never ran when calling SetLeakFunc")
}
