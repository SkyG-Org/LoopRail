// Package lrp holds the looprail spec proposals (LRPs) and the migration
// guides of breaking versions, embedded so the binary can serve them: the
// LRPs in proposals/ and the guides in migrations/. It also holds the one
// spec-version parser and order: Version, ParseVersion, Version.Compare and
// CompareVersionStrings.
package lrp

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed proposals migrations
var embedded embed.FS

type Status string

const (
	Draft       Status = "draft"
	Accepted    Status = "accepted"
	Implemented Status = "implemented"
	Rejected    Status = "rejected"
	Superseded  Status = "superseded"
)

var Statuses = []Status{Draft, Accepted, Implemented, Rejected, Superseded}

type Type string

const (
	Feature       Type = "feature"
	Change        Type = "change"
	Breaking      Type = "breaking"
	Clarification Type = "clarification"
)

var Types = []Type{Feature, Change, Breaking, Clarification}

// Proposal is one LRP. Since is the spec version that implemented it, and
// Migration the version of the guide a breaking LRP needs.
type Proposal struct {
	Number     int
	Title      string
	Author     string
	Status     Status
	Type       Type
	Since      string
	Supersedes []int
	Migration  string
	File       string
	Body       string
}

// Migration is the guide to move a file from one spec version, From, to the
// next breaking one, To. Steps is its ## Steps section, in order.
type Migration struct {
	To    string
	From  string
	LRPs  []int
	File  string
	Body  string
	Steps []Step

	// stepErrs is what is wrong with the ## Steps section, which Check
	// reports.
	stepErrs []string
}

// Step is one step of a guide: its fix id, which the version's migrator
// names its fix by, whether a migrator makes it or the author does, and
// what it says to change.
type Step struct {
	ID        string
	Automatic bool
	Text      string
}

// The marks a step of a guide carries after its id.
const (
	markAutomatic = "automatic"
	markByHand    = "by hand"
)

// Release is a spec version and the LRPs it implemented.
type Release struct {
	Version   string
	Proposals []Proposal
}

// ID is how a proposal is named, as LRP-0001.
func ID(n int) string { return fmt.Sprintf("LRP-%04d", n) }

// Set is the proposals and guides of one folder, which holds proposals/
// and migrations/.
type Set struct {
	proposals  []Proposal
	migrations []Migration
}

var embeddedSet = sync.OnceValues(func() (Set, error) { return Load(embedded) })

// Embedded is the set built into the binary.
func Embedded() (Set, error) { return embeddedSet() }

// Proposals lists every proposal built into the binary, by number.
func Proposals() ([]Proposal, error) {
	s, err := embeddedSet()
	return s.Proposals(), err
}

// Migrations lists every guide built into the binary, by the version it
// goes to.
func Migrations() ([]Migration, error) {
	s, err := embeddedSet()
	return s.Migrations(), err
}

// MigrationsBetween is the guides a file at from needs, in order, to reach
// to.
func MigrationsBetween(from, to string) ([]Migration, error) {
	s, err := embeddedSet()
	if err != nil {
		return nil, err
	}
	return s.MigrationsBetween(from, to)
}

// Changelog is the implemented LRPs grouped by the version that
// implemented them, the newest version first.
func Changelog() ([]Release, error) {
	s, err := embeddedSet()
	return s.Changelog(), err
}

// Check fails on a proposal or a guide that breaks the rules of LRP-0000.
func Check() error {
	s, err := embeddedSet()
	if err != nil {
		return err
	}
	return s.Check()
}

func (s Set) Proposals() []Proposal { return slices.Clone(s.proposals) }

func (s Set) Migrations() []Migration { return slices.Clone(s.migrations) }

