package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

type migrateIn struct {
	File  string `json:"file" jsonschema:"the looprail file, absolute or relative to the project folder; every looprail it runs is migrated with it"`
	Write bool   `json:"write,omitempty" jsonschema:"true writes the files, each whole or not at all; left out, the answer is the diff and nothing changes. Ask the user before you set it"`
}

func (h *handlers) migrateFile(_ context.Context, _ *mcp.CallToolRequest, in migrateIn) (*mcp.CallToolResult, any, error) {
	if in.File == "" {
		return nil, nil, errors.New("migrate_looprail needs the looprail file")
	}
	res, err := h.plan(in.File)
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	if !in.Write {
		h.writeDryRun(&b, in.File, res)
		return textResult(b.String(), asJSON(planJSON(res))), nil, nil
	}
	werr := migrate.Write(res)
	h.writeWritten(&b, in.File, res)
	if werr != nil {
		return nil, nil, errors.New(b.String())
	}
	return textResult(b.String(), asJSON(planJSON(res))), nil, nil
}

// plan plans the file, relative to the project folder, and every looprail
// it runs. It changes nothing.
func (h *handlers) plan(file string) (*migrate.Result, error) {
	return migrate.Plan(h.abs(file), migrate.Options{Base: h.o.Dir})
}

// rewrites tells whether a plan rewrites any file.
func rewrites(res *migrate.Result) bool {
	return slices.ContainsFunc(res.Files, func(f migrate.File) bool { return f.Status == migrate.Rewrite })
}

// planJSON is res without each file's text before and after, which the
// diff already shows.
func planJSON(res *migrate.Result) migrate.Result {
	out := migrate.Result{To: res.To, Files: slices.Clone(res.Files)}
	for i := range out.Files {
		out.Files[i].Before, out.Files[i].After = "", ""
	}
	return out
}

// rel is path relative to the project folder when it is inside it.
func (h *handlers) rel(path string) string {
	if r, err := filepath.Rel(h.o.Dir, path); err == nil && filepath.IsLocal(r) {
		return r
	}
	return path
}

