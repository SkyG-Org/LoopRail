package scripting

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func FuzzValidate(f *testing.F) {
	paths, err := filepath.Glob("testdata/validate/*.star")
	if err != nil {
		f.Fatal(err)
	}
	for _, p := range paths {
		src, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(src))
	}

	positioned := map[string]bool{
		codeSyntax: true, codeUndefined: true, codeResolve: true,
		codeForbiddenLoad: true, codeBadEntry: true,
	}

	f.Fuzz(func(t *testing.T, src string) {
		err := Validate("fuzz.star", []byte(src))
		if errors.Is(err, ErrValidation) && err == nil {
			t.Fatal("errors.Is matched on a nil error")
		}
		if err == nil {
			if again := Validate("fuzz.star", []byte(src)); again != nil {
				t.Fatalf("second validation differs: %v", again)
			}
			return
		}

		var se *Error
		if !errors.As(err, &se) || se.Kind != KindValidation {
			t.Fatalf("error = %v (%T), want a validation *Error", err, err)
		}
		for _, d := range se.Diagnostics {
			if positioned[d.Code] && d.Pos.Line < 1 {
				t.Errorf("diagnostic %q at line %d, want a source line", d.Code, d.Pos.Line)
			}
			if strings.TrimSpace(d.Msg) == "" {
				t.Errorf("diagnostic %q has an empty message", d.Code)
			}
		}

		again := Validate("fuzz.star", []byte(src))
		var againErr *Error
		if !errors.As(again, &againErr) {
			t.Fatalf("second validation = %v, want the same diagnostics", again)
		}
		if !reflect.DeepEqual(se.Diagnostics, againErr.Diagnostics) {
			t.Fatalf("validation is not deterministic:\n%+v\n%+v", se.Diagnostics, againErr.Diagnostics)
		}
	})
}
