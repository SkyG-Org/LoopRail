package specdoc

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
)

type example struct {
	Name    string
	Section string
	Title   string
	TOML    string
	// JSON is set when TOML holds a JSON file instead.
	JSON bool
	// Files are written next to the looprail before it loads: its briefs,
	// and the looprails its looprail steps name.
	Files map[string]string
	// Missing names a file the example loads with spec.Load, as looprail
	// doctor does, but never writes. TOML is then empty.
	Missing string
	Err     string
	// Rule is the id of the rule an invalid example breaks. Every error
	// it fails with must come from that rule.
	Rule string
	// SchemaRejects is set on an invalid example the JSON Schema rejects
	// too, and left unset on one it accepts. The tests check both.
	SchemaRejects bool
}

func (e example) Valid() bool { return e.Err == "" }

// noExample names the rules no file can break, with the reason the spec
// shows. Every other rule needs an example.
var noExample = map[string]string{
	"looprail-path":            "it fails only when looprail cannot read its own working directory",
	"json-encode":              "every JSON value looprail accepts has a TOML form",
	"spec-since":               "every field and kind entered the format in 1.0.0 or before, so no file that declares a spec version looprail reads can use one that is newer",
	"override-reusable-inline": "an override's agent takes only a name, so no override puts an inline command in place of a named agent",
}

func (e example) load() (string, error) {
	dir, err := os.MkdirTemp("", "looprail-spec-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for name, text := range e.Files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	if e.Missing != "" {
		_, err := spec.Load(filepath.Join(dir, e.Missing))
		return dir, err
	}
	name := "looprail.toml"
	if e.JSON {
		name = "looprail.json"
	}
	f, err := spec.Parse([]byte(e.TOML), spec.Source{Path: filepath.Join(dir, name), Dir: dir, JSON: e.JSON})
	if err == nil {
		err = f.LoadRuns(dir)
	}
	return dir, err
}

const (
	systemError = "<the system's error>"
	jsonError   = "<the JSON decoder's error>"
)

// Text from the operating system differs between systems, and
// encoding/json's between Go versions, so the spec shows a placeholder in
// its place and stays the same wherever it is generated.
var platformText = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(strings.Join([]string{
		regexp.QuoteMeta(syscall.ENOENT.Error()), regexp.QuoteMeta(syscall.ENOTDIR.Error()),
		regexp.QuoteMeta(syscall.EISDIR.Error()), regexp.QuoteMeta(syscall.EACCES.Error()),
	}, "|")), systemError},
	{regexp.MustCompile(`(json: cannot unmarshal|invalid character|unexpected end of JSON input)[^\n]*`), jsonError},
}

func normalize(msg string) string {
	for _, p := range platformText {
		msg = p.re.ReplaceAllLiteralString(msg, p.with)
	}
	return msg
}

// brokenRules lists the rule of each error err holds, "" for one no rule
// built.
func brokenRules(err error) []string {
	var errs spec.Errors
	if !errors.As(err, &errs) {
		return []string{""}
	}
	var ids []string
	for _, fe := range errs {
		if !slices.Contains(ids, fe.Rule) {
			ids = append(ids, fe.Rule)
		}
	}
	return ids
}

func checkExamples(examples []example) (map[string]string, error) {
	got := map[string]string{}
	seen := map[string]bool{}
	for _, e := range examples {
		if e.Name == "" || seen[e.Name] {
			return nil, fmt.Errorf("spec: an example in examples.go has no name, or shares %q", e.Name)
		}
		seen[e.Name] = true
		switch {
		case e.Missing != "" && e.Section != ruleSection:
			return nil, fmt.Errorf("spec: example %s loads a missing file, which only the list of rules can show; leave its Section empty", e.Name)
		case e.Missing != "" && e.TOML != "":
			return nil, fmt.Errorf("spec: example %s loads the missing file %s, so it shows no TOML; remove its TOML", e.Name, e.Missing)
		case e.Missing == "" && !strings.HasPrefix(e.TOML, "\n"):
			return nil, fmt.Errorf("spec: example %s: start its TOML with a newline, as the others do", e.Name)
		case normalize(e.Err) != e.Err:
			return nil, fmt.Errorf("spec: example %s expects text that differs between systems or Go versions; expect %q or %q in its place", e.Name, systemError, jsonError)
		}
		dir, err := e.load()
		msg := ""
		if err != nil {
			msg = normalize(strings.ReplaceAll(err.Error(), dir+string(filepath.Separator), ""))
		}
		switch {
		case e.Valid() && err != nil:
			return nil, fmt.Errorf("spec: example %s should load, but fails:\n%v", e.Name, msg)
		case e.Valid() && e.Rule != "":
			return nil, fmt.Errorf("spec: example %s loads, so it breaks no rule; remove its Rule", e.Name)
		case !e.Valid() && err == nil:
			return nil, fmt.Errorf("spec: example %s should fail with %q, but loads", e.Name, e.Err)
		case !e.Valid() && !strings.Contains(msg, e.Err):
			return nil, fmt.Errorf("spec: example %s should fail with %q, but fails with:\n%v", e.Name, e.Err, msg)
		case err != nil:
			if ids := brokenRules(err); !slices.Equal(ids, []string{e.Rule}) {
				return nil, fmt.Errorf("spec: example %s should break only the rule %q, but breaks %q:\n%v", e.Name, e.Rule, ids, msg)
			}
			got[e.Name] = msg
		}
	}
	return got, nil
}

