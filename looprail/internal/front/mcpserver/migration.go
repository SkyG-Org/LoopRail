package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/lrp"
	"github.com/SkyG-Org/LoopRail/looprail/lrinfo"
)

const unversioned = "unversioned"

type migrationIn struct {
	File string `json:"file,omitempty" jsonschema:"a looprail file, absolute or relative to the project folder: returns every guide from the spec_version it declares, or from unversioned when it has no [metadata], to the spec this looprail reads"`
	From string `json:"from,omitempty" jsonschema:"without file, the spec version to move from, such as 0.1.0, or unversioned for a file with no [metadata]"`
	To   string `json:"to,omitempty" jsonschema:"with from, the spec version to move to; the one this looprail reads when left out"`
}

func (h *handlers) migration(_ context.Context, _ *mcp.CallToolRequest, in migrationIn) (*mcp.CallToolResult, any, error) {
	var s string
	var err error
	switch {
	case in.File != "" && (in.From != "" || in.To != ""):
		err = errors.New("get_looprail_migration takes file, or from and to, not both")
	case in.File != "":
		s, err = fileMigration(in.File, h.abs(in.File))
	case in.From != "":
		s, err = migrationPath(in.From, in.To)
	case in.To != "":
		err = errors.New("to needs from, the version to move from")
	default:
		s, err = migrationIndex()
	}
	if err != nil {
		return nil, nil, err
	}
	return text(s), nil, nil
}

// declaredVersion is the spec_version a looprail file declares, empty for
// an unversioned file: one with a top-level name and no [metadata]. It
// reads only those keys, so it works on a file that does not load.
func declaredVersion(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var head struct {
		Name     string `toml:"name" json:"name"`
		Metadata *struct {
			SpecVersion string `toml:"spec_version" json:"spec_version"`
		} `toml:"metadata" json:"metadata"`
	}
	if strings.EqualFold(filepath.Ext(path), ".json") {
		err = json.Unmarshal(data, &head)
	} else {
		_, err = toml.Decode(string(data), &head)
	}
	if err != nil {
		return "", fmt.Errorf("%s: cannot read its spec version: %w", path, err)
	}
	switch {
	case head.Metadata == nil && head.Name == "":
		return "", fmt.Errorf("%s has neither [metadata] nor a top-level name, so it is not a looprail file of any spec", path)
	case head.Metadata == nil:
		return "", nil
	case strings.TrimSpace(head.Metadata.SpecVersion) == "":
		return "", fmt.Errorf("%s has [metadata] but no spec_version; it needs no guide, only spec_version = %q in [metadata]", path, spec.Version)
	}
	return head.Metadata.SpecVersion, nil
}

func fileMigration(file, path string) (string, error) {
	from, err := declaredVersion(path)
	if err != nil {
		return "", err
	}
	guides, err := guidesBetween(from, spec.Version)
	if err != nil {
		return "", err
	}
	validate := "validate_looprail " + call(map[string]any{"file": file})
	var b strings.Builder
	fmt.Fprintf(&b, "# Migrating %s from %s to %s\n\n", file, versionText(from), spec.Version)
	switch {
	case newer(from, spec.Version):
		fmt.Fprintf(&b, "%s is spec %s, newer than the spec %s this looprail reads. No guide goes back.\n\n## Next\nTell the user to upgrade looprail; then call %s.\n", file, from, spec.Version, validate)
	case len(guides) == 0:
		fmt.Fprintf(&b, "%s is spec %s, which this looprail reads, so it needs no guide.\n\n## Next\nCall %s to see whether anything else is wrong.\n", file, from, validate)
	default:
		writeGuides(&b, guides)
		fmt.Fprintf(&b, "\n## Next\nChange %s as the guides say, in order, then call %s and fix what it names.\n", file, validate)
	}
	return b.String(), nil
}

