package mcpserver

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Every agent session pays for each tool's summary and argument tags, so
// each string has a budget.
const (
	summaryBudget = 160
	detailBudget  = 200
	detailsBudget = 6
	tagBudget     = 200
)

// sentenceEnd is a sentence's end that is not the string's.
var sentenceEnd = regexp.MustCompile(`[.!?]\s`)

// overBudget is what breaks a budget in tools, each naming the tool and the
// string.
func overBudget(tools []Tool) []string {
	var out []string
	for _, t := range tools {
		s := t.Summary
		if n := len(s); n > summaryBudget {
			out = append(out, fmt.Sprintf("%s: summary has %d characters, more than %d: %q", t.Name, n, summaryBudget, s))
		}
		if !strings.HasSuffix(s, ".") || sentenceEnd.MatchString(s) {
			out = append(out, fmt.Sprintf("%s: summary is not one sentence: %q", t.Name, s))
		}
		for _, a := range t.Args {
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(a.Name) + `\b`).MatchString(s) {
				out = append(out, fmt.Sprintf("%s: summary names its argument %s: %q", t.Name, a.Name, s))
			}
			if n := len(a.What); n > tagBudget {
				out = append(out, fmt.Sprintf("%s: argument %s has %d characters, more than %d: %q", t.Name, a.Name, n, tagBudget, a.What))
			}
		}
		if n := len(t.Details); n > detailsBudget {
			out = append(out, fmt.Sprintf("%s: %d details, more than %d", t.Name, n, detailsBudget))
		}
		for i, d := range t.Details {
			if n := len(d); n > detailBudget {
				out = append(out, fmt.Sprintf("%s: detail %d has %d characters, more than %d: %q", t.Name, i+1, n, detailBudget, d))
			}
		}
	}
	return out
}

// longTags are the jsonschema tags of t and the types it holds over the
// budget, each naming its field.
func longTags(t reflect.Type, seen map[reflect.Type]bool) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		if n := len(f.Tag.Get("jsonschema")); n > tagBudget {
			out = append(out, fmt.Sprintf("%s.%s: jsonschema tag has %d characters, more than %d", t.Name(), f.Name, n, tagBudget))
		}
		out = append(out, longTags(f.Type, seen)...)
	}
	return out
}

func TestToolStringsKeepTheirBudget(t *testing.T) {
	tools, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range overBudget(tools) {
		t.Error(msg)
	}
	for _, msg := range longTags(reflect.TypeFor[StatusOutput](), map[reflect.Type]bool{}) {
		t.Error(msg)
	}
	for _, tool := range tools {
		if want := strings.Join(append([]string{tool.Summary}, tool.Details...), " "); tool.Description != want {
			t.Errorf("%s: description %q is not its summary and details", tool.Name, tool.Description)
		}
	}
}

func TestOverBudgetNamesTheToolAndTheString(t *testing.T) {
	long := strings.Repeat("x", detailBudget+1)
	tools := []Tool{{
		Name:    "some_tool",
		Summary: "Report a run. Then wait for page",
		Details: []string{"a", "b", "c", "d", "e", "f", long},
		Args:    []Arg{{Name: "page", What: long}},
	}}
	got := strings.Join(overBudget(tools), "\n")
	for _, want := range []string{
		"some_tool: summary is not one sentence",
		"some_tool: summary names its argument page",
		"some_tool: argument page has 201 characters",
		"some_tool: 7 details",
		"some_tool: detail 7 has 201 characters",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if got := overBudget([]Tool{{Name: "long_tool", Summary: strings.Repeat("x", summaryBudget) + "."}}); len(got) != 1 || !strings.HasPrefix(got[0], "long_tool: summary has 161 characters") {
		t.Errorf("long summary: %q", got)
	}
}

func TestServerSendsOnlyTheSummary(t *testing.T) {
	tools, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	sent := startAliases(t, t.TempDir(), t.TempDir(), false).tools()
	for _, tool := range tools {
		got, ok := sent[tool.Name]
		if !ok {
			t.Errorf("%s is not listed", tool.Name)
			continue
		}
		if got.Description != tool.Summary || len(got.Description) > summaryBudget {
			t.Errorf("%s: the server sends %q", tool.Name, got.Description)
		}
	}
}
