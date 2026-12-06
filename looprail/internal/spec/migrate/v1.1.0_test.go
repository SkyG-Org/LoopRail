package migrate

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const jevFile = `[metadata]
spec_version = "1.0.0"
name = "triage"

[[decision-models.triage.llm]]
provider = "jev"

[[decision-models.triage.llm]]
provider = "jev"
model = "jev-1.13.0"

[limits.decision-model.jev]
max_parallel = 4

[[step.d]]
kind = "decision-model"
description = "Decides."
decision-model = { name = "triage" }
state = "s"

[step.d.questions.ok]
type = "yes-no"
`

// A 1.0.0 file that names jev moves to the current spec with typesafe, its limit key
// and the model it ran, and loads.
func TestMigrateJevToTypesafe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "triage.toml")
	writeFile(t, path, jevFile)
	r, err := Plan(path, Options{To: spec.Version, Base: dir})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Files[0]
	if f.Status != Rewrite || f.Error != "" || len(f.Loads) != 0 || len(f.ByHand) != 0 || !slices.Equal(f.Hops, []string{"1.1.0"}) {
		t.Fatalf("%+v", f)
	}
	for _, want := range []string{
		"spec_version = \"" + spec.Version + "\"",
		"[[decision-models.triage.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-latest\"\n",
		"[[decision-models.triage.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.13.0\"\n",
		"[limits.decision-model.typesafe]\nmax_parallel = 4\n",
	} {
		if !strings.Contains(f.After, want) {
			t.Errorf("no %q in\n%s", want, f.After)
		}
	}
	if strings.Contains(f.After, "jev\"") {
		t.Errorf("jev is left in\n%s", f.After)
	}
	var fixes []string
	for _, c := range f.Changes {
		fixes = append(fixes, c.Fix)
	}
	if want := []string{"spec-version", "decision-model-default", "jev-to-typesafe", "jev-to-typesafe", "jev-limit"}; !slices.Equal(fixes, want) {
		t.Errorf("fixes %v, want %v", fixes, want)
	}
}

// Moving a 1.0.0 file to 1.1.0 is offered only when the move makes it load.
func TestMendsAFileOfTheSameMajor(t *testing.T) {
	dir := t.TempDir()
	for text, mends := range map[string]bool{
		jevFile: true,
		strings.Replace(jevFile, "name = \"triage\"\n", "name = \"triage\"\nnope = 1\n", 1): false,
	} {
		path := filepath.Join(dir, "f.toml")
		writeFile(t, path, text)
		r, err := Plan(path, Options{To: spec.Version, Base: dir})
		if err != nil {
			t.Fatal(err)
		}
		if r.OlderMajor() || r.Mends() != mends {
			t.Errorf("older major %v, mends %v, want %v:\n%s", r.OlderMajor(), r.Mends(), mends, text)
		}
	}
}

// A 1.0.0 file with both a jev and a typesafe limit keeps both, and the
// migrator leaves the jev one for the author.
func TestMigrateJevLimitBoth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "triage.toml")
	writeFile(t, path, jevFile+"\n[limits.decision-model.typesafe]\nmax_parallel = 2\n")
	r, err := Plan(path, Options{To: spec.Version, Base: dir})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Files[0]
	if len(f.ByHand) != 1 || f.ByHand[0].Fix != "jev-limit-both" || f.ByHand[0].Key != "limits.decision-model.jev" || !strings.Contains(f.ByHand[0].Note, "keep the cap you want") {
		t.Fatalf("by hand %+v", f.ByHand)
	}
	if !strings.Contains(f.After, "[limits.decision-model.jev]\nmax_parallel = 4\n") || !strings.Contains(f.After, "[limits.decision-model.typesafe]\nmax_parallel = 2\n") {
		t.Errorf("a limit is lost in\n%s", f.After)
	}
	if r.Mends() {
		t.Error("the move is offered as mending the file")
	}
}
