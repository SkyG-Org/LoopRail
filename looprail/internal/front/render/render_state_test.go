package render

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/design"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// stateDataEl finds the state data of each view of a page, after its id.
var stateDataEl = regexp.MustCompile(`(?s)<div class="view" data-view="([^"]+)".*?<script type="application/json" class="statedata">(.*?)</script>`)

// pageStateData is the state data each view of page carries, as JSON
// decodes it, by view id.
func pageStateData(t *testing.T, page string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, m := range stateDataEl.FindAllStringSubmatch(body(page), -1) {
		var d map[string]any
		if err := json.Unmarshal([]byte(m[2]), &d); err != nil {
			t.Fatalf("the state data of %s: %v", m[1], err)
		}
		out[m[1]] = d
	}
	return out
}

// designStateData is the design event of a fixture, its looprail steps'
// paths relative to base, as JSON decodes it, cut to the fields the page's
// state data holds.
func designStateData(t *testing.T, name, base string) map[string]any {
	t.Helper()
	b, err := json.Marshal(design.Of(loadFixture(t, name), base))
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	keep := func(m map[string]any, keys ...string) map[string]any {
		out := map[string]any{}
		for _, k := range keys {
			if v, ok := m[k]; ok {
				out[k] = v
			}
		}
		return out
	}
	out := keep(d, "looprail", "path", "state")
	var steps []any
	for _, s := range d["steps"].([]any) {
		steps = append(steps, keep(s.(map[string]any), "step", "state", "state_file", "takes", "runs"))
	}
	out["steps"] = steps
	return out
}

// The page of a looprail that keeps state carries the state part of its
// design event, the same as the live page gets from the run: its state,
// what each step references, and the state and the outputs from state of
// each looprail it runs.
func TestThePageCarriesTheStateOfTheDesign(t *testing.T) {
	page, err := HTML(loadFixture(t, "state.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := pageStateData(t, string(page))
	want := designStateData(t, "state.toml", ".")
	if !reflect.DeepEqual(got["overview"], want) {
		g, _ := json.Marshal(got["overview"])
		w, _ := json.Marshal(want)
		t.Errorf("the page's state data\n got  %s\n want %s", g, w)
	}
	state := want["state"].([]any)
	if len(state) != 5 || state[0].(map[string]any)["default"] != "plan" || len(state[2].(map[string]any)["items"].([]any)) != 2 {
		t.Errorf("the fixture's state is %v", state)
	}
	for _, s := range []string{`data-path="ticket/checks/lint"`, `class="stmode" href="#overview~state" data-to="state"`, pageAssets.StateJS, pageAssets.StateCSS} {
		if !strings.Contains(string(page), s) {
			t.Errorf("the page has no %.80s", s)
		}
	}
}

// A folder's page carries the state of each looprail that keeps state in
// its own view, and none in a view of one that keeps none.
func TestAFolderCarriesTheStateOfEachLooprail(t *testing.T) {
	page := string(stateFolder(t))
	got := pageStateData(t, page)
	if len(got) != 3 || got["ship"] != nil {
		t.Fatalf("the views with state data are %v", reflect.ValueOf(got).MapKeys())
	}
	for id, name := range map[string]string{"state": "state.toml", "state-ticket": "state-ticket.toml", "state-checks": "state-checks.toml"} {
		if want := designStateData(t, name, fixtures); !reflect.DeepEqual(got[id], want) {
			t.Errorf("%s's state data differs from its design's", id)
		}
	}
	if strings.Contains(page, `href="#ship~state"`) || !strings.Contains(page, `href="#state~state"`) {
		t.Error("the State links are on the wrong views")
	}
}

// A looprail that keeps no state, and runs none that does, draws as it did
// before render drew state: no state data, State link, step path or state
// script.
func TestAPageWithNoStateIsAsBefore(t *testing.T) {
	for name, page := range map[string]string{"file": filePage(t), "folder": folderPage(t)} {
		for _, gone := range []string{`class="statedata"`, `class="stmode"`, "data-path="} {
			if strings.Contains(body(page), gone) {
				t.Errorf("the %s page has %s", name, gone)
			}
		}
		for _, gone := range []string{pageAssets.StateJS, pageAssets.StateCSS, "looprailStateFile"} {
			if strings.Contains(page, gone) {
				t.Errorf("the %s page carries %.80s", name, gone)
			}
		}
	}
}

func stateFolder(t *testing.T) []byte {
	t.Helper()
	var entries []Entry
	for _, name := range []string{"state.toml", "state-ticket.toml", "state-checks.toml", "ship.toml"} {
		entries = append(entries, Entry{Path: filepath.Join(fixtures, name), File: loadFixture(t, name)})
	}
	page, err := Folder(fixtures, fixtures, entries)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// The page of state.toml draws its chips, Its state buttons and State view
// as the live page draws them for a run that changed none of its state, as
// testdata/live-state-render.js checks on both, and on a folder that
// holds it.
func TestThePageDrawsTheStateAsTheLivePage(t *testing.T) {
	browser := browsertest.Chromium(t)
	file, err := HTML(loadFixture(t, "state.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var head strings.Builder
	for _, name := range []string{"live-prelude.js", "live-state-render.js"} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		head.WriteString("<script>")
		head.Write(b)
		head.WriteString("</script>")
	}
	dir := t.TempDir()
	write := func(name string, page []byte) string {
		path := filepath.Join(dir, name)
		page = []byte(strings.Replace(string(page), "<head>", "<head>"+head.String(), 1))
		if err := os.WriteFile(path, page, 0o600); err != nil {
			t.Fatal(err)
		}
		return "file://" + path
	}
	pages := map[string]string{
		"live":   "file://" + liveFile(t, "state.toml", "live-state-render.js"),
		"file":   write("file.html", file),
		"folder": write("folder.html", stateFolder(t)) + "?page=folder",
	}
	for _, size := range []string{"390,844", "1440,1000"} {
		for name, url := range pages {
			t.Run(name+"-"+size, func(t *testing.T) {
				browse(t, browser, filepath.Join(dir, "profile-"+name+"-"+size), size, url)
			})
		}
	}
}