func migrationPath(from, to string) (string, error) {
	if from == unversioned {
		from = ""
	}
	if to == "" {
		to = spec.Version
	}
	guides, err := guidesBetween(from, to)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Migrating from %s to %s\n\n", versionText(from), to)
	switch {
	case newer(from, to):
		fmt.Fprintf(&b, "%s is newer than %s. No guide goes back.\n\n## Next\nCall get_looprail_migration with a from older than to.\n", from, to)
	case len(guides) == 0:
		fmt.Fprintf(&b, "No breaking version lies after %s up to %s, so there is no guide to apply.\n\n## Next\nSet spec_version = %q in each file's [metadata], then call validate_looprail on it.\n", versionText(from), to, to)
	default:
		writeGuides(&b, guides)
		fmt.Fprintf(&b, "\n## Next\nChange each file of spec %s as the guides say, in order, then call validate_looprail on it and fix what it names.\n", versionText(from))
	}
	return b.String(), nil
}

// guidesBetween is the guides a file at from needs, in order, to reach to,
// with the text of each guide's spec page.
func guidesBetween(from, to string) ([]lrinfo.Migration, error) {
	if from != "" {
		if _, err := spec.ParseVersion(from); err != nil {
			return nil, fmt.Errorf("from: %w", err)
		}
	}
	if _, err := spec.ParseVersion(to); err != nil {
		return nil, fmt.Errorf("to: %w", err)
	}
	if newer(from, to) {
		return nil, nil
	}
	want, err := lrp.MigrationsBetween(from, to)
	if err != nil {
		return nil, err
	}
	all, err := lrinfo.Migrations()
	if err != nil {
		return nil, err
	}
	var out []lrinfo.Migration
	for _, w := range want {
		for _, m := range all {
			if m.To == w.To {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// newer tells whether from is a version above to. Unversioned is below
// every version.
func newer(from, to string) bool {
	if from == "" {
		return false
	}
	f, errF := spec.ParseVersion(from)
	t, errT := spec.ParseVersion(to)
	return errF == nil && errT == nil && f.Compare(t) > 0
}

func versionText(v string) string {
	if v == "" {
		return unversioned
	}
	return v
}

func writeGuides(b *strings.Builder, guides []lrinfo.Migration) {
	n := "1 guide"
	if len(guides) > 1 {
		n = fmt.Sprintf("%d guides", len(guides))
	}
	fmt.Fprintf(b, "%s, in order. Apply each in turn: each moves the file from the version before it to its own.\n", n)
	for _, g := range guides {
		b.WriteString("\n")
		b.Write(g.Text)
		if !strings.HasSuffix(string(g.Text), "\n") {
			b.WriteString("\n")
		}
	}
}

func migrationIndex() (string, error) {
	guides, err := lrinfo.Migrations()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Migration guides\n\nThis looprail reads spec %s. Each breaking version of the spec has a guide that moves a file to it by hand, from the version before it.\n\n", spec.Version)
	if len(guides) == 0 {
		b.WriteString("No version has a guide yet.\n")
	} else {
		b.WriteString("| Guide | From | To | Resource |\n| --- | --- | --- | --- |\n")
		for _, g := range guides {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", lrinfo.MigrationPage(g.To), versionText(g.From), g.To, SpecPageURI(lrinfo.MigrationPage(g.To)))
		}
	}
	fmt.Fprintf(&b, "\nEvery proposal to change the format, an LRP, is a page of the spec too: get_looprail_file_spec %s lists them, and each is the resource %s/proposals/<NNNN>.\n", call(map[string]any{"page": "proposals"}), SpecURI)
	fmt.Fprintf(&b, "\n## Next\nCall get_looprail_migration %s for the guides a looprail file needs, or with from (and to) for the guides between two versions.\n", call(map[string]any{"file": "<path>"}))
	return b.String(), nil
}

// migrationNext is the Next of validate_looprail for a file of another
// major, an unversioned one, or one that loads with no spec_version, and
// empty for any other file.
func migrationNext(file string, f *spec.File, v catalog.Validation) string {
	needs := f != nil && f.SpecVersion == ""
	for _, e := range v.Errors {
		needs = needs || e.Rule == "spec-major" || e.Rule == "spec-unversioned"
	}
	if !needs {
		return ""
	}
	return fmt.Sprintf("## Next\nCall get_looprail_migration %s for the guides that move the file to spec %s, change it as they say, then call validate_looprail again.\n", call(map[string]any{"file": file}), spec.Version)
}