func (s Set) MigrationsBetween(from, to string) ([]Migration, error) {
	hi, err := ParseVersion(to)
	if err != nil {
		return nil, fmt.Errorf("lrp: to: %w", err)
	}
	lo, err := ParseVersion(from)
	if err != nil {
		return nil, fmt.Errorf("lrp: from: %w", err)
	}
	var out []Migration
	for _, m := range s.migrations {
		v, err := ParseVersion(m.To)
		if err != nil {
			return nil, fmt.Errorf("lrp: %s: %w", m.File, err)
		}
		if v.Compare(lo) > 0 && v.Compare(hi) <= 0 {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s Set) Changelog() []Release {
	var out []Release
	for _, p := range s.proposals {
		if p.Status != Implemented || p.Since == "" {
			continue
		}
		i := slices.IndexFunc(out, func(r Release) bool { return r.Version == p.Since })
		if i < 0 {
			out = append(out, Release{Version: p.Since})
			i = len(out) - 1
		}
		out[i].Proposals = append(out[i].Proposals, p)
	}
	slices.SortFunc(out, func(a, b Release) int { return CompareVersionStrings(b.Version, a.Version) })
	return out
}

func (s Set) Check() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf("lrp: "+format, args...)) }
	byNumber := map[int]Proposal{}
	for _, p := range s.proposals {
		if other, ok := byNumber[p.Number]; ok {
			fail("%s and %s are both %s", other.File, p.File, ID(p.Number))
		}
		byNumber[p.Number] = p
	}
	guides := map[string]Migration{}
	for _, m := range s.migrations {
		if other, ok := guides[m.To]; ok {
			fail("%s and %s are both the guide to %s", other.File, m.File, m.To)
		}
		guides[m.To] = m
	}
	for _, p := range s.proposals {
		name := ID(p.Number) + " (" + p.File + ")"
		if !slices.Contains(Statuses, p.Status) {
			fail("%s: unknown status %q; use one of %s", name, p.Status, joined(Statuses))
		}
		if !slices.Contains(Types, p.Type) {
			fail("%s: unknown type %q; use one of %s", name, p.Type, joined(Types))
		}
		if p.Status == Implemented && p.Since == "" {
			fail("%s is implemented but has no since; set since to the spec version that implemented it", name)
		}
		if p.Since != "" {
			if _, err := ParseVersion(p.Since); err != nil {
				fail("%s: since: %v", name, err)
			}
		}
		for _, n := range p.Supersedes {
			q, ok := byNumber[n]
			switch {
			case !ok:
				fail("%s supersedes %s, which does not exist", name, ID(n))
			case n == p.Number:
				fail("%s supersedes itself", name)
			case q.Status != Superseded:
				fail("%s supersedes %s, which is %s; set its status to superseded", name, ID(n), q.Status)
			}
		}
		if p.Status == Superseded && !supersededBy(s.proposals, p.Number) {
			fail("%s is superseded, but no LRP names it in supersedes", name)
		}
		if p.Type != Breaking {
			continue
		}
		switch g, ok := guides[p.Migration]; {
		case p.Migration == "":
			fail("%s is breaking but names no migration guide; set migration and add migrations/<version>.md", name)
		case !ok:
			fail("%s is breaking, and its migration guide migrations/%s.md does not exist", name, p.Migration)
		case !slices.Contains(g.LRPs, p.Number):
			fail("%s names migration guide %s, which does not list it; add %d to lrp in %s", name, p.Migration, p.Number, g.File)
		}
	}
	for _, m := range s.migrations {
		if _, err := ParseVersion(m.To); err != nil {
			fail("%s: to: %v", m.File, err)
		}
		if _, err := ParseVersion(m.From); err != nil {
			fail("%s: from: %v", m.File, err)
		}
		if len(m.LRPs) == 0 {
			fail("%s names no LRP; set lrp to the breaking proposals it covers", m.File)
		}
		if _, err := ParseVersion(m.From); err == nil && CompareVersionStrings(m.From, m.To) >= 0 {
			fail("%s: from %s is not below to %s", m.File, m.From, m.To)
		}
		for _, e := range m.stepErrs {
			fail("%s: %s", m.File, e)
		}
		ids := map[string]int{}
		for i, st := range m.Steps {
			if st.ID == "" {
				continue
			}
			if j, ok := ids[st.ID]; ok {
				fail("%s: steps %d and %d both have the fix id %s; give each step its own", m.File, j, i+1, st.ID)
				continue
			}
			ids[st.ID] = i + 1
		}
		for _, n := range m.LRPs {
			q, ok := byNumber[n]
			switch {
			case !ok:
				fail("%s names %s, which does not exist", m.File, ID(n))
			case q.Type != Breaking:
				fail("%s names %s, which is %s, not breaking", m.File, ID(n), q.Type)
			case q.Migration != m.To:
				fail("%s names %s, whose migration is %s, not %s", m.File, ID(n), q.Migration, m.To)
			}
		}
	}
	return errors.Join(errs...)
}

func supersededBy(ps []Proposal, n int) bool {
	return slices.ContainsFunc(ps, func(p Proposal) bool { return p.Number != n && slices.Contains(p.Supersedes, n) })
}

func joined[T ~string](items []T) string {
	var out []string
	for _, s := range items {
		out = append(out, string(s))
	}
	return strings.Join(out, ", ")
}

