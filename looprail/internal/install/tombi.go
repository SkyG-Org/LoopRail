package install

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// SchemaURL is the address of the file format's JSON Schema on the site's
// GitHub Pages, which install writes into a project's tombi.toml. The
// spec's major picks the file, as it picks the schema's $id.
var SchemaURL = fmt.Sprintf("https://skyg-org.github.io/LoopRail/looprail-%d.schema.json", spec.Current().Major)

// schemaURLs matches SchemaURL for any major, so install updates an entry
// an older build wrote rather than adding a second.
var schemaURLs = regexp.MustCompile(`^https://skyg-org\.github\.io/LoopRail/looprail-[0-9]+\.schema\.json$`)

const (
	// TombiFile is tombi's config, in the project folder.
	TombiFile = "tombi.toml"
	// TombiGlob is the files the [[schemas]] entry gives the schema: the
	// project's looprails.
	TombiGlob = ".agents/looprails/**/*.toml"
	// KindTombi is the [[schemas]] entry in tombi.toml.
	KindTombi = "tombi"
)

// Tombi is whether a project install writes the [[schemas]] entry into
// tombi.toml.
type Tombi string

const (
	// TombiKeep keeps the entry up to date when the project opted in to
	// it, and writes nothing otherwise.
	TombiKeep Tombi = ""
	// TombiYes writes the entry, and opts the project in.
	TombiYes Tombi = "yes"
	// TombiNo writes nothing, and opts the project out: the file is left
	// as it is, and the manifest forgets it.
	TombiNo Tombi = "no"
)

// tombiNew is the tombi.toml install writes where there is none.
var tombiNew = `toml-version = "v1.1.0"

[format.rules]
line-width = 80

` + tombiEntry

// tombiEntry is the [[schemas]] entry install adds.
var tombiEntry = "[[schemas]]\npath = " + tomlString(SchemaURL) + "\ninclude = [\n  " + tomlString(TombiGlob) + ",\n]\n"

// TombiPath is the project's tombi.toml.
func TombiPath(o Options) string { return filepath.Join(o.Dir, TombiFile) }

// TombiOptedIn says whether the project opted in to the entry: the
// manifest lists its tombi.toml, which install wrote for the project.
func TombiOptedIn(o Options) bool {
	if o.Global {
		return false
	}
	e, ok := readManifest(o.Home).Files[TombiPath(o)]
	return ok && e.Scope == o.Dir && e.Kind == KindTombi
}

// tombiItem is the [[schemas]] entry in the project's tombi.toml. The file
// holds no marker, so its tombi.toml stays as a person writes one: the
// manifest holds the checksum.
func tombiItem(o Options) *item {
	return &item{
		file:  File{Path: TombiPath(o), Kind: KindTombi, Harnesses: []string{}},
		merge: func(old []byte) ([]byte, error) { return TombiTOML(old) },
		sum: func(data []byte) (string, bool, error) {
			part, ok, err := tombiPart(data)
			if err != nil || !ok {
				return "", false, err
			}
			return checksumOf(part), true, nil
		},
		want: func([]byte) string { return checksumOf(tombiWant()) },
	}
}

// tombiWant is the part of the entry install owns: its path, and the glob
// among its include. Every other glob and key is the user's.
func tombiWant() map[string]any {
	return map[string]any{"path": SchemaURL, "include": []any{TombiGlob}}
}

