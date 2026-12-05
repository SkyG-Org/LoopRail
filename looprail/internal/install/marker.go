package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// The ownership marker is a comment line that names the checksum of what
// install wrote: <!-- looprail-install: sha256:... --> in Markdown,
// // looprail-install: sha256:... in TypeScript and
// # looprail-install: sha256:... in TOML and YAML. A file that cannot hold
// a comment, JSON, is listed in the manifest instead.
const markerTag = "looprail-install: "

var markerLine = regexp.MustCompile(`^[ \t]*(?:<!--|//|#)[ \t]*looprail-install: (sha256:[0-9a-f]{64})[ \t]*(?:-->)?[ \t]*\r?$`)

// checksum is the sha256 of b, as a marker names it.
func checksum(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// checksumOf is the checksum of v as canonical JSON, with its object keys
// sorted, for an entry install merges into a config file.
func checksumOf(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return checksum(bytes.TrimSpace(buf.Bytes()))
}

// commentStyle is how a file whose name is name writes the marker, and
// false when it holds no comments.
func commentStyle(name string) (string, string, bool) {
	switch filepath.Ext(name) {
	case ".md":
		return "<!-- ", " -->", true
	case ".ts", ".js", ".mjs":
		return "// ", "", true
	case ".toml", ".yaml", ".yml":
		return "# ", "", true
	}
	return "", "", false
}

// markerText is the marker line for sum, in the comment of a file named
// name, without its line end.
func markerText(name, sum string) string {
	open, close, _ := commentStyle(name)
	return open + markerTag + sum + close
}

// readMarker is the checksum the first marker line of b names, and "" when
// b has none.
func readMarker(b []byte) string {
	for line := range strings.SplitSeq(string(b), "\n") {
		if m := markerLine.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

// stripMarker is b without its marker lines.
func stripMarker(b []byte) []byte {
	if !bytes.Contains(b, []byte(markerTag)) {
		return b
	}
	lines := strings.SplitAfter(string(b), "\n")
	var out strings.Builder
	for _, line := range lines {
		if markerLine.MatchString(strings.TrimSuffix(line, "\n")) {
			continue
		}
		out.WriteString(line)
	}
	return []byte(out.String())
}

// Stamped is what install writes for a file named name whose content is
// content: content with its marker, when the file holds comments.
func Stamped(name string, content []byte) []byte {
	if _, _, ok := commentStyle(name); !ok {
		return content
	}
	return stamp(name, content)
}

// stamp is content with the marker of its checksum: after the front matter
// of a Markdown file that opens with one, which must stay first, and as the
// first line otherwise.
func stamp(name string, content []byte) []byte {
	line := markerText(name, checksum(content)) + "\n"
	at := 0
	if filepath.Ext(name) == ".md" && bytes.HasPrefix(content, []byte("---\n")) {
		if end := bytes.Index(content[4:], []byte("\n---\n")); end >= 0 {
			at = 4 + end + len("\n---\n")
		}
	}
	out := make([]byte, 0, len(content)+len(line))
	out = append(out, content[:at]...)
	out = append(out, line...)
	return append(out, content[at:]...)
}
