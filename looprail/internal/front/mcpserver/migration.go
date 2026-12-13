package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

type migrationIn struct {
	File string `json:"file,omitempty" jsonschema:"a looprail file, absolute or relative to the project folder: returns every guide from the spec_version it declares to the spec this looprail reads"`
	From string `json:"from,omitempty" jsonschema:"without file, the spec version to move from, such as 0.1.0"`
	To   string `json:"to,omitempty" jsonschema:"with from, the spec version to move to; the one this looprail reads when left out"`
}

func (h *handlers) migration(_ context.Context, _ *mcp.CallToolRequest, in migrationIn) (*mcp.CallToolResult, any, error) {
	var s string
	var err error
	switch {
	case in.File != "" && (in.From != "" || in.To != ""):
		err = errors.New("get_looprail_migration takes file, or from and to, not both")
	case in.File != "":
		s, err = h.fileMigration(in.File)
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
	return textResult(s), nil, nil
}

// declaredVersion is the spec_version a looprail file declares. It reads
// only that key, so it works on a file that does not load.
func declaredVersion(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var head struct {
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
	case head.Metadata == nil:
		return "", fmt.Errorf("%s has no [metadata], so it declares no spec; it needs no guide, only a [metadata] table with spec_version = %q, name and description", path, spec.Version)
	case strings.TrimSpace(head.Metadata.SpecVersion) == "":
		return "", fmt.Errorf("%s has [metadata] but no spec_version; it needs no guide, only spec_version = %q in [metadata]", path, spec.Version)
	}
	return head.Metadata.SpecVersion, nil
}

func (h *handlers) fileMigration(file string) (string, error) {
	from, err := declaredVersion(h.abs(file))
	if err != nil {
		return "", err
	}
	guides, err := guidesBetween(from, spec.Version)
	if err != nil {
		return "", err
	}
	validate := "validate_looprail " + call(map[string]any{"file": file})
	var b strings.Builder
	fmt.Fprintf(&b, "# Migrating %s from %s to %s\n\n", file, from, spec.Version)
	switch {
	case newer(from, spec.Version):
		fmt.Fprintf(&b, "%s is spec %s, newer than the spec %s this looprail reads. No guide goes back.\n\n## Next\nTell the user to upgrade looprail; then call %s.\n", file, from, spec.Version, validate)
	case len(guides) == 0:
		fmt.Fprintf(&b, "%s is spec %s, which this looprail reads, so it needs no guide.\n\n## Next\nCall %s to see whether anything else is wrong.\n", file, from, validate)
	default:
		res, err := h.plan(file)
		if err != nil {
			return "", err
		}
		h.writePlan(&b, res)
		b.WriteString("\n## Guides\n\n")
		writeGuides(&b, guides)
		b.WriteString("\n## Next\n")
		if slices.ContainsFunc(res.Files, func(f migrate.File) bool { return len(f.Changes) > 0 }) {
			fmt.Fprintf(&b, "Call migrate_looprail %s for the diff of the automatic steps, and once the user agrees, call it with write true. Then change", call(map[string]any{"file": file}))
		} else {
			fmt.Fprintf(&b, "Change %s and", file)
		}
		fmt.Fprintf(&b, " what is left by hand as the guides say, in order, then call %s and fix what it names.\n", validate)
	}
	return b.String(), nil
}

func migrationPath(from, to string) (string, error) {
	if to == "" {
		to = spec.Version
	}
	guides, err := guidesBetween(from, to)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Migrating from %s to %s\n\n", from, to)
	switch {
	case newer(from, to):
		fmt.Fprintf(&b, "%s is newer than %s. No guide goes back.\n\n## Next\nCall get_looprail_migration with a from older than to.\n", from, to)
	case len(guides) == 0:
		fmt.Fprintf(&b, "No breaking version lies after %s up to %s, so there is no guide to apply.\n\n## Next\nSet spec_version = %q in each file's [metadata], then call validate_looprail on it.\n", from, to, to)
	default:
		writeGuides(&b, guides)
		fmt.Fprintf(&b, "\n## Next\nChange each file of spec %s as the guides say, in order, then call validate_looprail on it and fix what it names.\n", from)
	}
	return b.String(), nil
}

// guidesBetween is the guides a file at from needs, in order, to reach to,
// with the text of each guide's spec page.
func guidesBetween(from, to string) ([]lrinfo.Migration, error) {
	if _, err := spec.ParseVersion(from); err != nil {
		return nil, fmt.Errorf("from: %w", err)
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

// newer tells whether from is a version above to. It is false when either
// does not parse, since no migration is offered for a bad version.
func newer(from, to string) bool {
	f, errF := lrp.ParseVersion(from)
	t, errT := lrp.ParseVersion(to)
	return errF == nil && errT == nil && f.Compare(t) > 0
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
	fmt.Fprintf(&b, "# Migration guides\n\nThis looprail reads spec %s. Each breaking version of the spec has a guide that moves a file to it from the version before it. Each step of a guide is marked automatic, which migrate_looprail makes, or by hand, which the author makes.\n\n", spec.Version)
	if len(guides) == 0 {
		b.WriteString("No version has a guide yet.\n")
	} else {
		b.WriteString("| Guide | From | To | Resource |\n| --- | --- | --- | --- |\n")
		for _, g := range guides {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", lrinfo.MigrationPage(g.To), g.From, g.To, SpecPageURI(lrinfo.MigrationPage(g.To)))
		}
	}
	fmt.Fprintf(&b, "\nEvery proposal to change the format, an LRP, is a page of the spec too: get_looprail_file_spec %s lists them, and each is the resource %s/proposals/<NNNN>.\n", call(map[string]any{"page": "proposals"}), SpecURI)
	fmt.Fprintf(&b, "\n## Next\nCall get_looprail_migration %s for what a looprail file needs, the steps that are automatic for it and the guides, or with from (and to) for the guides between two versions.\n", call(map[string]any{"file": "<path>"}))
	return b.String(), nil
}

// migrationNext is the Next of validate_looprail for a file of another
// major, and empty for any other file. For a file of an older major it
// names migrate_looprail too.
func (h *handlers) migrationNext(file string, v catalog.Validation) string {
	if !slices.ContainsFunc(v.Errors, func(e catalog.LoadError) bool { return e.Rule == "spec-major" }) {
		return ""
	}
	args := call(map[string]any{"file": file})
	if from, err := declaredVersion(h.abs(file)); err == nil && newer(spec.Version, from) {
		return fmt.Sprintf("## Next\nCall get_looprail_migration %s for the automatic steps, the places left by hand and the guides that move the file to spec %s, and migrate_looprail %s for the diff of the automatic steps, which it writes only once the user agrees. Change what is left as the guides say, then call validate_looprail again.\n", args, spec.Version, args)
	}
	return fmt.Sprintf("## Next\nCall get_looprail_migration %s for the guides that move the file to spec %s, change it as they say, then call validate_looprail again.\n", args, spec.Version)
}