// tombiPart is the entry in data as the part install owns, and false when
// data has no entry for the schema at any major.
func tombiPart(data []byte) (map[string]any, bool, error) {
	entry, _, found, err := tombiFind(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	if err != nil || !found {
		return nil, false, err
	}
	include := []any{}
	if slices.Contains(entry.Include, TombiGlob) {
		include = append(include, TombiGlob)
	}
	return map[string]any{"path": entry.Path, "include": include}, true, nil
}

// tombiSchema is a [[schemas]] entry, as much as install reads of it.
type tombiSchema struct {
	Path    string   `toml:"path"`
	Include []string `toml:"include"`
}

// tombiFind decodes data and finds the entry whose path is SchemaURL, or
// else one for an older major: it, its index among the schemas, and false
// when there is none.
func tombiFind(data []byte) (tombiSchema, int, bool, error) {
	var doc struct {
		Schemas []tombiSchema `toml:"schemas"`
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return tombiSchema{}, 0, false, fmt.Errorf("it is not valid TOML, or its schemas are not as tombi reads them: %w", err)
	}
	at := slices.IndexFunc(doc.Schemas, func(s tombiSchema) bool { return s.Path == SchemaURL })
	if at < 0 {
		for i, s := range doc.Schemas {
			if schemaURLs.MatchString(s.Path) {
				at = i
				break
			}
		}
	}
	if at < 0 {
		return tombiSchema{}, 0, false, nil
	}
	return doc.Schemas[at], at, true, nil
}

var (
	tombiSchemasHeader = regexp.MustCompile(`^\s*\[\[\s*schemas\s*\]\]\s*(#.*)?$`)
	tombiPathLine      = regexp.MustCompile(`^(\s*path\s*=\s*)("[^"]*"|'[^']*')(.*)$`)
	tombiIncludeLine   = regexp.MustCompile(`^(\s*include\s*=\s*\[)(.*)$`)
)

// TombiTOML adds the [[schemas]] entry for the looprail schema to a
// tombi.toml, or writes the file when there is none. The file is edited as
// text, so its other keys, comments and line ends stay: a missing entry is
// added at the end, an entry of an older major gets this one's path, and
// an entry without the glob gets it first in its include.
func TombiTOML(old []byte) ([]byte, error) {
	return keepLineEnding(old, Entry{}, func(b []byte, _ Entry) ([]byte, error) { return tombiTOML(b) })
}

func tombiTOML(old []byte) ([]byte, error) {
	if len(bytes.TrimSpace(old)) == 0 {
		return []byte(tombiNew), nil
	}
	entry, at, found, err := tombiFind(old)
	if err != nil {
		return nil, err
	}
	if found && entry.Path == SchemaURL && slices.Contains(entry.Include, TombiGlob) {
		return old, nil
	}
	var out string
	if !found {
		out = string(old)
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += "\n" + tombiEntry
	} else {
		out, err = tombiEdit(string(old), at, entry)
		if err != nil {
			return nil, err
		}
	}
	entry, _, found, err = tombiFind([]byte(out))
	if err != nil || !found || entry.Path != SchemaURL || !slices.Contains(entry.Include, TombiGlob) {
		return nil, tombiByHand()
	}
	return []byte(out), nil
}

// tombiEdit rewrites, as text, the at'th [[schemas]] table of old so its
// path is SchemaURL and its include holds TombiGlob.
func tombiEdit(old string, at int, entry tombiSchema) (string, error) {
	lines := strings.Split(old, "\n")
	start, n := -1, -1
	for i, l := range lines {
		if tombiSchemasHeader.MatchString(l) {
			n++
			if n == at {
				start = i
				break
			}
		}
	}
	if start < 0 {
		// The schemas are written some other way, such as an inline array.
		return "", tombiByHand()
	}
	end := start + 1
	for end < len(lines) && !tomlHeader.MatchString(lines[end]) {
		end++
	}
	pathAt, includeAt := -1, -1
	for i := start + 1; i < end; i++ {
		switch {
		case pathAt < 0 && tombiPathLine.MatchString(lines[i]):
			pathAt = i
		case includeAt < 0 && tombiIncludeLine.MatchString(lines[i]):
			includeAt = i
		}
	}
	if pathAt < 0 {
		return "", tombiByHand()
	}
	if entry.Path != SchemaURL {
		m := tombiPathLine.FindStringSubmatch(lines[pathAt])
		lines[pathAt] = m[1] + tomlString(SchemaURL) + m[3]
	}
	if !slices.Contains(entry.Include, TombiGlob) {
		glob := tomlString(TombiGlob)
		if includeAt < 0 {
			added := []string{"include = [", "  " + glob + ",", "]"}
			lines = slices.Insert(lines, pathAt+1, added...)
		} else {
			m := tombiIncludeLine.FindStringSubmatch(lines[includeAt])
			rest := strings.TrimSpace(m[2])
			switch {
			case rest == "" || strings.HasPrefix(rest, "#"):
				// A multi-line array: the glob goes on a line of its own,
				// with a comma, so whatever follows it stays valid.
				lines = slices.Insert(lines, includeAt+1, "  "+glob+",")
			case strings.HasPrefix(rest, "]"):
				lines[includeAt] = m[1] + glob + m[2]
			default:
				lines[includeAt] = m[1] + glob + ", " + strings.TrimLeft(m[2], " \t")
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

// tombiByHand is the error of a tombi.toml install cannot edit as text.
func tombiByHand() error {
	return fmt.Errorf("its [[schemas]] could not be updated as text: add a [[schemas]] table with path = %s and %s in its include by hand", tomlString(SchemaURL), tomlString(TombiGlob))
}
