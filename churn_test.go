// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// csnameLoop is the witness the step ceilings could not stop: every turn reads a
// name of n letters out of the macro body, then expands two things. Measured on
// main before the churn guard, n = 2000 under the heavy ceilings: still running
// at 90 seconds, because 20 million no-progress steps are ten million turns of
// two thousand tokens.
func csnameLoop(n int) string {
	return `\def\a{\csname ` + strings.Repeat("x", n) + `\endcsname\a}\a`
}

// runChurn runs src on a Plain engine with the given no-progress ceiling.
func runChurn(t *testing.T, src string, lenient bool, tight int) (*Engine, error) {
	t.Helper()
	e, err := buildEngine(Options{Lenient: lenient, NoProgressLimit: tight}, false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Run(src)
	return e, err
}

// The \csname loop now trips the CHURN ceiling, at the ceiling, and the
// expansion counters show why the other two could not: it took a tiny fraction
// of the no-progress budget in steps.
func TestCsnameLoopTripsTheChurnCeiling(t *testing.T) {
	for _, lenient := range []bool{true, false} {
		e, err := runChurn(t, csnameLoop(2000), lenient, 0)
		d := e.Diagnostics()
		if !d.Runaway || e.tripCeiling != "token churn" {
			t.Fatalf("lenient=%v: runaway=%v ceiling=%q, want the token-churn ceiling", lenient, d.Runaway, e.tripCeiling)
		}
		limit := int64(tightLoopSteps) * churnPerStep
		if d.ChurnPeak != limit+1 {
			t.Errorf("lenient=%v: ChurnPeak = %d, want the ceiling %d plus the token that crossed it", lenient, d.ChurnPeak, limit+1)
		}
		// One step per thousand tokens: the churn ceiling fires at a twentieth of
		// the no-progress budget (measured: 99_801 steps of 2_000_000).
		if d.NoProgressPeak > tightLoopSteps/10 {
			t.Errorf("lenient=%v: NoProgressPeak = %d: the step guard should have been nowhere near its %d", lenient, d.NoProgressPeak, tightLoopSteps)
		}
		if lenient && err != nil {
			t.Errorf("lenient: a runaway renders what it built, got error %v", err)
		}
		if !lenient && (err == nil || !strings.Contains(err.Error(), "ceiling reached: token churn")) {
			t.Errorf("strict: error %v, want one naming the token-churn ceiling", err)
		}
	}
}

// The ceiling scales with the no-progress one, so a test that lowers tightLimit
// gets a proportionally earlier trip and NoProgressLimitHeavy a later one.
func TestChurnCeilingFollowsTheNoProgressCeiling(t *testing.T) {
	const tight = 10_000
	e, _ := runChurn(t, csnameLoop(2000), true, tight)
	if got, want := e.Diagnostics().ChurnPeak, int64(tight)*churnPerStep+1; got != want {
		t.Fatalf("ChurnPeak = %d at NoProgressLimit %d, want %d", got, tight, want)
	}
}

// Point 4 of the review: work a turn does BETWEEN two tokens is not counted, so
// the bound must hold when each name is much longer. Every letter of the name
// still comes out of a list (here the body of \x, at the token-list ceiling's
// order of size), so the count grows with the name and the run stays bounded.
func TestALongNameLoopIsStillBounded(t *testing.T) {
	src := `\def\x{` + strings.Repeat("y", 200_000) + `}\def\a{\csname\x\endcsname\a}\a`
	e, _ := runChurn(t, src, true, 10_000)
	d := e.Diagnostics()
	if !d.Runaway || e.tripCeiling != "token churn" {
		t.Fatalf("runaway=%v ceiling=%q, want the token-churn ceiling", d.Runaway, e.tripCeiling)
	}
	if len(e.eq) > 10_000 {
		t.Errorf("%d control sequences: the loop names one, it must not define more", len(e.eq))
	}
}

// A real document reads source tokens throughout, so its churn runs stay short:
// the guard must not see one.
func TestADocumentKeepsItsChurnShort(t *testing.T) {
	src := `\def\b#1{[#1]}\def\c{\b{one}\b{two}}` + strings.Repeat(`\c\c text `, 2000)
	e, err := runChurn(t, src, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	d := e.Diagnostics()
	if d.Runaway {
		t.Fatal("a terminating document tripped the guard")
	}
	if d.ChurnPeak <= 0 || d.ChurnPeak > 1000 {
		t.Errorf("ChurnPeak = %d, want a short positive run", d.ChurnPeak)
	}
}

// The deadline stops a compile in lenient mode, where the work ceilings would
// let it run: \edef of an undefined name, under the heavy ceilings, took 35.9 s
// to trip the no-progress guard (measured on offload, engine v0.337.1).
func TestAContextDeadlineStopsALenientCompile(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	src := []byte(`\documentclass{article}\begin{document}\def\a{\edef\c{\b}\a}\a\end{document}`)
	opt := Options{Lenient: true, NoProgressLimit: NoProgressLimitHeavy, StepLimit: StepLimitHeavy, Context: ctx}
	start := time.Now()
	_, err := CompileToPDF(src, opt, io.Discard)
	took := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v, want one wrapping context.DeadlineExceeded", err)
	}
	// Generous: the poll is every 4096 tokens, the slack is for a loaded runner.
	if took > 20*time.Second {
		t.Errorf("took %v after a 200 ms deadline", took)
	}
}

// A context already done stops the compile at its first poll, strict or not,
// and the error says so even when the engine had nothing else to report.
func TestACancelledContextStopsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, lenient := range []bool{true, false} {
		_, err := CompileToPDF([]byte(`\documentclass{article}\begin{document}x\end{document}`),
			Options{Lenient: lenient, Context: ctx}, io.Discard)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("lenient=%v: error %v, want one wrapping context.Canceled", lenient, err)
		}
	}
}

