package scip

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
	"time"
)

const sigintChildEnv = "SCIPGO_SIGINT_CHILD"

func TestCatchCtrlCDefaultOff(t *testing.T) {
	model := testModel(t)
	if model.BoolParam("misc/catchctrlc") {
		t.Fatal("misc/catchctrlc = true, want false so the host receives SIGINT")
	}
	model = model.IncludeDefaultPlugins()
	if model.BoolParam("misc/catchctrlc") {
		t.Fatal("IncludeDefaultPlugins turned misc/catchctrlc back on")
	}
}

func TestCatchCtrlCOptIn(t *testing.T) {
	model := testModel(t)
	model, err := model.SetBoolParam("misc/catchctrlc", true)
	if err != nil {
		t.Fatal(err)
	}
	if !model.BoolParam("misc/catchctrlc") {
		t.Fatal("SetBoolParam(misc/catchctrlc, true) did not stick")
	}
}

func TestSIGINTDuringSolve(t *testing.T) {
	runSIGINTTest(t, "solve")
}

func TestSIGINTDuringSolveContext(t *testing.T) {
	runSIGINTTest(t, "context")
}

func TestSIGINTDuringSolveConcurrent(t *testing.T) {
	runSIGINTTest(t, "concurrent")
}

func TestSIGINTCatchCtrlCRestoresSCIPHandler(t *testing.T) {
	runSIGINTTest(t, "catch")
}

// runSIGINTTest re-executes this test in a child process so the SIGINT it
// sends cannot reach the test runner. The child is the same test binary,
// selected by SCIPGO_SIGINT_CHILD.
func runSIGINTTest(t *testing.T, mode string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("SIGINT delivery is a Unix behaviour")
	}
	if os.Getenv(sigintChildEnv) == mode {
		sigintChild(t, mode)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), sigintChildEnv+"="+mode)
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("SIGINT child %s: %v\n%s", mode, err, out)
	}
}

func sigintChild(t *testing.T, mode string) {
	t.Helper()
	got := make(chan os.Signal, 1)
	signal.Notify(got, os.Interrupt)
	defer signal.Stop(got)

	model := NewModel().HideOutput().IncludeDefaultPlugins()
	defer model.Free()
	var err error
	model, err = model.ReadProb(testFile("gen-ip054.mps"))
	if err != nil {
		t.Fatal(err)
	}

	catch := mode == "catch"
	limit := 3.0
	if catch {
		// A longer limit so UserInterrupt is distinguishable from TimeLimit.
		limit = 8
		model, err = model.SetBoolParam("misc/catchctrlc", true)
		if err != nil {
			t.Fatal(err)
		}
		if !model.BoolParam("misc/catchctrlc") {
			t.Fatal("misc/catchctrlc opt-in did not stick")
		}
	}
	model = model.SetTimeLimit(limit)
	if mode == "concurrent" {
		model, err = model.SetIntParam("parallel/maxnthreads", 2)
		if err != nil {
			t.Fatal(err)
		}
	}

	type result struct {
		status Status
		err    error
	}
	done := make(chan result, 1)
	go func() {
		switch mode {
		case "context":
			solved, err := model.SolveContext(context.Background())
			done <- result{solved.Status(), err}
		case "concurrent":
			done <- result{model.SolveConcurrent().Status(), nil}
		default:
			done <- result{model.Solve().Status(), nil}
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for model.scip.solving.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("solve never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Give SCIP time to enter the solving loop and, when opted in, install
	// its SIGINT handler.
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}

	var res result
	select {
	case res = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("solve did not finish after SIGINT")
	}
	if res.err != nil {
		t.Fatalf("solve error: %v", res.err)
	}

	if catch {
		select {
		case s := <-got:
			t.Fatalf("host received %v after SetBoolParam(misc/catchctrlc, true)", s)
		case <-time.After(200 * time.Millisecond):
		}
		if res.status != StatusUserInterrupt {
			t.Fatalf("status = %v, want UserInterrupt with SCIP's handler restored", res.status)
		}
		return
	}

	select {
	case s := <-got:
		if s != os.Interrupt {
			t.Fatalf("received %v, want Interrupt", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the program never saw the interrupt")
	}
	if res.status == StatusUserInterrupt {
		t.Fatal("SIGINT stopped the solve; the host should receive it and the solve should carry on")
	}
	if res.status != StatusTimeLimit {
		t.Fatalf("status = %v, want TimeLimit", res.status)
	}
}
