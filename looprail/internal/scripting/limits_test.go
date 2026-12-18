package scripting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

const longLoop = "def main(input):\n    n = 0\n    for i in range(1 << 40):\n        n += i\n    return n\n"

func TestDefaultLimits(t *testing.T) {
	got := limitsFor(nil)
	want := limits{timeout: 2 * time.Second, maxSteps: 10_000_000, maxOutputBytes: 1 << 20, maxPrintBytes: 64 << 10}
	if got != want {
		t.Errorf("limitsFor(nil) = %+v, want %+v", got, want)
	}
}

func TestStepsLimit(t *testing.T) {
	script := compile(t, longLoop)
	start := time.Now()
	_, err := script.Run(context.Background(), nil, WithMaxSteps(1000), WithTimeout(time.Minute))
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("steps limit took %s, want a prompt stop", elapsed)
	}
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindLimit || se.Limit != LimitSteps {
		t.Fatalf("error = %v, want a KindLimit steps error", err)
	}
	if !errors.Is(err, ErrLimit) {
		t.Error("errors.Is(err, ErrLimit) = false")
	}
	if !strings.Contains(err.Error(), "steps") {
		t.Errorf("error = %q, want it to name the steps limit", err)
	}
}

// A loop that never ends stops on whichever default limit it reaches first.
func TestEndlessLoopStopsOnTheDefaultLimits(t *testing.T) {
	_, err := compile(t, longLoop).Run(context.Background(), nil)
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindLimit || (se.Limit != LimitSteps && se.Limit != LimitTimeout) {
		t.Fatalf("error = %v, want a steps or timeout limit", err)
	}
	if !strings.Contains(err.Error(), se.Limit) {
		t.Errorf("error = %q, want it to name the %s limit", err, se.Limit)
	}
}

func TestZeroStepsMeansUnlimited(t *testing.T) {
	script := compile(t, "def main(input):\n    n = 0\n    for i in range(50000):\n        n += 1\n    return n\n")
	res, err := script.Run(context.Background(), nil, WithMaxSteps(0))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Value != int64(50000) {
		t.Errorf("value = %v, want 50000", res.Value)
	}
}

func TestTimeout(t *testing.T) {
	script := compile(t, longLoop)
	start := time.Now()
	_, err := script.Run(context.Background(), nil, WithTimeout(50*time.Millisecond), WithMaxSteps(0))
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("timeout took %s, want about 50ms", elapsed)
	}
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindLimit || se.Limit != LimitTimeout {
		t.Fatalf("error = %v, want a KindLimit timeout error", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error("errors.Is(err, context.DeadlineExceeded) = false")
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Errorf("error = %q, want it to name the timeout limit", err)
	}
}

func TestCallerCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := compile(t, longLoop).Run(ctx, nil, WithMaxSteps(0))
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindCancelled {
		t.Fatalf("error = %v, want a cancelled error", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Error("errors.Is(err, context.Canceled) = false")
	}
}

func TestCallerDeadlineBeatsTheDefaultTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := compile(t, longLoop).Run(ctx, nil, WithTimeout(time.Hour), WithMaxSteps(0))
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindLimit || se.Limit != LimitTimeout {
		t.Fatalf("error = %v, want a timeout", err)
	}
}

func runConcurrently(goroutines, runs int, run func(g, i int) error) []error {
	errs := make(chan error, goroutines)
	var wg sync.WaitGroup
	for g := range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range runs {
				if err := run(g, i); err != nil {
					errs <- fmt.Errorf("goroutine %d run %d: %w", g, i, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	var out []error
	for err := range errs {
		out = append(out, err)
	}
	return out
}

func TestConcurrentRunsKeepTheirOwnResult(t *testing.T) {
	script := compile(t, "def main(input):\n    return input * 2\n")
	errs := runConcurrently(64, 50, func(g, i int) error {
		in := int64(g*1000 + i)
		res, err := script.Run(context.Background(), in)
		if err != nil {
			return err
		}
		if want := in * 2; res.Value != want {
			return fmt.Errorf("value = %v, want %v", res.Value, want)
		}
		return nil
	})
	for _, err := range errs {
		t.Error(err)
	}
}

func TestConcurrentRunsDoNotShareGlobals(t *testing.T) {
	script := compile(t, "COUNTS = {}\n\n\ndef main(input):\n    COUNTS[\"n\"] = COUNTS.get(\"n\", 0) + 1\n    return COUNTS[\"n\"]\n")
	errs := runConcurrently(32, 20, func(int, int) error {
		res, err := script.Run(context.Background(), nil)
		if err != nil {
			return err
		}
		if res.Value != int64(1) {
			return fmt.Errorf("value = %v, want 1 (fresh globals per run)", res.Value)
		}
		return nil
	})
	for _, err := range errs {
		t.Error(err)
	}
}

// WithPrints hands over each line as it is printed, so a run that fails
// still shows what it printed.
func TestWithPrintsSeesTheLinesOfAFailedRun(t *testing.T) {
	var got []string
	_, err := compile(t, "def main(input):\n    print(\"a\")\n    print(\"b\")\n    return 1 // 0\n").Run(context.Background(), nil, WithPrints(func(line string) { got = append(got, line) }))
	if err == nil || strings.Join(got, ",") != "a,b" {
		t.Errorf("printed %q, error %v; want a and b, and the run failed", got, err)
	}
}
