package install

import (
	"strings"
	"testing"
)

// TombiTOML adds the entry and keeps every other key and comment; run on
// its own output it changes nothing.
func TestTombiTOML(t *testing.T) {
	t.Parallel()
	url, glob := tomlString(SchemaURL), tomlString(TombiGlob)
	old := strings.Replace(SchemaURL, "LoopRail/looprail-", "LoopRail/looprail-9", 1)
	for _, c := range []struct{ name, old, want string }{
		{"none", "", tombiNew},
		{"no entry",
			"# mine\n[files]\nexclude = [\"x\"]  # keep\n",
			"# mine\n[files]\nexclude = [\"x\"]  # keep\n\n" + tombiEntry},
		{"another schema",
			"[[schemas]]\npath = \"a.json\"\ninclude = [\"a/*.toml\"]",
			"[[schemas]]\npath = \"a.json\"\ninclude = [\"a/*.toml\"]\n\n" + tombiEntry},
		{"no glob, multi-line",
			"[[schemas]]\n# about it\npath = " + url + "\ninclude = [\n  \"a/*.toml\",  # mine\n]\n",
			"[[schemas]]\n# about it\npath = " + url + "\ninclude = [\n  " + glob + ",\n  \"a/*.toml\",  # mine\n]\n"},
		{"no glob, one line",
			"[[schemas]]\npath = " + url + "\ninclude = [\"a/*.toml\"]\n",
			"[[schemas]]\npath = " + url + "\ninclude = [" + glob + ", \"a/*.toml\"]\n"},
		{"empty include",
			"[[schemas]]\npath = " + url + "\ninclude = []\n",
			"[[schemas]]\npath = " + url + "\ninclude = [" + glob + "]\n"},
		{"no include",
			"[[schemas]]\npath = " + url + "\n",
			"[[schemas]]\npath = " + url + "\ninclude = [\n  " + glob + ",\n]\n"},
		{"older major",
			"[[schemas]]\npath = \"a.json\"\n\n[[schemas]]\npath = \"" + old + "\"  # ours\ninclude = [\n  " + glob + ",\n]\n",
			"[[schemas]]\npath = \"a.json\"\n\n[[schemas]]\npath = " + url + "  # ours\ninclude = [\n  " + glob + ",\n]\n"},
		{"CRLF",
			"[files]\r\nexclude = []\r\n",
			strings.ReplaceAll("[files]\nexclude = []\n\n"+tombiEntry, "\n", "\r\n")},
	} {
		got, err := TombiTOML([]byte(c.old))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", c.name, err, got, c.want)
			continue
		}
		again, err := TombiTOML(got)
		if err != nil || string(again) != string(got) {
			t.Errorf("%s, again: %v\n%s", c.name, err, again)
		}
		part, found, err := tombiPart(got)
		if err != nil || !found || checksumOf(part) != checksumOf(tombiWant()) {
			t.Errorf("%s: part %v %v %v", c.name, part, found, err)
		}
	}
}

// A tombi.toml whose schemas TombiTOML cannot edit as text, or cannot read,
// is an error that says what to add by hand.
func TestTombiTOMLRefuses(t *testing.T) {
	t.Parallel()
	for _, old := range []string{
		"schemas = [{ path = " + tomlString(SchemaURL) + ", include = [] }]\n",
		"schemas = [{ path = \"a.json\" }]\n",
		"[[schemas]\n",
	} {
		if got, err := TombiTOML([]byte(old)); err == nil {
			t.Errorf("%q: no error:\n%s", old, got)
		}
	}
}