func (h *handlers) writeDryRun(b *strings.Builder, file string, res *migrate.Result) {
	fmt.Fprintf(b, "# Migrating %s to %s\n\nNothing was written.\n\n", file, res.Reaches())
	h.writePlan(b, res)
	if !rewrites(res) {
		fmt.Fprintf(b, "\n## Next\nNo file needs a migrator. Call validate_looprail %s to see whether anything else is wrong.\n", call(map[string]any{"file": file}))
		return
	}
	b.WriteString("\n## Diff\n")
	for _, f := range res.Files {
		if f.Diff == "" {
			continue
		}
		fmt.Fprintf(b, "\n```diff\n%s", strings.Replace(f.Diff, f.Path, h.rel(f.Path), 2))
		if !strings.HasSuffix(f.Diff, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("```\n")
	}
	fmt.Fprintf(b, "\n## Next\nShow the user the diff and the places left by hand, and ask whether to write it. Only once they agree, call migrate_looprail %s.\n", call(map[string]any{"file": file, "write": true}))
}

func (h *handlers) writeWritten(b *strings.Builder, file string, res *migrate.Result) {
	fmt.Fprintf(b, "# Migrated %s to %s\n\n", file, res.Reaches())
	rewrote := false
	for _, f := range res.Files {
		if f.Status != migrate.Rewrite {
			continue
		}
		rewrote = true
		name := h.rel(f.Path)
		switch {
		case f.WriteError != "":
			fmt.Fprintf(b, "- %s was not written, and is as it was: %s\n", name, f.WriteError)
		case !f.Written:
			fmt.Fprintf(b, "- %s needed no change.\n", name)
		case f.Backup != "":
			fmt.Fprintf(b, "- %s: %s, from %s to %s. Its copy as it was is %s.\n", name, count(len(f.Changes), "change"), f.From, f.Reaches(), h.rel(f.Backup))
		case f.Uncommitted:
			fmt.Fprintf(b, "- %s: %s, from %s to %s. git tracks it, and it had changes not yet committed, which are in it still.\n", name, count(len(f.Changes), "change"), f.From, f.Reaches())
		default:
			fmt.Fprintf(b, "- %s: %s, from %s to %s. git tracks it, so git can undo it.\n", name, count(len(f.Changes), "change"), f.From, f.Reaches())
		}
	}
	if !rewrote {
		b.WriteString("No file needed a migrator, and nothing was written.\n")
	}
	b.WriteString("\n")
	h.writePlan(b, res)
	validate := "validate_looprail " + call(map[string]any{"file": file})
	if hasByHand(res) {
		fmt.Fprintf(b, "\n## Next\nChange each place left by hand as its guide step says (get_looprail_migration %s gives the guides), then call %s and fix what it names.\n", call(map[string]any{"file": file}), validate)
		return
	}
	fmt.Fprintf(b, "\n## Next\nCall %s and fix what it names.\n", validate)
}

func hasByHand(res *migrate.Result) bool {
	return slices.ContainsFunc(res.Files, func(f migrate.File) bool { return len(f.ByHand) > 0 })
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// writePlan writes what a plan says: each file it reaches with its counts,
// the automatic steps it makes, each place it leaves by hand with its line
// and guide step, the guide steps no migrator makes, and what still fails
// to load once migrated. get_looprail_migration, migrate_looprail and
// start_looprail all write it, so they report the same.
func (h *handlers) writePlan(b *strings.Builder, res *migrate.Result) {
	steps := guideSteps()
	b.WriteString("## Plan\n\n| File | Spec | Status | Automatic | By hand |\n| --- | --- | --- | --- | --- |\n")
	for _, f := range res.Files {
		name := h.rel(f.Path)
		for _, r := range f.RunBy {
			name += fmt.Sprintf(" (run by step %s of %s)", r.Step, h.rel(r.File))
		}
		status := string(f.Status)
		switch f.Status {
		case migrate.Rewrite:
			status = "rewrite to " + f.Reaches()
		case migrate.Newer:
			status = "newer than " + res.To + "; upgrade looprail"
		case migrate.Failed:
			status = "failed: " + f.Error
		}
		fmt.Fprintf(b, "| %s | %s | %s | %d | %d |\n", name, cellOr(f.From), status, len(f.Changes), len(f.ByHand))
	}

	var auto, hand, loads []string
	for _, f := range res.Files {
		name := h.rel(f.Path)
		for _, c := range f.Changes {
			auto = append(auto, fmt.Sprintf("- %s line %d, %s: %s\n", name, c.Line, steps.name(f.Hops, c.Fix), c.Note))
		}
		for _, c := range f.ByHand {
			hand = append(hand, fmt.Sprintf("- %s line %d, %s: %s\n", name, c.Line, steps.name(f.Hops, c.Fix), c.Note))
		}
		for _, l := range f.Loads {
			loads = append(loads, fmt.Sprintf("- %s: %s\n", name, l))
		}
	}
	if len(auto) > 0 {
		b.WriteString("\n### Automatic, which migrate_looprail makes\n\n" + strings.Join(auto, ""))
	}
	if len(hand) > 0 {
		b.WriteString("\n### Left by hand\n\n" + strings.Join(hand, ""))
	}
	if missing := steps.unmade(res); len(missing) > 0 {
		b.WriteString("\n### Steps no migrator makes yet\n\nApply each by hand, as its guide says, wherever it applies.\n\n" + strings.Join(missing, ""))
	}
	if len(loads) > 0 {
		b.WriteString("\n### What still fails to load once migrated\n\n" + strings.Join(loads, ""))
	}
}

func cellOr(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// stepIndex is the steps of every guide, by the version it moves to.
type stepIndex map[string][]lrp.Step

func guideSteps() stepIndex {
	out := stepIndex{}
	guides, err := lrp.Migrations()
	if err != nil {
		return out
	}
	for _, g := range guides {
		out[g.To] = g.Steps
	}
	return out
}

// name is the guide step a fix id is, in the first of the hops whose guide
// has it, such as `spec-version` (step 1 of the 1.0.0 guide, automatic).
func (s stepIndex) name(hops []string, fix string) string {
	for _, to := range hops {
		for i, st := range s[to] {
			if st.ID == fix {
				return fmt.Sprintf("`%s` (step %d of the %s guide, %s)", fix, i+1, to, mark(st))
			}
		}
	}
	return "`" + fix + "`"
}

func mark(st lrp.Step) string {
	if st.Automatic {
		return "automatic"
	}
	return "by hand"
}

// unmade lists the steps of the guides a plan's files go through that no
// migrator has a fix for, so the plan can say nothing of where they apply.
func (s stepIndex) unmade(res *migrate.Result) []string {
	fixes := map[string]map[string]bool{}
	for _, m := range migrate.Migrators() {
		fixes[m.To] = map[string]bool{}
		for _, f := range m.Fixes {
			fixes[m.To][f.ID] = true
		}
	}
	var hops []string
	for _, f := range res.Files {
		for _, to := range f.Hops {
			if !slices.Contains(hops, to) {
				hops = append(hops, to)
			}
		}
	}
	var out []string
	for _, to := range hops {
		for i, st := range s[to] {
			if !fixes[to][st.ID] {
				out = append(out, fmt.Sprintf("- `%s` (step %d of the %s guide, marked %s): %s\n", st.ID, i+1, to, mark(st), st.Text))
			}
		}
	}
	return out
}

// olderMajor is the error start_looprail gives for a file that is, or runs,
// a file of an older spec major, or of an older minor that loads only once
// moved: each file with its counts, what is left by
// hand and the migrate_looprail call to make. It is nil for any other file,
// and for one it cannot plan, which the run reports itself.
func (h *handlers) olderMajor(file string) error {
	if file == "" {
		return nil
	}
	res, err := h.plan(file)
	if err != nil || !rewrites(res) {
		return nil
	}
	why := "a looprail file of an older spec major"
	if !res.OlderMajor() {
		if !h.migrationMends(file, res) {
			return nil
		}
		why = "a looprail file that loads only once it is moved to the spec this looprail reads"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s is, or runs, %s, and this looprail reads spec %s. No run started, and no file changed.\n\n", file, why, spec.Version)
	h.writePlan(&b, res)
	fmt.Fprintf(&b, "\n## Next\nTell the user, and call migrate_looprail %s for the diff that moves every file to spec %s. It changes nothing until they agree and you call it with write true; then start the looprail again.\n", call(map[string]any{"file": file}), res.Reaches())
	return errors.New(b.String())
}

// migrationMends tells whether a file of the current major that does not
// load would load once moved: every file the plan rewrites then loads.
func (h *handlers) migrationMends(file string, res *migrate.Result) bool {
	if _, errs := catalog.LoadAll(h.abs(file), h.o.Dir); errs == nil {
		return false
	}
	return res.Mends()
}
