package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// answerNameProblems is each tool of tools and each resource of runs of
// resources that answers does not name, and each name of answers that is
// neither, so a tool or resource Answers leaves out is never one the
// parity checks of front/parity skip.
func answerNameProblems(answers []Answer, tools, resources []string) []string {
	var out []string
	named := map[bool]map[string]bool{false: {}, true: {}}
	for _, a := range answers {
		if named[a.Resource][a.Name] {
			out = append(out, fmt.Sprintf("Answers names %s twice", a.Name))
		}
		named[a.Resource][a.Name] = true
	}
	for resource, names := range map[bool][]string{false: tools, true: resources} {
		what := "tool"
		if resource {
			what = "resource of runs"
		}
		for _, n := range names {
			if !named[resource][n] {
				out = append(out, fmt.Sprintf("the %s %s has no Answer: add it to Answers in answers.go, with what it answers with and the replies it sends", what, n))
			}
		}
		for n := range named[resource] {
			if !slices.Contains(names, n) {
				out = append(out, fmt.Sprintf("Answers names the %s %s, which the server has not", what, n))
			}
		}
	}
	slices.Sort(out)
	return out
}

// served are the tools the server lists, and its resources of runs: every
// template, and every resource listed under RunsURI or RunURI, by the
// name of its template, as looprail-run for looprail-run/<id>.
func served(t *testing.T) (tools, resources []string) {
	t.Helper()
	_, cs := resourceSession(t, newFakeRuns(recordedRuns(t)...), 0)
	ctx := context.Background()
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tool.Name)
	}
	for rt, err := range cs.ResourceTemplates(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		resources = append(resources, rt.Name)
	}
	for r, err := range cs.Resources(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if r.URI != RunsURI && !strings.HasPrefix(r.URI, RunURI) {
			continue
		}
		if name, _, _ := strings.Cut(r.Name, "/"); !slices.Contains(resources, name) {
			resources = append(resources, name)
		}
	}
	return tools, resources
}

// Answers names every tool the server has, which are the tools of
// Catalog, and every resource of runs it lists or has a template of, and
// nothing else.
func TestAnswersAreEveryToolAndRunResource(t *testing.T) {
	tools, resources := served(t)
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range catalog {
		names = append(names, tool.Name)
	}
	if !slices.Equal(slices.Sorted(slices.Values(tools)), slices.Sorted(slices.Values(names))) {
		t.Errorf("the server lists the tools %q, and Catalog %q", tools, names)
	}
	for _, p := range answerNameProblems(Answers(), tools, resources) {
		t.Error(p)
	}
}

// A tool or a resource of runs Answers leaves out fails and is named, and
// so does an Answer of neither.
func TestAToolOrResourceAnswersLeavesOutFails(t *testing.T) {
	tools, resources := served(t)
	answers := slices.DeleteFunc(Answers(), func(a Answer) bool {
		return a.Name == "get_looprail_trail" || a.Name == "looprail-run-limits"
	})
	answers = append(answers, Answer{Name: "get_looprail_probe", Run: true})
	want := []string{
		"Answers names the tool get_looprail_probe, which the server has not",
		"the resource of runs looprail-run-limits has no Answer: add it to Answers in answers.go, with what it answers with and the replies it sends",
		"the tool get_looprail_trail has no Answer: add it to Answers in answers.go, with what it answers with and the replies it sends",
	}
	if got := answerNameProblems(answers, tools, resources); !slices.Equal(got, want) {
		t.Errorf("problems\n%q\nwant\n%q", got, want)
	}
}
