package spec

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const metaStep = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"

// nextMinor and nextPatch are the spec versions just above the one this
// looprail reads.
var (
	nextMinor = SpecVersion{Major: Current().Major, Minor: Current().Minor + 1}.String()
	nextPatch = SpecVersion{Major: Current().Major, Minor: Current().Minor, Patch: Current().Patch + 1}.String()
)

func TestMetadataLoads(t *testing.T) {
	toml := "[metadata]\nspec_version = \"1.0.0\"\nname = \"hello\"\ndescription = \"Says hello.\"\n" + metaStep
	json := `{"metadata": {"spec_version": "1.0.0", "name": "hello", "description": "Says hello."}, "step": {"a": {"kind": "shell", "description": "Runs a.", "run": ["true"]}}}`
	for form, load := range map[string]func() (*File, error){
		"toml": func() (*File, error) { return parse(t, toml) },
		"json": func() (*File, error) { return Parse([]byte(json), Source{JSON: true}) },
	} {
		f, err := load()
		if err != nil {
			t.Errorf("%s: %v", form, err)
			continue
		}
		if f.Name != "hello" || f.Description != "Says hello." || f.SpecVersion != "1.0.0" {
			t.Errorf("%s: name %q, description %q, spec version %q", form, f.Name, f.Description, f.SpecVersion)
		}
	}
}