// Load reads the proposals and guides of fsys. It fails on a file it
// cannot read; Check fails on one that breaks the rules.
func Load(fsys fs.FS) (Set, error) {
	var s Set
	errP := eachFile(fsys, "proposals", func(file string, meta map[string]string, body string) error {
		p, err := proposal(file, meta, body)
		s.proposals = append(s.proposals, p)
		return err
	})
	errM := eachFile(fsys, "migrations", func(file string, meta map[string]string, body string) error {
		m, err := migration(file, meta, body)
		s.migrations = append(s.migrations, m)
		return err
	})
	slices.SortStableFunc(s.proposals, func(a, b Proposal) int { return cmp.Compare(a.Number, b.Number) })
	slices.SortStableFunc(s.migrations, func(a, b Migration) int { return CompareVersionStrings(a.To, b.To) })
	return s, errors.Join(errP, errM)
}

func eachFile(fsys fs.FS, dir string, f func(file string, meta map[string]string, body string) error) error {
	files, err := fs.Glob(fsys, dir+"/*.md")
	if err != nil {
		return err
	}
	var errs []error
	for _, file := range files {
		if path.Base(file) == "README.md" {
			continue
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return err
		}
		meta, body, err := frontMatter(string(data))
		if err == nil {
			err = f(file, meta, body)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("lrp: %s: %w", file, err))
		}
	}
	return errors.Join(errs...)
}

// frontMatter splits a file into the key: value lines between its two ---
// lines and the body after them.
func frontMatter(text string) (map[string]string, string, error) {
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, "", errors.New("does not start with front matter, a --- line")
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, "", errors.New("its front matter has no closing --- line")
	}
	meta := map[string]string{}
	for line := range strings.SplitSeq(head, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, "", fmt.Errorf("front matter line %q is not key: value", line)
		}
		key = strings.TrimSpace(key)
		if _, dup := meta[key]; dup {
			return nil, "", fmt.Errorf("front matter sets %s twice", key)
		}
		meta[key] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return meta, strings.TrimLeft(body, "\n"), nil
}

func fields(meta map[string]string, allowed ...string) error {
	for _, k := range slices.Sorted(maps.Keys(meta)) {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown front matter key %s; the keys are %s", k, strings.Join(allowed, ", "))
		}
	}
	return nil
}

var proposalKeys = []string{"lrp", "title", "author", "status", "type", "since", "supersedes", "migration"}

func proposal(file string, meta map[string]string, body string) (Proposal, error) {
	p := Proposal{
		Title:     meta["title"],
		Author:    meta["author"],
		Status:    Status(meta["status"]),
		Type:      Type(meta["type"]),
		Since:     meta["since"],
		Migration: meta["migration"],
		File:      file,
		Body:      body,
	}
	if err := fields(meta, proposalKeys...); err != nil {
		return p, err
	}
	for _, k := range []string{"lrp", "title", "author", "status", "type"} {
		if meta[k] == "" {
			return p, fmt.Errorf("front matter has no %s", k)
		}
	}
	n, err := number(meta["lrp"])
	if err != nil {
		return p, fmt.Errorf("lrp: %w", err)
	}
	p.Number = n
	if want := fmt.Sprintf("%04d-", n); !strings.HasPrefix(path.Base(file), want) {
		return p, fmt.Errorf("is %s, so its name must start with %s", ID(n), want)
	}
	if p.Supersedes, err = numbers(meta["supersedes"]); err != nil {
		return p, fmt.Errorf("supersedes: %w", err)
	}
	return p, nil
}

var migrationKeys = []string{"to", "from", "lrp"}

func migration(file string, meta map[string]string, body string) (Migration, error) {
	m := Migration{To: meta["to"], From: meta["from"], File: file, Body: body}
	if err := fields(meta, migrationKeys...); err != nil {
		return m, err
	}
	for _, k := range []string{"to", "from"} {
		if meta[k] == "" {
			return m, fmt.Errorf("front matter has no %s", k)
		}
	}
	if want := m.To + ".md"; path.Base(file) != want {
		return m, fmt.Errorf("goes to %s, so it must be named %s", m.To, want)
	}
	var err error
	if m.LRPs, err = numbers(meta["lrp"]); err != nil {
		return m, fmt.Errorf("lrp: %w", err)
	}
	m.Steps, m.stepErrs = steps(body)
	return m, nil
}

var (
	stepItemRe = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	stepIDRe   = regexp.MustCompile("^`([^`]*)`\\s*(.*)$")
	fixIDRe    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	stepMarkRe = regexp.MustCompile(`^\(([^)]*)\)(:?)\s*(.*)$`)
)

