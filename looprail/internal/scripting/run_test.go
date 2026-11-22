package scripting

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func compile(t *testing.T, src string) *Script {
	t.Helper()
	script, err := Compile("rules/t.star", []byte(src))
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return script
}

func runErr(t *testing.T, script *Script, input any, opts ...Option) *Error {
	t.Helper()
	_, err := script.Run(context.Background(), input, opts...)
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("Run = %v, want a scripting error", err)
	}
	return se
}

func TestRunEntrypointFail(t *testing.T) {
	script := compile(t, "def main(input):\n    fail(\"boom\")\n")
	_, err := script.Run(context.Background(), nil)
	if err == nil {
		t.Fatal("want an error")
	}
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("error = %T, want *scripting.Error", err)
	}
	if se.Kind != KindRuntime {
		t.Errorf("kind = %v, want runtime", se.Kind)
	}
	if !errors.Is(err, ErrRuntime) {
		t.Error("errors.Is(err, ErrRuntime) = false")
	}
	if se.Pos.Line != 2 {
		t.Errorf("pos = %v, want line 2", se.Pos)
	}
	if len(se.Frames) == 0 || se.Frames[0].Func != "main" {
		t.Fatalf("frames = %+v, want main outermost", se.Frames)
	}
	if !strings.Contains(se.Backtrace(), "Traceback (most recent call last):") {
		t.Errorf("backtrace = %q, want a traceback", se.Backtrace())
	}
}

func TestRunRecursionIsRejected(t *testing.T) {
	script := compile(t, "def rec(n):\n    return rec(n)\n\n\ndef main(input):\n    return rec(input)\n")
	se := runErr(t, script, 1)
	if se.Kind != KindRuntime {
		t.Fatalf("error = %v, want a runtime error", se)
	}
	if !strings.Contains(strings.ToLower(se.Msg), "recursiv") {
		t.Errorf("msg = %q, want it to mention recursion", se.Msg)
	}
}

func TestRunFrozenInput(t *testing.T) {
	script := compile(t, "def main(input):\n    input[\"a\"] = 1\n    return input\n")
	se := runErr(t, script, map[string]any{"a": 0})
	if se.Kind != KindRuntime {
		t.Fatalf("error = %v, want a runtime error", se)
	}
	if !strings.Contains(se.Msg, "frozen") {
		t.Errorf("msg = %q, want it to mention frozen", se.Msg)
	}
}

func TestRunInputDataError(t *testing.T) {
	script := compile(t, "def main(input):\n    return input\n")
	se := runErr(t, script, map[string]any{"a": []any{struct{}{}}})
	if se.Kind != KindData {
		t.Fatalf("error = %v, want a data error", se)
	}
	if se.Path != "$.a[0]" {
		t.Errorf("path = %q, want $.a[0]", se.Path)
	}
}

func TestRunOutputLimit(t *testing.T) {
	script := compile(t, "def main(input):\n    return \"x\" * 1000\n")
	_, err := script.Run(context.Background(), nil, WithMaxOutputBytes(32))
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindLimit || se.Limit != LimitOutput {
		t.Fatalf("error = %v, want a KindLimit output error", err)
	}
	if !errors.Is(err, ErrLimit) {
		t.Error("errors.Is(err, ErrLimit) = false")
	}
	if !strings.Contains(err.Error(), "output") {
		t.Errorf("error = %q, want it to name the output limit", err)
	}
}

func TestRunDefaultOutputLimit(t *testing.T) {
	script := compile(t, "def main(input):\n    return \"x\" * (1 << 20)\n")
	se := runErr(t, script, nil)
	if se.Kind != KindLimit || se.Limit != LimitOutput {
		t.Fatalf("error = %v, want the default output limit", se)
	}
}

func TestRunPrints(t *testing.T) {
	script := compile(t, "def main(input):\n    print(\"one\")\n    print(\"two\")\n    return None\n")
	res, err := script.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Prints) != 2 || res.Prints[0] != "one" || res.Prints[1] != "two" {
		t.Errorf("prints = %v, want [one two]", res.Prints)
	}
}

func TestRunPrintLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		opts []Option
	}{
		{"last statement", "def main(input):\n    print(\"aaaaaa\")\n    print(\"bbbbbb\")\n    return None\n", []Option{WithMaxPrintBytes(8)}},
		{"in a loop", "def main(input):\n    for i in range(1000):\n        print(\"line\")\n    return None\n", []Option{WithMaxPrintBytes(8)}},
		{"default cap", "def main(input):\n    for i in range(100):\n        print(\"x\" * 1024)\n    return None\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			se := runErr(t, compile(t, tc.src), nil, tc.opts...)
			if se.Kind != KindLimit || se.Limit != LimitPrints {
				t.Fatalf("error = %v, want a KindLimit prints error", se)
			}
			if !strings.Contains(se.Error(), "prints") {
				t.Errorf("error = %q, want it to name the prints limit", se)
			}
		})
	}
}

func TestRunFreshGlobalsPerRun(t *testing.T) {
	script := compile(t, "COUNTS = {}\n\n\ndef main(input):\n    COUNTS[\"n\"] = COUNTS.get(\"n\", 0) + 1\n    return COUNTS[\"n\"]\n")
	for i := 1; i <= 3; i++ {
		res, err := script.Run(context.Background(), nil)
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if got, want := res.Value, int64(1); got != want {
			t.Fatalf("run %d value = %v, want %v (globals must be fresh)", i, got, want)
		}
	}
}

func TestRunJSON(t *testing.T) {
	script := compile(t, "def main(input):\n    return input\n")
	res, err := script.RunJSON(context.Background(), []byte(`{"n": 9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := res.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(enc) != `{"n":9007199254740993}` {
		t.Errorf("json = %s, want the exact integer", enc)
	}

	for _, doc := range []string{`{"a":1} {}`, `1 x`, ``, `{"a":`} {
		if _, err := script.RunJSON(context.Background(), []byte(doc)); err == nil {
			t.Errorf("RunJSON(%q) succeeded, want a data error", doc)
		} else {
			var se *Error
			if !errors.As(err, &se) || se.Kind != KindData {
				t.Errorf("RunJSON(%q) error = %v, want a data error", doc, err)
			}
		}
	}
}

func TestCompileValidates(t *testing.T) {
	_, err := Compile("t.star", []byte("def run(input):\n    return input\n"))
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindValidation {
		t.Fatalf("Compile without main = %v, want a validation error", err)
	}
}

func TestRunStepsAreCounted(t *testing.T) {
	script := compile(t, "def main(input):\n    total = 0\n    for i in range(10):\n        total += i\n    return total\n")
	res, err := script.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Steps == 0 {
		t.Error("Steps = 0, want a positive count")
	}
}

func TestLoadFailsAtRuntime(t *testing.T) {
	script, err := compileProgram("rules/t.star", []byte("load(\"other.star\", \"helper\")\n\n\ndef main(input):\n    return helper(input)\n"))
	if err != nil {
		t.Fatalf("compileProgram: %v", err)
	}
	se := runErr(t, script, nil)
	if se.Kind != KindRuntime || !strings.Contains(se.Msg, "load") {
		t.Fatalf("error = %v, want a runtime load error", se)
	}
}