// A context stop is the caller's deadline, not a runaway: the diagnostics must
// not blame the document.
func TestAContextStopIsNotARunaway(t *testing.T) {
	for _, lenient := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		e, err := buildEngine(Options{Lenient: lenient, Context: ctx}, false)
		if err != nil {
			t.Fatal(err)
		}
		cancel() // after the build, which reads macros under the same context
		_, err = e.Run(csnameLoop(10))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lenient=%v: error %v, want one wrapping context.Canceled", lenient, err)
		}
		if d := e.Diagnostics(); d.Runaway {
			t.Errorf("lenient=%v: Diagnostics.Runaway is true after a context stop", lenient)
		}
	}
}

// A stop repeated after a caller restored its input records the error once.
func TestStopForContextRecordsItsErrorOnce(t *testing.T) {
	e := New()
	e.stopForContext(context.Canceled)
	first := e.err.Error()
	e.stopForContext(context.Canceled)
	if got := e.err.Error(); got != first {
		t.Fatalf("err after a second stop = %q, want %q", got, first)
	}
}

// selfInput runs a file that \input s itself, with no context: no macro, no
// list token, so only the file-level limit can end it. Measured before the
// limit: 0 steps, a no-progress peak of 0, the heap growing ~37 MB/s.
func selfInput(t *testing.T, lenient bool, body string) (*Engine, error) {
	t.Helper()
	opt := Options{Lenient: lenient, Resolve: func(n string) ([]byte, bool) {
		if n == "x" || n == "x.tex" {
			return []byte(body), true
		}
		return nil, false
	}}
	e, err := buildEngine(opt, false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Run(body)
	return e, err
}

func TestAFileThatInputsItselfStops(t *testing.T) {
	for _, lenient := range []bool{true, false} {
		done := make(chan struct{})
		var e *Engine
		var err error
		go func() { e, err = selfInput(t, lenient, `\input x `); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("lenient=%v: still running after 30 s", lenient)
		}
		if err == nil || !strings.Contains(err.Error(), "text input levels=15") {
			t.Fatalf("lenient=%v: error %v, want text input levels=15", lenient, err)
		}
		if !e.Diagnostics().Runaway {
			t.Errorf("lenient=%v: Diagnostics.Runaway is false", lenient)
		}
	}
}

// The limit is TeX's: fifteen files open at once, the document among them, are
// fine; the sixteenth is refused. nest(n) serves n files, each reading in the
// next, under the document — n+1 files in all.
func TestFifteenFilesOpenAtOnceAreAllowed(t *testing.T) {
	nest := func(n int) Options {
		return Options{Resolve: func(name string) ([]byte, bool) {
			var k int
			if _, err := fmt.Sscanf(name, "f%d", &k); err != nil || k < 1 || k > n {
				return nil, false
			}
			if k == n {
				return []byte(`\gdef\deep{yes}`), true
			}
			return []byte(fmt.Sprintf(`\input f%d `, k+1)), true
		}}
	}
	for _, c := range []struct {
		n      int
		refuse bool
	}{{14, false}, {15, true}} {
		e, err := buildEngine(nest(c.n), false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.Run(`\input f1 `)
		refused := err != nil && strings.Contains(err.Error(), "text input levels=15")
		if refused != c.refuse {
			t.Errorf("%d nested files: err %v, want refused=%v", c.n, err, c.refuse)
		}
	}
}

// An error already recorded survives the stop beside the context's.
func TestStopForContextKeepsAnEarlierError(t *testing.T) {
	e := New()
	e.fail("earlier")
	e.stopForContext(context.Canceled)
	if !errors.Is(e.err, context.Canceled) || !strings.Contains(e.err.Error(), "earlier") {
		t.Fatalf("err = %v, want both the earlier error and context.Canceled", e.err)
	}
}

// The checkpoint's arithmetic saturates instead of wrapping: a huge
// NoProgressLimit and a counter near the top of int64 must not turn the next
// checkpoint negative, which would make every token a checkpoint and the guard
// fire on nothing.
func TestChurnCheckpointSaturates(t *testing.T) {
	e := New()
	e.tightLimit = int(^uint(0) >> 1)
	e.popped, e.churnBase = 1<<62, 1<<62
	if e.churnCheckpoint() {
		t.Fatal("tripped with no churn at all")
	}
	if e.nextCheck < e.popped {
		t.Fatalf("nextCheck %d below popped %d: the sum wrapped", e.nextCheck, e.popped)
	}
}