// steps reads the numbered list of a guide's ## Steps section, each item
// `<fix id>` (<mark>): <text>, with the indented lines under an item as
// more of its text. The paragraphs around the list are not steps. It
// keeps every item, and says what is wrong with each it cannot read.
func steps(body string) ([]Step, []string) {
	var out []Step
	var errs []string
	found, in, fence := false, false, false
	last := -1
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(line, "#") {
			in = strings.TrimSpace(line) == "## Steps"
			found = found || in
			last = -1
			continue
		}
		if !in {
			continue
		}
		item := stepItemRe.FindStringSubmatch(line)
		switch {
		case !fence && item != nil:
			st, err := step(len(out)+1, item[1])
			out = append(out, st)
			last = len(out) - 1
			if err != "" {
				errs = append(errs, err)
			}
		case last >= 0 && strings.TrimSpace(line) != "" && (line[0] == ' ' || line[0] == '\t'):
			out[last].Text += " " + strings.TrimSpace(line)
		case strings.TrimSpace(line) != "":
			last = -1
		}
	}
	switch {
	case !found:
		errs = append(errs, "has no ## Steps section; list the steps to move a file there")
	case len(out) == 0:
		errs = append(errs, "its ## Steps section lists no step; make each a numbered line")
	}
	return out, errs
}

// step reads the n-th item of ## Steps, and says what is wrong with it.
func step(n int, item string) (Step, string) {
	m := stepIDRe.FindStringSubmatch(item)
	if m == nil {
		return Step{Text: item}, fmt.Sprintf("step %d has no fix id; start it with one in backticks, such as `schema-from-type`", n)
	}
	st := Step{ID: m[1], Text: m[2]}
	if !fixIDRe.MatchString(st.ID) {
		return Step{Text: item}, fmt.Sprintf("step %d: %q is not a fix id; write lowercase words and digits joined by -, such as schema-from-type", n, m[1])
	}
	mark := stepMarkRe.FindStringSubmatch(m[2])
	if mark == nil {
		return st, fmt.Sprintf("step %d (%s) has no mark; follow its id with (%s) or (%s)", n, st.ID, markAutomatic, markByHand)
	}
	st.Text = strings.TrimSpace(mark[3])
	switch strings.TrimSpace(mark[1]) {
	case markAutomatic:
		st.Automatic = true
	case markByHand:
	default:
		return st, fmt.Sprintf("step %d (%s): unknown mark %q; use %s or %s", n, st.ID, mark[1], markAutomatic, markByHand)
	}
	if mark[2] == "" {
		return st, fmt.Sprintf("step %d (%s) has no colon after its mark; write (%s): then what to change", n, st.ID, strings.TrimSpace(mark[1]))
	}
	return st, ""
}

func number(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(s), "LRP-"))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%q is not an LRP number, such as 1 or 0001", s)
	}
	return n, nil
}

func numbers(s string) ([]int, error) {
	var out []int
	for part := range strings.SplitSeq(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		n, err := number(part)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// Version is a spec version, MAJOR.MINOR.PATCH.
type Version struct {
	Major, Minor, Patch int
}

// ParseVersion reads a strict MAJOR.MINOR.PATCH: three parts of digits
// only, with no leading zero, no leading v and no pre-release or build.
func ParseVersion(s string) (Version, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("%q is not MAJOR.MINOR.PATCH, such as 0.1.0", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p != strconv.Itoa(v) {
			return Version{}, fmt.Errorf("%q is not MAJOR.MINOR.PATCH, such as 0.1.0", s)
		}
		n[i] = v
	}
	return Version{Major: n[0], Minor: n[1], Patch: n[2]}, nil
}

// Compare returns -1, 0 or 1 as v is lower than, equal to or higher than w.
func (v Version) Compare(w Version) int {
	return cmp.Or(cmp.Compare(v.Major, w.Major), cmp.Compare(v.Minor, w.Minor), cmp.Compare(v.Patch, w.Patch))
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// SupportedBy tells whether a looprail that reads spec r loads a file of
// spec v: the same major, and no higher.
func (v Version) SupportedBy(r Version) bool {
	return v.Major == r.Major && v.Compare(r) <= 0
}

// CompareVersionStrings is the one order of versions as strings. A version
// that does not parse sorts after every one that does, and two that do not
// parse compare as strings, so sorting never fails.
func CompareVersionStrings(a, b string) int {
	va, errA := ParseVersion(a)
	vb, errB := ParseVersion(b)
	switch {
	case errA != nil && errB != nil:
		return strings.Compare(a, b)
	case errA != nil:
		return 1
	case errB != nil:
		return -1
	}
	return va.Compare(vb)
}
