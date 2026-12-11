package parity

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
)

// splitNames are the names a comma-separated list holds.
func splitNames(s string) []string {
	var out []string
	for n := range strings.SplitSeq(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// answerKind says what the answer named name is, a tool or a resource,
// and whether there is one.
func answerKind(answers []mcpserver.Answer, name string) (mcpserver.Answer, bool) {
	i := slices.IndexFunc(answers, func(a mcpserver.Answer) bool { return a.Name == name })
	if i < 0 {
		return mcpserver.Answer{}, false
	}
	return answers[i], true
}

func kindOf(a mcpserver.Answer) string {
	if a.Resource {
		return "resource"
	}
	return "tool"
}

// mcpCoverage is what is wrong with the MCP side of the manifest e, given
// the tools and resources answers and the views of the app apps, by their
// URIs: an element, an exempt one too, that names no tool or resource and
// is not exempt for MCP, or both; a name no tool or resource has; a view
// of the app with no entry, or one that names no resource; and a tool or
// resource of runs that no element and no view names.
func mcpCoverage(e elements, answers []mcpserver.Answer, apps []string) []string {
	var out []string
	named := map[string]bool{}
	check := func(what string, s shownBy) {
		switch {
		case s.MCP == "" && strings.TrimSpace(s.MCPExempt) == "":
			out = append(out, fmt.Sprintf("%s names no MCP tool or resource in %s, nor says in mcp_exempt why MCP has none", what, manifestFile))
		case s.MCP != "" && s.MCPExempt != "":
			out = append(out, fmt.Sprintf("%s names MCP tools and resources and is exempt for MCP too", what))
		}
		for _, n := range splitNames(s.MCP) {
			named[n] = true
			if _, ok := answerKind(answers, n); !ok {
				out = append(out, fmt.Sprintf("%s is shown by the MCP %q, which is no tool or resource", what, n))
			}
		}
	}
	for _, el := range e.Element {
		check(fmt.Sprintf("data-el=%q", el.Web), el.shownBy)
	}
	for _, x := range e.Exempt {
		if x.Web != "" {
			check(fmt.Sprintf("data-el=%q", x.Web), x.shownBy)
		}
	}
	listed := map[string]bool{}
	for _, v := range e.App {
		listed[v.URI] = true
		what := fmt.Sprintf("the app view %s", v.URI)
		if !slices.Contains(apps, v.URI) {
			out = append(out, fmt.Sprintf("%s lists %s, which mcpserver.Apps() does not have", manifestFile, what))
		}
		check(what, shownBy{MCP: v.MCP})
		if !slices.ContainsFunc(splitNames(v.MCP), func(n string) bool { a, ok := answerKind(answers, n); return ok && a.Resource }) {
			out = append(out, fmt.Sprintf("%s names no resource it draws the run from", what))
		}
	}
	for _, uri := range apps {
		if !listed[uri] {
			out = append(out, fmt.Sprintf("the app view %s has no entry in %s: name the resources it draws a run from", uri, manifestFile))
		}
	}
	for _, x := range e.AppExempt {
		if strings.TrimSpace(x.Reason) == "" || x.What == "" {
			out = append(out, fmt.Sprintf("the app's exemption %q in %s does not say what it is and why", x.What, manifestFile))
		}
	}
	for _, a := range answers {
		if a.Run && !named[a.Name] {
			out = append(out, fmt.Sprintf("the MCP %s %s, of runs, is named by no element and no view of the app in %s", kindOf(a), a.Name, manifestFile))
		}
	}
	slices.Sort(out)
	return out
}

// appURIs are the URIs of the app's views.
func appURIs() []string {
	var out []string
	for _, a := range mcpserver.Apps() {
		out = append(out, a.URI)
	}
	return out
}

// Every element of the page names the MCP tools and resources that show
// it, or why none does, every view of the app names its resources, and
// every tool and resource of runs is named.
func TestEveryElementNamesItsMCPToolOrAnExemption(t *testing.T) {
	for _, p := range mcpCoverage(readElements(t), mcpserver.Answers(), appURIs()) {
		t.Error(p)
	}
}

// An element added with no mcp entry fails, and so do a tool of runs no
// element names, a name no tool has, and a view of the app with no entry.
func TestMCPCoverageNamesWhatIsMissing(t *testing.T) {
	e := readElements(t)
	e.Element = append(e.Element, element{Web: "new-thing", Pane: "steps"})
	e.Element[0].MCP, e.Element[0].MCPExempt = "get_looprail_colour", ""
	answers := append(mcpserver.Answers(), mcpserver.Answer{Name: "get_looprail_probe", Run: true})
	got := mcpCoverage(e, answers, append(appURIs(), "ui://looprail/probe"))
	want := []string{
		`data-el="new-thing" names no MCP tool or resource in ../parity.toml, nor says in mcp_exempt why MCP has none`,
		fmt.Sprintf(`data-el=%q is shown by the MCP "get_looprail_colour", which is no tool or resource`, e.Element[0].Web),
		"the MCP tool get_looprail_probe, of runs, is named by no element and no view of the app in ../parity.toml",
		"the app view ui://looprail/probe has no entry in ../parity.toml: name the resources it draws a run from",
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("coverage\n%q\nwant\n%q", got, want)
	}
}
