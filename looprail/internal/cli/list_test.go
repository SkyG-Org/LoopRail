package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

type listFixture struct {
	project, home string
}

func newListFixture(t *testing.T) listFixture {
	f := listFixture{project: t.TempDir(), home: t.TempDir()}
	t.Setenv("HOME", f.home)
	return f
}

func (f listFixture) add(t *testing.T, scopeDir, file, text string) string {
	t.Helper()
	path := filepath.Join(catalog.LooprailsDir(scopeDir), file)
	writeFile(t, path, text)
	return path
}

func (f listFixture) listJSON(t *testing.T, args ...string) catalog.Listing {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"list", "--json", "--dir", f.project}, args...)...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var res catalog.Listing
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return res
}

func names(res catalog.Listing) map[string]string {
	out := map[string]string{}
	for _, l := range res.Looprails {
		out[filepath.Base(l.File)] = l.Scope + ":" + l.Name
	}
	return out
}

func TestListScopes(t *testing.T) {
	f := newListFixture(t)
	if res := f.listJSON(t); len(res.Looprails) != 0 || len(res.Clashes) != 0 {
		t.Errorf("no .agents/looprails anywhere: %+v", res)
	}
	good := f.add(t, f.project, "good.toml", goodLooprail)
	f.add(t, f.project, "notes.md", "not a looprail")
	f.add(t, f.home, "other.json", `{"metadata":{"spec_version":"1.0.0","name":"other"},"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"]}}}`)

	res := f.listJSON(t)
	if got := names(res); !reflect.DeepEqual(got, map[string]string{"good.toml": "project:good", "other.json": "global:other"}) {
		t.Errorf("both scopes: %v", got)
	}
	entry, _ := json.Marshal(res.Looprails[0])
	want := `{"name":"good","description":"Says hello.","scope":"project","file":` + strconv.Quote(good) +
		`,"inputs":[{"name":"who","description":"Who to greet.","schema":{"minLength":1,"type":"string"}},{"name":"loud","description":"Whether to shout.","default":false,"schema":{"type":"boolean"}}]` +
		`,"steps":[{"name":"hello","kind":"shell","description":"Greets them."}]}`
	if string(entry) != want {
		t.Errorf("project entry %s\nwant %s", entry, want)
	}
	if got := names(f.listJSON(t, "--global")); !reflect.DeepEqual(got, map[string]string{"other.json": "global:other"}) {
		t.Errorf("--global: %v", got)
	}
	_, out, _ := runCLI(t, "list", "--dir", f.project)
	for _, line := range []string{
		"good (project) " + good + "\n  Says hello.\n  input who: string, minLength 1, required\n    Who to greet.\n  input loud: boolean, default false\n    Whether to shout.\n  step hello (shell)\n    Greets them.\n",
		"other (global) ",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("text output has no %q:\n%s", line, out)
		}
	}
}

func TestListClashAndBrokenFile(t *testing.T) {
	f := newListFixture(t)
	mine := f.add(t, f.project, "review.toml", strings.Replace(goodLooprail, `"good"`, `"review"`, 1))
	theirs := f.add(t, f.home, "review.toml", strings.Replace(goodLooprail, `"good"`, `"review"`, 1))
	broken := f.add(t, f.project, "broken.toml", strings.Replace(goodLooprail, "{{ inputs.who }}", "{{ inputs.tag }}", 1))
	fine := f.add(t, f.home, "fine.toml", goodLooprail)

	res := f.listJSON(t)
	want := []catalog.Clash{{Name: "good", Files: []string{broken, fine}}, {Name: "review", Files: []string{mine, theirs}}}
	if !reflect.DeepEqual(res.Clashes, want) {
		t.Errorf("clashes %+v", res.Clashes)
	}
	var sawBroken, sawFine int
	for _, l := range res.Looprails {
		switch {
		case l.Name == "review" && !l.Clash:
			t.Errorf("%s is not marked as a clash", l.File)
		case l.File == broken:
			sawBroken++
			want := []catalog.LoadError{{Field: "step.hello.run[0]", Message: `{{ inputs.tag }}: no input is named "tag"`, Rule: "no-such-input"}}
			if l.Name != "good" || !l.Clash || !reflect.DeepEqual(l.Errors, want) {
				t.Errorf("broken entry %+v", l)
			}
		case l.File == fine:
			sawFine++
		}
	}
	if sawBroken != 1 || sawFine != 1 || len(res.Looprails) != 4 {
		t.Errorf("looprails %+v", res.Looprails)
	}
	_, out, _ := runCLI(t, "list", "--dir", f.project)
	for _, line := range []string{
		broken + " (project) is not valid:\n  step.hello.run[0]: {{ inputs.tag }}: no input is named \"tag\"\n",
		"clash: good is the name of " + broken + " and " + fine + "\n",
		"clash: review is the name of " + mine + " and " + theirs + "\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("text output has no %q:\n%s", line, out)
		}
	}
}

// TestListResolvesDirInItsEnviron checks that list finds the project, under
// the default --dir and a relative one, in its environ's working directory
// and its home in the environ's HOME, not in the process's.
func TestListResolvesDirInItsEnviron(t *testing.T) {
	t.Parallel()
	root, home := t.TempDir(), t.TempDir()
	f := listFixture{project: filepath.Join(root, "proj"), home: home}
	good := f.add(t, f.project, "good.toml", goodLooprail)
	f.add(t, f.home, "other.json", `{"metadata":{"spec_version":"1.0.0","name":"other"},"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"]}}}`)
	want := map[string]string{"good.toml": "project:good", "other.json": "global:other"}
	for _, c := range []struct{ wd, dir string }{{f.project, "."}, {root, "proj"}} {
		env := environ{vars: []string{"HOME=" + home}, wd: c.wd}
		var out, errOut strings.Builder
		if code := run(context.Background(), env, []string{"list", "--json", "--dir", c.dir}, nil, &out, &errOut); code != 0 {
			t.Fatalf("wd %s, --dir %s: exit %d: %s", c.wd, c.dir, code, errOut.String())
		}
		var res catalog.Listing
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
			t.Fatalf("%v: %s", err, out.String())
		}
		if got := names(res); !reflect.DeepEqual(got, want) || res.Looprails[0].File != good {
			t.Errorf("wd %s, --dir %s: %+v", c.wd, c.dir, res.Looprails)
		}
	}
}

func TestListProjectIsHome(t *testing.T) {
	f := newListFixture(t)
	f.add(t, f.home, "good.toml", goodLooprail)
	code, out, _ := runCLI(t, "list", "--json", "--dir", f.home)
	var res catalog.Listing
	json.Unmarshal([]byte(out), &res)
	if code != 0 || len(res.Looprails) != 1 || res.Looprails[0].Scope != "global" || len(res.Clashes) != 0 {
		t.Errorf("exit %d: %s", code, out)
	}
}
