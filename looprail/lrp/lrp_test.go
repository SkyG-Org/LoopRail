package lrp

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTheEmbeddedSetPassesItsChecks(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatal(err)
	}
	ps, err := Proposals()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) < 2 || ps[0].Number != 0 || ps[1].Number != 1 {
		t.Errorf("proposals: %+v", ps)
	}
}

func TestTheGuideTo1HasItsMarkedSteps(t *testing.T) {
	ms, err := MigrationsBetween("0.10.0", "1.0.0")
	if err != nil || len(ms) != 1 {
		t.Fatalf("guides to 1.0.0: %+v, %v", ms, err)
	}
	want := []string{
		"spec-version automatic", "schema-from-type automatic", "items-to-object automatic",
		"state-default by hand", "shell-boolean by hand", "agent-named automatic",
		"llm-removed-provider by hand", "command-endpoint automatic",
	}
	var got []string
	for _, st := range ms[0].Steps {
		mark := markByHand
		if st.Automatic {
			mark = markAutomatic
		}
		got = append(got, st.ID+" "+mark)
		if st.Text == "" || strings.HasPrefix(st.Text, "(") {
			t.Errorf("step %s: text %q", st.ID, st.Text)
		}
	}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(got, ", "), strings.Join(want, ", "))
	}
}

func TestGuideStepsKeepTheirText(t *testing.T) {
	files := valid()
	files["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1",
		"Each step has a mark.\n\n1. `first-fix` (by hand): change\n   this field.\n2. `second-fix` (automatic): set it.\n\nThen load it.\n"))
	s := load(t, files)
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	got := s.Migrations()[0].Steps
	want := []Step{{ID: "first-fix", Text: "change this field."}, {ID: "second-fix", Automatic: true, Text: "set it."}}
	if !slices.Equal(got, want) {
		t.Errorf("steps: %+v, want %+v", got, want)
	}
}

func TestMigrationsBetween(t *testing.T) {
	if ms, err := MigrationsBetween("0.1.0", "0.1.0"); err != nil || len(ms) != 0 {
		t.Errorf(`MigrationsBetween("0.1.0", "0.1.0") = %+v, %v`, ms, err)
	}
	if _, err := MigrationsBetween("0.1.0", "0.1"); err == nil {
		t.Error("a short version should fail")
	}
	if _, err := MigrationsBetween("", "0.1.0"); err == nil {
		t.Error("a missing from should fail")
	}
}

