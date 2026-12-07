package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

// scanFlags takes flags before and after the arguments, and every argument
// after a -- that ends the flags as an argument, but a flag's value that is
// -- ends nothing.
func TestScanFlagsEndsAtDashes(t *testing.T) {
	for _, c := range []struct{ args, want []string }{
		{[]string{"a", "-b", "c"}, []string{"a", "c"}},
		{[]string{"a", "--", "-b", "c"}, []string{"a", "-b", "c"}},
		{[]string{"--", "a", "--help"}, []string{"a", "--help"}},
		{[]string{"-b", "--", "--help"}, []string{"--help"}},
		{[]string{"-s", "--", "a", "-b"}, []string{"a"}},
		{[]string{"-s=x", "--", "a", "-b"}, []string{"a", "-b"}},
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.Bool("b", false, "")
		fs.String("s", "", "")
		got, err := scanFlags(fs, c.args)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, %v; want %q", c.args, got, err, c.want)
		}
	}
}

const goodLooprail = `
[metadata]
spec_version = "1.0.0"
name = "good"
description = "Says hello."

[inputs.static]
who = { description = "Who to greet.", schema = { type = "string", minLength = 1 } }
loud = { description = "Whether to shout.", schema = { type = "boolean" }, default = false }

[[step.hello]]
kind = "shell"
description = "Greets them."
run = ["echo hello {{ inputs.who }}"]
`

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

type validation struct {
	File   string              `json:"file"`
	Valid  bool                `json:"valid"`
	Errors []catalog.LoadError `json:"errors"`
}

func validateJSON(t *testing.T, path string) (int, validation) {
	t.Helper()
	code, out, _ := runCLI(t, "validate", "--json", path)
	var v validation
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return code, v
}

func TestValidateGoodFile(t *testing.T) {
	wf := writeLooprail(t, goodLooprail)
	if code, out, _ := runCLI(t, "validate", wf); code != 0 || out != wf+" is valid\n" {
		t.Errorf("exit %d, out %q", code, out)
	}
	code, v := validateJSON(t, wf)
	if code != 0 || !reflect.DeepEqual(v, validation{File: wf, Valid: true, Errors: []catalog.LoadError{}}) {
		t.Errorf("exit %d, %+v", code, v)
	}
}

func TestValidateNamesTheBadField(t *testing.T) {
	wf := writeLooprail(t, strings.Replace(goodLooprail, "{{ inputs.who }}", "{{ inputs.tag }}", 1))
	code, out, errOut := runCLI(t, "validate", wf)
	want := `step.hello.run[0]: {{ inputs.tag }}: no input is named "tag"`
	if code != 2 || out != "" || !strings.Contains(errOut, "looprail: "+wf+" is not valid:\n"+want+"\n") {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
	code, v := validateJSON(t, wf)
	wantErr := catalog.LoadError{Field: "step.hello.run[0]", Message: `{{ inputs.tag }}: no input is named "tag"`, Rule: "no-such-input"}
	if code != 2 || v.Valid || !reflect.DeepEqual(v.Errors, []catalog.LoadError{wantErr}) {
		t.Errorf("exit %d, %+v", code, v)
	}
}

func TestValidateNamesAMissingDescription(t *testing.T) {
	wf := writeLooprail(t, strings.Replace(goodLooprail, `description = "Greets them."`, "", 1))
	code, out, errOut := runCLI(t, "validate", wf)
	if code != 2 || out != "" || !strings.Contains(errOut, "looprail: "+wf+" is not valid:\nstep.hello.description: is required\n") {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
	code, v := validateJSON(t, wf)
	want := []catalog.LoadError{{Field: "step.hello.description", Message: "is required", Rule: "description-required"}}
	if code != 2 || !reflect.DeepEqual(v.Errors, want) {
		t.Errorf("exit %d, %+v", code, v)
	}
}

func TestValidateReportsAChildsError(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, "[metadata]\nspec_version = \"1.0.0\"\ndescription = \"no name\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	wf := filepath.Join(dir, "parent.toml")
	writeFile(t, wf, "[metadata]\nspec_version = \"1.0.0\"\nname = \"parent\"\n\n[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = "+strconv.Quote(relative(t, child))+"\n")
	code, _, out := runCLI(t, "validate", wf)
	if code != 2 || !strings.Contains(out, ".looprail: ") || !strings.Contains(out, "\nmetadata.name: is required") {
		t.Errorf("exit %d, out %q", code, out)
	}
	code, v := validateJSON(t, wf)
	if code != 2 || len(v.Errors) != 1 {
		t.Fatalf("exit %d, %+v", code, v)
	}
	e := v.Errors[0]
	if !strings.HasSuffix(e.Field, ".looprail") || e.Rule != "looprail-invalid" || e.Looprail != relative(t, child) || !strings.Contains(out, e.Message) {
		t.Errorf("error %+v", e)
	}
	if !reflect.DeepEqual(e.Errors, []catalog.LoadError{{Field: "metadata.name", Message: "is required", Rule: "name-required"}}) {
		t.Errorf("the child's errors %+v", e.Errors)
	}
}

func TestValidateUsage(t *testing.T) {
	for _, args := range [][]string{{"validate"}, {"validate", "a", "b"}, {"validate", "--nope", "a"}} {
		if code, _, _ := runCLI(t, args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	code, _, out := runCLI(t, "validate", filepath.Join(t.TempDir(), "missing.toml"))
	if code != 2 || !strings.HasPrefix(out, "looprail: ") || !strings.Contains(out, "is not valid:") {
		t.Errorf("a missing file: exit %d, %q", code, out)
	}
}