func TestMetadataRules(t *testing.T) {
	meta := func(lines ...string) string {
		return "[metadata]\n" + strings.Join(lines, "\n") + "\n"
	}
	const name = `name = "x"`
	for _, tt := range []struct {
		name, text, field, rule, msg string
	}{
		{"missing spec_version", meta(name) + metaStep, "metadata.spec_version", "spec-version-required", `is required; add spec_version = "` + Version + `"`},
		{"blank spec_version", meta(name, `spec_version = ""`) + metaStep, "metadata.spec_version", "spec-version-required", `is required; add spec_version = "` + Version + `"`},
		{"v prefix", meta(name, `spec_version = "v0.1"`) + metaStep, "metadata.spec_version", "spec-version-format", `"v0.1" is not MAJOR.MINOR.PATCH, such as "` + Version + `"`},
		{"two parts", meta(name, `spec_version = "1.0"`) + metaStep, "metadata.spec_version", "spec-version-format", `"1.0" is not MAJOR.MINOR.PATCH, such as "` + Version + `"`},
		{"pre-release", meta(name, `spec_version = "1.0.0-rc1"`) + metaStep, "metadata.spec_version", "spec-version-format", `"1.0.0-rc1" is not MAJOR.MINOR.PATCH`},
		{"newer minor", meta(name, `spec_version = "`+nextMinor+`"`) + metaStep, "metadata.spec_version", "spec-too-new", "this file needs spec " + nextMinor + "; this looprail supports up to " + Version + ", so upgrade looprail"},
		{"newer patch", meta(name, `spec_version = "`+nextPatch+`"`) + metaStep, "metadata.spec_version", "spec-too-new", "this file needs spec " + nextPatch + "; this looprail supports up to " + Version + ", so upgrade looprail"},
		{"newer major", meta(name, `spec_version = "2.0.0"`) + metaStep, "metadata.spec_version", "spec-major", "this file is spec 2.0.0; this looprail reads 1.x, so upgrade looprail"},
		{"older major", meta(name, `spec_version = "0.10.0"`) + metaStep, "metadata.spec_version", "spec-major", "this file is spec 0.10.0; this looprail reads 1.x. See migration 1.0.0 (get_looprail_migration)"},
		{"the first spec", meta(name, `spec_version = "0.1.0"`) + metaStep, "metadata.spec_version", "spec-major", "this file is spec 0.1.0; this looprail reads 1.x. See migration 1.0.0 (get_looprail_migration)"},
		{"too new hides the rest", meta(name, `spec_version = "`+nextMinor+`"`, `owner = "me"`), "metadata.spec_version", "spec-too-new", "this file needs spec " + nextMinor},
		{"missing name", meta(`spec_version = "1.0.0"`) + metaStep, "metadata.name", "name-required", "is required"},
		{"blank name", meta(`spec_version = "1.0.0"`, `name = " "`) + metaStep, "metadata.name", "name-required", "is required"},
		{"unknown key", meta(`spec_version = "1.0.0"`, name, `owner = "me"`) + metaStep, "metadata.owner", "metadata-unknown-key", `"owner" is not a metadata key; use spec_version, name or description`},
		{"unknown table", meta(`spec_version = "1.0.0"`, name, "[metadata.owner]", `who = "me"`) + metaStep, "metadata.owner", "metadata-unknown-key", `"owner" is not a metadata key`},
		{"name at the top too", "name = \"x\"\n" + meta(`spec_version = "1.0.0"`, name) + metaStep, "name", "unknown-field", "unknown field"},
		{"name at the top and no metadata", "name = \"x\"\ndescription = \"d\"\n" + metaStep, "metadata", "metadata-required", "is required"},
		{"no metadata and no name", "description = \"d\"\n" + metaStep, "metadata", "metadata-required", "is required"},
		{"no metadata at all", metaStep, "metadata", "metadata-required", "is required"},
		{"no metadata and a type error", "name = \"x\"\n" + strings.Replace(metaStep, `run = ["true"]`, `run = "true"`, 1), "metadata", "metadata-required", "is required"},
		{"newer major and a type error", meta(name, `spec_version = "2.0.0"`, `owner = 1`) + strings.Replace(metaStep, `run = ["true"]`, `run = "true"`, 1), "metadata.spec_version", "spec-major", "this file is spec 2.0.0"},
		{"older major and a type error", meta(name, `spec_version = "0.10.0"`, `owner = 1`) + strings.Replace(metaStep, `run = ["true"]`, `run = "true"`, 1), "metadata.spec_version", "spec-major", "this file is spec 0.10.0; this looprail reads 1.x. See migration 1.0.0"},
		{"too new and a fraction", meta(name, `spec_version = "`+nextMinor+`"`) + metaStep + "max_loops = 2.5\n", "metadata.spec_version", "spec-too-new", "this file needs spec " + nextMinor},
		{"same major and a type error", meta(name, `spec_version = "1.0.0"`) + strings.Replace(metaStep, `run = ["true"]`, `run = "true"`, 1), "step.a.run", "toml-type", "is a string"},
		{"wrong value in metadata", meta(name, `spec_version = 1`) + metaStep, "metadata.spec_version", "toml-type", ""},
		{"syntax error and no metadata", "name = \n" + metaStep, "", "toml-syntax", ""},
	} {
		_, err := parse(t, tt.text)
		var errs Errors
		if !errors.As(err, &errs) || len(errs) != 1 {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		e := errs[0]
		if e.Field != tt.field || e.Rule != tt.rule || !strings.Contains(e.Msg, tt.msg) {
			t.Errorf("%s: %+v", tt.name, e)
		}
	}
}

func TestMetadataRulesJSON(t *testing.T) {
	const step = `"step": {"a": {"kind": "shell", "description": "Runs a.", "run": ["true"]}}`
	for _, tt := range []struct {
		name, text, field, rule string
	}{
		{"missing spec_version", `{"metadata": {"name": "x"}, ` + step + `}`, "metadata.spec_version", "spec-version-required"},
		{"empty metadata", `{"metadata": {}, ` + step + `}`, "metadata.spec_version", "spec-version-required"},
		{"bad format", `{"metadata": {"spec_version": "1.0", "name": "x"}, ` + step + `}`, "metadata.spec_version", "spec-version-format"},
		{"too new", `{"metadata": {"spec_version": "` + nextMinor + `", "name": "x"}, ` + step + `}`, "metadata.spec_version", "spec-too-new"},
		{"newer major", `{"metadata": {"spec_version": "2.0.0", "name": "x"}, ` + step + `}`, "metadata.spec_version", "spec-major"},
		{"older major", `{"metadata": {"spec_version": "0.10.0", "name": "x"}, ` + step + `}`, "metadata.spec_version", "spec-major"},
		{"name at the top", `{"name": "x", ` + step + `}`, "metadata", "metadata-required"},
		{"no metadata", `{` + step + `}`, "metadata", "metadata-required"},
		{"unknown key", `{"metadata": {"spec_version": "1.0.0", "name": "x", "owner": "me"}, ` + step + `}`, "metadata.owner", "metadata-unknown-key"},
		{"no metadata and a type error", `{"step": {"a": {"kind": "shell", "description": "Runs a.", "run": "true"}}}`, "metadata", "metadata-required"},
		{"newer major and a type error", `{"metadata": {"spec_version": "2.0.0", "name": "x"}, "step": {"a": {"kind": "shell", "description": "Runs a.", "run": "true"}}}`, "metadata.spec_version", "spec-major"},
		{"same major and a type error", `{"metadata": {"spec_version": "1.0.0", "name": "x"}, "step": {"a": {"kind": "shell", "description": "Runs a.", "run": "true"}}}`, "step.a.run", "toml-type"},
	} {
		_, err := Parse([]byte(tt.text), Source{JSON: true})
		var errs Errors
		if !errors.As(err, &errs) {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if !hasError(errs, tt.field, tt.rule) {
			t.Errorf("%s: %v, want %s from %s", tt.name, errs, tt.field, tt.rule)
		}
	}
}

func TestConfigKeys(t *testing.T) {
	if !slices.Equal(configKeys, []string{"enable_nix", "tmpdirs"}) {
		t.Errorf("config keys %v; a field of Config needs a toml tag", configKeys)
	}
	if !slices.Equal(metadataKeys, []string{"spec_version", "name", "description"}) {
		t.Errorf("metadata keys %v", metadataKeys)
	}
}

func hasError(errs Errors, field, rule string) bool {
	for _, e := range errs {
		if e.Field == field && e.Rule == rule {
			return true
		}
	}
	return false
}

func TestNestedLooprailsCheckTheirOwnVersion(t *testing.T) {
	const parent = "[metadata]\nspec_version = \"1.0.0\"\nname = \"parent\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n"
	for _, tt := range []struct {
		name, child, version, want string
	}{
		{name: "child with no metadata", child: "name = \"child\"\n" + metaStep, want: "metadata: is required"},
		{name: "same version", child: "[metadata]\nspec_version = \"1.0.0\"\nname = \"child\"\n" + metaStep, version: "1.0.0"},
		{name: "an older major than its caller", child: "[metadata]\nspec_version = \"0.10.0\"\nname = \"child\"\n" + metaStep, want: "metadata.spec_version: this file is spec 0.10.0; this looprail reads 1.x. See migration 1.0.0"},
		{name: "a newer major than its caller", child: "[metadata]\nspec_version = \"2.0.0\"\nname = \"child\"\n" + metaStep, want: "metadata.spec_version: this file is spec 2.0.0; this looprail reads 1.x, so upgrade looprail"},
		{name: "newest", child: "[metadata]\nspec_version = \"" + Version + "\"\nname = \"child\"\n" + metaStep, version: Version},
		{name: "too new", child: "[metadata]\nspec_version = \"" + nextMinor + "\"\nname = \"child\"\n" + metaStep, want: "metadata.spec_version: this file needs spec " + nextMinor},
		{name: "bad format", child: "[metadata]\nspec_version = \"1.0\"\nname = \"child\"\n" + metaStep, want: `metadata.spec_version: "1.0" is not MAJOR.MINOR.PATCH`},
	} {
		dir := writeFiles(t, map[string]string{"parent.toml": parent, "child.toml": tt.child})
		f, err := loadWithRuns(t, dir, "parent.toml")
		if tt.want == "" {
			if err != nil {
				t.Errorf("%s: %v", tt.name, err)
			} else if got := f.Step("c").Child.SpecVersion; got != tt.version {
				t.Errorf("%s: child spec version %q, want %q", tt.name, got, tt.version)
			}
			continue
		}
		var errs Errors
		if !errors.As(err, &errs) || len(errs) != 1 || errs[0].Rule != "looprail-invalid" || !strings.Contains(errs[0].Msg, tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
}
