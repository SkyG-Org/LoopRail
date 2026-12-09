package specdoc

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

const (
	proposalsName = "proposals"
	// proposalPrefix starts the name of each proposal's own page.
	proposalPrefix = proposalsName + "/"
	changelogName  = "changelog"
	lrpSource      = "looprail/lrp/"
)

func proposalTitle(p lrp.Proposal) string { return lrp.ID(p.Number) + ": " + p.Title }

func migrationTitle(version string) string { return "Migrating to " + version }

func proposalLink(byNumber map[int]lrp.Proposal, n int) string {
	p, ok := byNumber[n]
	if !ok {
		return lrp.ID(n)
	}
	return fmt.Sprintf("[%s](#%s)", lrp.ID(n), slug(proposalTitle(p)))
}

func migrationLink(version string) string {
	return fmt.Sprintf("[%s](#%s)", migrationTitle(version), slug(migrationTitle(version)))
}

// embeddedRecords is the record pages of the LRPs built into the binary.
// A set that fails to load has none here; Pages reports why. It is built
// once and shared, so callers must not change it.
var embeddedRecords = sync.OnceValue(func() []pageDef {
	s, err := lrp.Embedded()
	if err != nil {
		return nil
	}
	return recordDefs(s)
})

// recordDefs is the pages of the proposals, their migration guides and
// the changelog, in the order of the index.
func recordDefs(s lrp.Set) []pageDef {
	byNumber := map[int]lrp.Proposal{}
	for _, p := range s.Proposals() {
		byNumber[p.Number] = p
	}
	out := []pageDef{{Page: Page{
		Name: proposalsName, Path: "proposals/README.md", Title: "Proposals",
		Summary: "Every proposal to change the format, an LRP, with its status, and the migration guides of the breaking versions.",
	}, body: proposalIndex(s, byNumber)}}
	for _, p := range s.Proposals() {
		name := fmt.Sprintf(proposalPrefix+"%04d", p.Number)
		out = append(out, pageDef{
			Page: Page{Name: name, Path: name + ".md", Title: proposalTitle(p), Summary: proposalSummary(p)},
			body: proposalPage(p, byNumber),
		})
	}
	for _, m := range s.Migrations() {
		name := "migrations/" + m.To
		out = append(out, pageDef{
			Page: Page{Name: name, Path: name + ".md", Title: migrationTitle(m.To), Summary: migrationSummary(m)},
			body: migrationPage(m, byNumber),
		})
	}
	return append(out, pageDef{Page: Page{
		Name: changelogName, Path: "CHANGELOG.md", Title: "Changelog",
		Summary: "The LRPs each version of the spec implemented, the newest first.",
	}, body: changelog(s.Changelog(), byNumber)})
}

func migrationSummary(m lrp.Migration) string {
	return "How to move a file from " + m.From + " to " + m.To + ", each step marked automatic or by hand."
}

func proposalSummary(p lrp.Proposal) string {
	s := fmt.Sprintf("%s %s %s proposal", anOrA(string(p.Status)), p.Status, p.Type)
	if p.Since != "" {
		s += ", since " + p.Since
	}
	return s + "."
}

func anOrA(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "An"
	}
	return "A"
}

func proposalIndex(s lrp.Set, byNumber map[int]lrp.Proposal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Every change to the format is a proposal, an LRP, numbered from 0000 up. %s sets out how one is written, accepted and implemented. Each breaking version has a migration guide, and the [changelog](#%s) lists the LRPs each version implemented. `looprail spec <page>` prints each of them.\n\n", proposalLink(byNumber, 0), slug("Changelog"))
	b.WriteString("| LRP | Title | Status | Type | Since | `page` |\n|---|---|---|---|---|---|\n")
	for _, p := range s.Proposals() {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | `proposals/%04d` |\n", proposalLink(byNumber, p.Number), cell(p.Title), p.Status, p.Type, p.Since, p.Number)
	}
	b.WriteString("\n## Migration guides\n\nA file moves to a new major version by the guide of each breaking version between its own and the one it moves to. A guide marks each step automatic, which a migrator makes, or by hand, which the author makes.\n\n")
	if len(s.Migrations()) == 0 {
		b.WriteString("No version has a guide yet.\n")
		return b.String()
	}
	b.WriteString("| Guide | From | To | LRPs | `page` |\n|---|---|---|---|---|\n")
	for _, m := range s.Migrations() {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | `migrations/%s` |\n", migrationLink(m.To), m.From, m.To, proposalLinks(byNumber, m.LRPs), m.To)
	}
	return b.String()
}

func proposalLinks(byNumber map[int]lrp.Proposal, ns []int) string {
	var out []string
	for _, n := range ns {
		out = append(out, proposalLink(byNumber, n))
	}
	return strings.Join(out, ", ")
}

func proposalPage(p lrp.Proposal, byNumber map[int]lrp.Proposal) string {
	var b strings.Builder
	b.WriteString("| Field | Value |\n|---|---|\n")
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "| %s | %s |\n", k, v)
		}
	}
	row("LRP", fmt.Sprintf("%04d", p.Number))
	row("Author", cell(p.Author))
	row("Status", string(p.Status))
	row("Type", string(p.Type))
	row("Since", p.Since)
	row("Supersedes", proposalLinks(byNumber, p.Supersedes))
	if p.Migration != "" {
		row("Migration", migrationLink(p.Migration))
	}
	row("Source", "`"+lrpSource+p.File+"`")
	b.WriteString("\n" + suffixHeadings(p.Body, "("+lrp.ID(p.Number)+")"))
	return b.String()
}

func migrationPage(m lrp.Migration, byNumber map[int]lrp.Proposal) string {
	var b strings.Builder
	b.WriteString("| From | To | LRPs | Source |\n|---|---|---|---|\n")
	fmt.Fprintf(&b, "| %s | %s | %s | `%s` |\n\n", m.From, m.To, proposalLinks(byNumber, m.LRPs), lrpSource+m.File)
	b.WriteString(suffixHeadings(m.Body, "(to "+m.To+")"))
	return b.String()
}

func changelog(releases []lrp.Release, byNumber map[int]lrp.Proposal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The LRPs each version of the spec implemented, the newest version first. [Proposals](#%s) lists every LRP, whatever its status.\n", slug("Proposals"))
	if len(releases) == 0 {
		b.WriteString("\nNo LRP is implemented yet.\n")
	}
	for _, r := range releases {
		fmt.Fprintf(&b, "\n## Version %s\n\n", r.Version)
		for _, p := range r.Proposals {
			fmt.Fprintf(&b, "- [%s](#%s), %s", proposalTitle(p), slug(proposalTitle(p)), p.Type)
			if p.Migration != "" {
				b.WriteString(", with the guide " + migrationLink(p.Migration))
			}
			b.WriteString(".\n")
		}
	}
	return b.String()
}

var bodyHeadingRe = regexp.MustCompile(`(?m)^(#+ .+?)[ \t]*$`)

// suffixHeadings adds suffix to each heading of a proposal's or a guide's
// body, so that a heading every proposal has, such as Motivation, has an
// anchor no other page has.
func suffixHeadings(md, suffix string) string {
	parts := strings.Split(md, "```")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = bodyHeadingRe.ReplaceAllString(parts[i], "$1 "+suffix)
	}
	return strings.Join(parts, "```")
}
