package parity

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The packages of the types an MCP answer is made of: the server's own,
// whose fields each name what they show, and the protocol's, whose fields
// are the protocol's own names.
var (
	mcpPackage    = reflect.TypeFor[mcpserver.Answer]().PkgPath()
	eventsPackage = reflect.TypeFor[events.Line]().PkgPath()
)

// provenance is what the walk of the MCP answers found: the --std names
// they show, the server facts they use, and each field that is neither.
type provenance struct {
	shows    map[string]bool
	used     map[string]bool
	problems []string
}

// fieldProvenance walks every JSON field of every answer of answers, as
// <answer type>.<JSON name>, by reflection. A field shows the --std names
// its std tag lists, each of which must be a name of the manifest names,
// with the names above each and the event field of its event, which says
// what the answer's own place says; one of a type of protocol/events shows
// the whole of each, every name under it too, as an answer that is an
// event does. A field that is a server fact, by its key in facts, is not
// walked into, as the entry covers what it holds, but shows what its std
// tag names, as RequestOutput.ask, the server's words for a request,
// shows a question's ask. Any other field is a problem that names it, and so is a server
// fact no answer has. own is the package of the answer types:
// front/mcpserver's, or a test's.
func fieldProvenance(answers []mcpserver.Answer, names, facts []string, own string) provenance {
	p := provenance{shows: map[string]bool{}, used: map[string]bool{}}
	show := func(owner string, std []string, whole bool) {
		for _, n := range std {
			if !slices.Contains(names, n) {
				p.problems = append(p.problems, fmt.Sprintf("%s shows %s, which is no event or field of --std", owner, n))
				continue
			}
			for _, m := range names {
				if m == n || whole && strings.HasPrefix(m, n+".") || strings.HasPrefix(n, m+".") || m == event(n)+".event" {
					p.shows[m] = true
				}
			}
		}
	}
	walked := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		if walked[t] {
			return
		}
		walked[t] = true
		for f := range t.Fields() {
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			et := elem(f.Type)
			switch {
			case name == "-":
				continue
			case f.Anonymous && name == "":
				if et.Kind() == reflect.Struct && et.PkgPath() == own {
					walk(et)
				}
				continue
			}
			key := t.Name() + "." + cmpOr(name, f.Name)
			std := f.Tag.Get("std")
			if slices.Contains(facts, key) {
				p.used[key] = true
				if std != "" {
					show(key, strings.Split(std, ","), false)
				}
				continue
			}
			if std == "" {
				p.problems = append(p.problems, fmt.Sprintf("%s is neither a --std name, in a std tag, nor a server fact of %s", key, manifestFile))
				continue
			}
			show(key, strings.Split(std, ","), et.PkgPath() == eventsPackage)
			if et.Kind() == reflect.Struct && et.PkgPath() == own {
				walk(et)
			}
		}
	}
	for _, a := range answers {
		if slices.Contains(facts, a.Name) {
			p.used[a.Name] = true
		}
		if a.Std != "" {
			show(a.Name, []string{a.Std}, true)
			continue
		}
		for _, out := range a.Out {
			t := reflect.TypeOf(out)
			if t.Kind() != reflect.Struct || t.PkgPath() != own {
				p.problems = append(p.problems, fmt.Sprintf("%s answers with %s, which is no answer type of %s; set its Std to the event it is", a.Name, t, own))
				continue
			}
			walk(t)
		}
	}
	for _, key := range facts {
		if !p.used[key] {
			p.problems = append(p.problems, fmt.Sprintf("the server fact %s of %s is no field of an answer and no tool: delete it", key, manifestFile))
		}
	}
	slices.Sort(p.problems)
	p.problems = slices.Compact(p.problems)
	return p
}

// elem is t through its pointers, slices, arrays and maps.
func elem(t reflect.Type) reflect.Type {
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
}

// serverFactKeys are the fields and tools the server facts of parity.toml
// name, each on its own.
func serverFactKeys(e elements) []string {
	var out []string
	for _, f := range e.ServerFact {
		for k := range strings.SplitSeq(f.Field, ",") {
			out = append(out, strings.TrimSpace(k))
		}
	}
	return out
}

// mcpShows are the --std names the MCP answers show, as their std tags
// say: what the MCP consumer consumes.
func mcpShows() []string {
	names, err := manifestNames()
	if err != nil {
		panic(err)
	}
	e, err := decodeElements()
	if err != nil {
		panic(err)
	}
	p := fieldProvenance(mcpserver.Answers(), names, serverFactKeys(e), mcpPackage)
	var out []string
	for _, n := range names {
		if p.shows[n] {
			out = append(out, n)
		}
	}
	return out
}

// Every JSON field of every tool's answer and every resource's payload
// shows a --std name, as its std tag says, or is a server fact of
// parity.toml with its reason, and every server fact is in an answer.
func TestEveryFieldOfAnMCPAnswerHasItsProvenance(t *testing.T) {
	p := fieldProvenance(mcpserver.Answers(), manifest(t), serverFactKeys(readElements(t)), mcpPackage)
	for _, problem := range p.problems {
		t.Error(problem)
	}
}

// probeOut is an answer with a field added that is neither a --std name
// nor a server fact, and one whose std tag names no --std name.
type probeOut struct {
	Steps   []probeStep `json:"steps" std:"step"`
	Nowhere string      `json:"nowhere" std:"step.nowhere"`
}

type probeStep struct {
	Name   string `json:"name" std:"step.step"`
	Colour string `json:"colour"`
}

// A field added to an answer with no std tag and no server fact fails and
// is named, and so do a std tag that names no --std name, a field that is
// no longer a server fact, and a server fact no answer has.
func TestAFieldWithNoProvenanceFails(t *testing.T) {
	names, facts := manifest(t), serverFactKeys(readElements(t))
	own := reflect.TypeFor[probeOut]().PkgPath()
	got := fieldProvenance([]mcpserver.Answer{{Name: "get_probe", Out: []any{probeOut{}}}}, names, nil, own).problems
	want := []string{
		"probeOut.nowhere shows step.nowhere, which is no event or field of --std",
		"probeStep.colour is neither a --std name, in a std tag, nor a server fact of ../parity.toml",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the probe: %q, want %q", got, want)
	}
	without := slices.DeleteFunc(slices.Clone(facts), func(k string) bool { return k == "RunOutput.pid" })
	got = fieldProvenance(mcpserver.Answers(), names, without, mcpPackage).problems
	if want := []string{"RunOutput.pid is neither a --std name, in a std tag, nor a server fact of ../parity.toml"}; !slices.Equal(got, want) {
		t.Errorf("without the server fact: %q, want %q", got, want)
	}
	got = fieldProvenance(mcpserver.Answers(), names, append(slices.Clone(facts), "RunOutput.colour"), mcpPackage).problems
	if want := []string{"the server fact RunOutput.colour of ../parity.toml is no field of an answer and no tool: delete it"}; !slices.Equal(got, want) {
		t.Errorf("with a server fact no answer has: %q, want %q", got, want)
	}
}

// event is the event a --std name is of: step for step.tokens.in.
func event(name string) string {
	e, _, _ := strings.Cut(name, ".")
	return e
}