func TestMigrationsBetweenKeepsVersionOrder(t *testing.T) {
	files := valid()
	files["proposals/0002-two.md"] = file(proposalFile("2", "implemented", "breaking", "2.0.0", "2.0.0"))
	files["proposals/0003-three.md"] = file(proposalFile("3", "implemented", "breaking", "10.0.0", "10.0.0"))
	files["migrations/2.0.0.md"] = file(guideFile("2.0.0", "1.0.0", "2"))
	files["migrations/10.0.0.md"] = file(guideFile("10.0.0", "2.0.0", "3"))
	s := load(t, files)
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		from, to string
		want     []string
	}{
		{"0.1.0", "10.0.0", []string{"1.0.0", "2.0.0", "10.0.0"}},
		{"0.3.5", "2.0.0", []string{"1.0.0", "2.0.0"}},
		{"1.0.0", "2.0.0", []string{"2.0.0"}},
		{"2.0.0", "2.1.0", nil},
	} {
		ms, err := s.MigrationsBetween(tt.from, tt.to)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range ms {
			got = append(got, m.To)
		}
		if strings.Join(got, " ") != strings.Join(tt.want, " ") {
			t.Errorf("%q to %q: %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestCheckPassesASupersededLRP(t *testing.T) {
	files := valid()
	files["proposals/0002-old.md"] = file(proposalFile("2", "superseded", "feature", "", ""))
	files["proposals/0003-new.md"] = file(superseding(proposalFile("3", "draft", "feature", "", ""), "2"))
	if err := load(t, files).Check(); err != nil {
		t.Fatal(err)
	}
}

func TestParseVersion(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want Version
		bad  bool
	}{
		{in: "0.1.0", want: Version{0, 1, 0}},
		{in: "1.2.10", want: Version{1, 2, 10}},
		{in: "01.2.3", bad: true},
		{in: "1.02.3", bad: true},
		{in: "1.2.00", bad: true},
		{in: "1.2", bad: true},
		{in: "1.2.", bad: true},
		{in: "1.2.3.4", bad: true},
		{in: "", bad: true},
		{in: "v1.2.3", bad: true},
		{in: "1.2.3-rc1", bad: true},
		{in: "1.+2.3", bad: true},
		{in: "1.-2.3", bad: true},
		{in: "1.2.99999999999999999999", bad: true},
	} {
		v, err := ParseVersion(tt.in)
		switch {
		case tt.bad && err == nil:
			t.Errorf("%q: parsed as %v", tt.in, v)
		case tt.bad && err.Error() != `"`+tt.in+`" is not MAJOR.MINOR.PATCH, such as 0.1.0`:
			t.Errorf("%q: error %q", tt.in, err)
		case !tt.bad && (err != nil || v != tt.want || v.String() != tt.in):
			t.Errorf("%q: got %v, %v", tt.in, v, err)
		}
	}
}

func TestCompareVersionStrings(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "1.99.99", 1},
		{"1.2.3", "bad", -1},
		{"bad", "9.9.9", 1},
		{"01.0.0", "9.9.9", 1},
		{"a", "b", -1},
		{"b", "a", 1},
		{"1.02.0", "1.02.0", 0},
	} {
		if got := CompareVersionStrings(tt.a, tt.b); got != tt.want {
			t.Errorf("CompareVersionStrings(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestChangelog(t *testing.T) {
	files := valid()
	files["proposals/0001-one.md"] = file(proposalFile("1", "implemented", "feature", "0.1.0", ""))
	files["proposals/0002-two.md"] = file(proposalFile("2", "implemented", "feature", "0.2.0", ""))
	files["proposals/0003-three.md"] = file(proposalFile("3", "implemented", "clarification", "0.1.0", ""))
	files["proposals/0004-four.md"] = file(proposalFile("4", "accepted", "feature", "", ""))
	rs := load(t, files).Changelog()
	if len(rs) != 2 || rs[0].Version != "0.2.0" || len(rs[0].Proposals) != 1 || rs[1].Version != "0.1.0" || len(rs[1].Proposals) != 2 || rs[1].Proposals[1].Number != 3 {
		t.Errorf("changelog: %+v", rs)
	}
}

func TestCheckFails(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(fstest.MapFS)
		want string
	}{
		{"a duplicate number", func(f fstest.MapFS) {
			f["proposals/0001-again.md"] = file(proposalFile("1", "draft", "feature", "", ""))
		}, "are both LRP-0001"},
		{"an unknown status", func(f fstest.MapFS) { f["proposals/0002-x.md"] = file(proposalFile("2", "done", "feature", "", "")) }, `LRP-0002 (proposals/0002-x.md): unknown status "done"`},
		{"an unknown type", func(f fstest.MapFS) { f["proposals/0002-x.md"] = file(proposalFile("2", "draft", "tweak", "", "")) }, `unknown type "tweak"`},
		{"an implemented LRP without since", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(proposalFile("2", "implemented", "feature", "", ""))
		}, "LRP-0002 (proposals/0002-x.md) is implemented but has no since"},
		{"a breaking LRP without its guide", func(f fstest.MapFS) { delete(f, "migrations/1.0.0.md") }, "LRP-0001 (proposals/0001-one.md) is breaking, and its migration guide migrations/1.0.0.md does not exist"},
		{"a breaking LRP naming no guide", func(f fstest.MapFS) { f["proposals/0002-x.md"] = file(proposalFile("2", "draft", "breaking", "", "")) }, "LRP-0002 (proposals/0002-x.md) is breaking but names no migration guide"},
		{"a guide naming no LRP", func(f fstest.MapFS) { f["migrations/1.0.0.md"] = file(guideFile("1.0.0", "0.1.0", "1, 9")) }, "migrations/1.0.0.md names LRP-0009, which does not exist"},
		{"a bad from", func(f fstest.MapFS) { f["migrations/1.0.0.md"] = file(guideFile("1.0.0", "0.1", "1")) }, `migrations/1.0.0.md: from: "0.1" is not MAJOR.MINOR.PATCH`},
		{"a guide naming a clarification", func(f fstest.MapFS) { f["migrations/1.0.0.md"] = file(guideFile("1.0.0", "0.1.0", "1, 0")) }, "migrations/1.0.0.md names LRP-0000, which is clarification, not breaking"},
		{"a guide naming another version's LRP", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(proposalFile("2", "draft", "breaking", "", "2.0.0"))
			f["migrations/2.0.0.md"] = file(guideFile("2.0.0", "1.0.0", "2, 1"))
		}, "migrations/2.0.0.md names LRP-0001, whose migration is 1.0.0, not 2.0.0"},
		{"a guide that does not list its LRP", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(proposalFile("2", "draft", "breaking", "", "1.0.0"))
		}, "LRP-0002 (proposals/0002-x.md) names migration guide 1.0.0, which does not list it; add 2 to lrp in migrations/1.0.0.md"},
		{"a from not below to", func(f fstest.MapFS) { f["migrations/1.0.0.md"] = file(guideFile("1.0.0", "1.0.0", "1")) }, "migrations/1.0.0.md: from 1.0.0 is not below to 1.0.0"},
		{"an LRP superseding itself", func(f fstest.MapFS) {
			f["proposals/0001-one.md"] = file(superseding(proposalFile("1", "superseded", "breaking", "", "1.0.0"), "1"))
		}, "LRP-0001 (proposals/0001-one.md) supersedes itself"},
		{"superseding an LRP still in force", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(superseding(proposalFile("2", "draft", "feature", "", ""), "0"))
		}, "LRP-0002 (proposals/0002-x.md) supersedes LRP-0000, which is accepted; set its status to superseded"},
		{"a superseded LRP nothing supersedes", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(proposalFile("2", "superseded", "feature", "", ""))
		}, "LRP-0002 (proposals/0002-x.md) is superseded, but no LRP names it in supersedes"},
		{"a guide with no steps", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file("---\nto: 1.0.0\nfrom: 0.1.0\nlrp: 1\n---\n\nWhat changed.\n")
		}, "migrations/1.0.0.md: has no ## Steps section"},
		{"a step with no id", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1", "1. `a` (automatic): a.\n2. Do it.\n"))
		}, "migrations/1.0.0.md: step 2 has no fix id"},
		{"an unmarked step", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1", "1. `do-it`: do it.\n"))
		}, "migrations/1.0.0.md: step 1 (do-it) has no mark"},
		{"an unknown mark", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1", "1. `do-it` (manual): do it.\n"))
		}, `migrations/1.0.0.md: step 1 (do-it): unknown mark "manual"`},
		{"a step with no colon after its mark", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1", "1. `first-fix` (by hand): change it.\n2. `second-fix` (automatic) set it.\n"))
		}, "migrations/1.0.0.md: step 2 (second-fix) has no colon after its mark"},
		{"a repeated id", func(f fstest.MapFS) {
			f["migrations/1.0.0.md"] = file(guideWithSteps("1.0.0", "0.1.0", "1", "1. `do-it` (automatic): a.\n2. `do-it` (by hand): b.\n"))
		}, "migrations/1.0.0.md: steps 1 and 2 both have the fix id do-it"},
		{"a bad since", func(f fstest.MapFS) {
			f["proposals/0002-x.md"] = file(proposalFile("2", "implemented", "feature", "v0.2", ""))
		}, `since: "v0.2" is not MAJOR.MINOR.PATCH`},
	} {
		files := valid()
		tt.edit(files)
		err := load(t, files).Check()
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func TestLoadFails(t *testing.T) {
	for _, tt := range []struct {
		name, file, text, want string
	}{
		{"no front matter", "proposals/0002-x.md", "## Motivation\n", "does not start with front matter"},
		{"no closing line", "proposals/0002-x.md", "---\nlrp: 2\n", "no closing --- line"},
		{"an unknown key", "proposals/0002-x.md", strings.Replace(proposalFile("2", "draft", "feature", "", ""), "since:", "version:", 1), "unknown front matter key version"},
		{"a missing title", "proposals/0002-x.md", strings.Replace(proposalFile("2", "draft", "feature", "", ""), "title: Two", "title:", 1), "front matter has no title"},
		{"a name that does not match", "proposals/0003-x.md", proposalFile("2", "draft", "feature", "", ""), "its name must start with 0002-"},
		{"a guide named for another version", "migrations/0.2.0.md", guideFile("0.3.0", "0.1.0", "1"), "it must be named 0.3.0.md"},
		{"a guide with no from", "migrations/0.2.0.md", guideFile("0.2.0", "", "1"), "front matter has no from"},
	} {
		files := valid()
		files[tt.file] = file(tt.text)
		_, err := Load(files)
		if err == nil || !strings.Contains(err.Error(), tt.file+": ") || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func valid() fstest.MapFS {
	return fstest.MapFS{
		"proposals/0000-process.md": file(proposalFile("0", "accepted", "clarification", "", "")),
		"proposals/0001-one.md":     file(proposalFile("1", "accepted", "breaking", "", "1.0.0")),
		"migrations/1.0.0.md":       file(guideFile("1.0.0", "0.1.0", "1")),
		"migrations/README.md":      file("# Migration guides\n"),
	}
}

func load(t *testing.T, files fs.FS) Set {
	t.Helper()
	s, err := Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

func proposalFile(n, status, typ, since, migration string) string {
	return "---\nlrp: " + n + "\ntitle: Two\nauthor: A. Writer\nstatus: " + status + "\ntype: " + typ +
		"\nsince: " + since + "\nsupersedes:\nmigration: " + migration + "\n---\n\n## Motivation\n\nBecause.\n"
}

func superseding(proposal, numbers string) string {
	return strings.Replace(proposal, "supersedes:\n", "supersedes: "+numbers+"\n", 1)
}

func guideFile(to, from, lrps string) string {
	return guideWithSteps(to, from, lrps, "1. `do-it` (automatic): do it.\n")
}

func guideWithSteps(to, from, lrps, steps string) string {
	return "---\nto: " + to + "\nfrom: " + from + "\nlrp: " + lrps + "\n---\n\nWhat changed.\n\n## Steps\n\n" + steps + "\n## After\n\nMore.\n"
}
