package scip

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// leakHook is the process-global reporter for models collected without Free.
// The default writes one line to stderr. Like errLog, the mutex serialises
// SetLeakFunc against the hook itself.
var leakHook struct {
	mu sync.Mutex
	fn func(msg string)
}

func defaultLeakFunc(msg string) {
	fmt.Fprintln(os.Stderr, msg)
}

// SetLeakFunc sets the function called when a Model is collected without
// Free. The default writes one line to stderr naming where the model was
// created. Passing nil restores that default.
//
// The hook runs on the finalizer goroutine and must not call into SCIP.
// A panicking fn makes a test suite fail loudly on leaked models: the
// panic is not recovered, and an unrecovered panic on the finalizer
// goroutine terminates the process.
func SetLeakFunc(fn func(msg string)) {
	leakHook.mu.Lock()
	defer leakHook.mu.Unlock()
	leakHook.fn = fn
}

// reportLeak delivers one leak message through the installed hook, or the
// default stderr writer when none is set.
func reportLeak(site string) {
	if site == "" {
		site = "unknown"
	}
	msg := fmt.Sprintf("scip: Model created at %s was not freed; call Model.Free", site)
	leakHook.mu.Lock()
	defer leakHook.mu.Unlock()
	fn := leakHook.fn
	if fn == nil {
		fn = defaultLeakFunc
	}
	fn(msg)
}

// creationSite records the first user frame above package scip as file:line.
// Library frames of this package are skipped; test files in the package are
// kept so a leak from a test names the test file. A fixed stack of eight
// frames is enough to walk past NewModel and its helpers.
func creationSite() string {
	var pcs [8]uintptr
	n := runtime.Callers(2, pcs[:]) // skip Callers and creationSite
	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		if fr.File != "" && !scipLibraryFrame(fr) {
			return filepath.Base(fr.File) + ":" + strconv.Itoa(fr.Line)
		}
		if !more {
			break
		}
	}
	return "unknown"
}

// scipLibraryFrame reports whether fr is a non-test frame of package scip.
func scipLibraryFrame(fr runtime.Frame) bool {
	if strings.HasSuffix(fr.File, "_test.go") {
		return false
	}
	fn := fr.Function
	return strings.Contains(fn, "/scip.") || strings.HasPrefix(fn, "scip.")
}