// ruleExamples maps each rule to the examples that break it. It fails on
// a rule with no example and no reason in noExample, and on an example
// that names no rule.
func ruleExamples(examples []example) (map[string][]example, error) {
	by := map[string][]example{}
	ids := map[string]bool{}
	for _, r := range rules.All() {
		ids[r.ID] = true
	}
	for _, e := range examples {
		if e.Valid() {
			continue
		}
		if !ids[e.Rule] {
			return nil, fmt.Errorf("spec: example %s names the rule %q, which does not exist; set Rule to the id of the rule it breaks", e.Name, e.Rule)
		}
		by[e.Rule] = append(by[e.Rule], e)
	}
	var errs []string
	for _, r := range rules.All() {
		_, exempt := noExample[r.ID]
		switch {
		case exempt && len(by[r.ID]) > 0:
			errs = append(errs, fmt.Sprintf("the rule %s has an example, so remove it from noExample in check.go", r.ID))
		case !exempt && len(by[r.ID]) == 0:
			errs = append(errs, fmt.Sprintf("the rule %s has no example; add an invalid example with Rule: %q to examples.go", r.ID, r.ID))
		}
	}
	for id := range noExample {
		if !ids[id] {
			errs = append(errs, fmt.Sprintf("noExample in check.go names %s, which is not a rule", id))
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		return nil, fmt.Errorf("spec: %s", strings.Join(errs, "\n"))
	}
	return by, nil
}

// checkSince fails on a field or kind with no entry in since, on an entry
// for neither, on one whose LRP is not implemented or accepted at its
// version, and on a spec.Version below the highest entry. places are the
// fields fields.go describes, and the loader must name them the same.
func checkSince(since map[string]spec.Since, places []string, set lrp.Set) error {
	byNumber := map[int]lrp.Proposal{}
	for _, p := range set.Proposals() {
		byNumber[p.Number] = p
	}
	var errs []string
	fail := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	kinds := map[string]bool{}
	for _, k := range spec.Kinds {
		kinds[spec.KindPlace(k)] = true
		if _, ok := since[spec.KindPlace(k)]; !ok {
			fail("the kind %s has no since; add %q to SinceTable in spec/since.go", k, spec.KindPlace(k))
		}
	}
	for _, p := range places {
		if _, ok := since[p]; !ok {
			fail("the field %s has no since; add %q to SinceTable in spec/since.go", p, p)
		}
	}
	highest, at := spec.SpecVersion{}, ""
	for _, place := range slices.Sorted(maps.Keys(since)) {
		s := since[place]
		if !kinds[place] && !slices.Contains(places, place) {
			fail("SinceTable in spec/since.go has %s, which is no field or kind; remove it", place)
		}
		v, err := spec.ParseVersion(s.Version)
		if err != nil {
			fail("the since of %s: %v", place, err)
			continue
		}
		if v.Compare(highest) > 0 {
			highest, at = v, place
		}
		p, ok := byNumber[s.LRP]
		switch {
		case !ok:
			fail("the since of %s names %s, which does not exist", place, lrp.ID(s.LRP))
		case p.Status != lrp.Implemented && p.Status != lrp.Accepted:
			fail("the since of %s names %s, which is %s; name an implemented or accepted LRP", place, lrp.ID(s.LRP), p.Status)
		case p.Since != "" && p.Since != s.Version:
			fail("the since of %s is %s, but %s was implemented in %s", place, s.Version, lrp.ID(s.LRP), p.Since)
		}
	}
	if at != "" && spec.Current().Compare(highest) < 0 {
		fail("spec.Version is %s, lower than %s, the since of %s; raise it", spec.Version, highest, at)
	}
	loader := spec.Places()
	for _, p := range loader {
		if !slices.Contains(places, p) {
			fail("the loader names the place %s, which fields.go does not describe; name it as fields.go does in placeTables or placeBases in spec/since.go", p)
		}
	}
	for _, p := range places {
		if !slices.Contains(loader, p) {
			fail("fields.go describes %s, which the loader does not name; name it so in placeTables or placeBases in spec/since.go", p)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("spec: %s", strings.Join(errs, "\n"))
	}
	return nil
}
