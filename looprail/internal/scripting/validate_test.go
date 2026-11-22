package scripting

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/validate/*.golden.json")

type goldenDiag struct {
	Code    string `json:"code"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

type golden struct {
	Diagnostics []goldenDiag `json:"diagnostics"`
}

func diagnosticsOf(t *testing.T, err error) []goldenDiag {
	t.Helper()
	if err == nil {
		return []goldenDiag{}
	}
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("error is %T, want *scripting.Error", err)
	}
	if se.Kind != KindValidation {
		t.Fatalf("kind = %v, want validation", se.Kind)
	}
	out := make([]goldenDiag, 0, len(se.Diagnostics))
	for _, d := range se.Diagnostics {
		out = append(out, goldenDiag{Code: d.Code, Line: d.Pos.Line, Column: d.Pos.Col, Message: d.Msg})
	}
	return out
}

func TestValidateGoldens(t *testing.T) {
	paths, err := filepath.Glob("testdata/validate/*.star")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no testdata: %v", err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".star")
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			goldenPath := strings.TrimSuffix(path, ".star") + ".golden.json"
			var want golden
			raw, readErr := os.ReadFile(goldenPath)
			if readErr == nil {
				if err := json.Unmarshal(raw, &want); err != nil {
					t.Fatalf("%s: %v", goldenPath, err)
				}
			} else if !*update {
				t.Fatalf("missing golden (run with -update): %v", readErr)
			}

			got := diagnosticsOf(t, Validate(path, src))

			if *update {
				want = golden{Diagnostics: got}
				raw, err := json.MarshalIndent(want, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goldenPath, append(raw, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			wantDiags := want.Diagnostics
			if wantDiags == nil {
				wantDiags = []goldenDiag{}
			}
			if !reflect.DeepEqual(got, wantDiags) {
				t.Errorf("diagnostics mismatch\n got: %+v\nwant: %+v", got, wantDiags)
			}
		})
	}
}

func TestValidateIsDeterministic(t *testing.T) {
	src, err := os.ReadFile("testdata/validate/undefined.star")
	if err != nil {
		t.Fatal(err)
	}
	first := diagnosticsOf(t, Validate("rules/x.star", src))
	for i := 0; i < 5; i++ {
		if got := diagnosticsOf(t, Validate("rules/x.star", src)); !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d differs: %+v vs %+v", i, got, first)
		}
	}
}

func TestValidateOversizeSource(t *testing.T) {
	err := Validate("big.star", []byte(strings.Repeat("x", MaxSourceBytes+1)))
	got := diagnosticsOf(t, err)
	if len(got) != 1 || got[0].Code != codeSourceTooLarge {
		t.Fatalf("diagnostics = %+v, want one source-too-large", got)
	}
	if !errors.Is(err, ErrValidation) || errors.Is(err, ErrRuntime) {
		t.Fatalf("errors.Is: validation = %v, runtime = %v", errors.Is(err, ErrValidation), errors.Is(err, ErrRuntime))
	}
}

func TestValidateSyntaxErrorHasLineAndColumn(t *testing.T) {
	err := Validate("rules/t.star", []byte("def main(input):\n    return [1,\n"))
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindValidation || len(se.Diagnostics) != 1 {
		t.Fatalf("Validate = %v, want one validation diagnostic", err)
	}
	d := se.Diagnostics[0]
	if d.Code != codeSyntax || d.Pos.Line != 3 || d.Pos.Col != 1 {
		t.Errorf("diagnostic = %+v, want a syntax error at 3:1", d)
	}
	raw, err := json.Marshal(se)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"line":3,"column":1`) {
		t.Errorf("json = %s, want the line and column", raw)
	}
}

func TestValidateRefusesEveryLoad(t *testing.T) {
	for _, module := range []string{"other.star", "@stdlib//json.star", "time", "os", ""} {
		src := fmt.Sprintf("load(%q, \"x\")\n\n\ndef main(input):\n    return x\n", module)
		got := diagnosticsOf(t, Validate("t.star", []byte(src)))
		if len(got) == 0 || got[0].Code != codeForbiddenLoad || got[0].Line != 1 {
			t.Errorf("load(%q): diagnostics = %+v, want forbidden-load on line 1", module, got)
		}
	}
}

func TestSurfaceIsSortedUniverse(t *testing.T) {
	names := Surface()
	for _, want := range []string{"len", "print", "str"} {
		if !slices.Contains(names, want) {
			t.Errorf("Surface() missing %q", want)
		}
	}
	if !slices.IsSorted(names) {
		t.Errorf("Surface() not sorted: %v", names)
	}
}
