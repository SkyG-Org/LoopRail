package render

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// voidTags never take a close tag. An SVG element closes itself with />.
var voidTags = []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}

// unbalanced walks markup and says where the first tag that does not
// match is, or "" when every open tag is closed in order. A script's or a
// style's text is skipped, as is a comment.
func unbalanced(markup string) string {
	var open []string
	at := 0
	for at < len(markup) {
		lt := strings.IndexByte(markup[at:], '<')
		if lt < 0 {
			break
		}
		at += lt
		if strings.HasPrefix(markup[at:], "<!--") {
			end := strings.Index(markup[at:], "-->")
			if end < 0 {
				return fmt.Sprintf("a comment at %d is not closed", at)
			}
			at += end + 3
			continue
		}
		end := tagEnd(markup, at)
		if end < 0 {
			return fmt.Sprintf("the tag at %d is not closed", at)
		}
		tag := markup[at+1 : end]
		start := at
		at = end + 1
		closing := strings.HasPrefix(tag, "/")
		name := strings.ToLower(strings.TrimLeft(tag, "/"))
		if i := strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == '/' }); i >= 0 {
			name = name[:i]
		}
		if name == "" || !unicode.IsLetter(rune(name[0])) {
			continue
		}
		switch {
		case closing:
			if len(open) == 0 || open[len(open)-1] != name {
				return fmt.Sprintf("</%s> at %d closes <%s>", name, start, strings.Join(open[max(0, len(open)-1):], ""))
			}
			open = open[:len(open)-1]
		case slices.Contains(voidTags, name), strings.HasSuffix(tag, "/"):
		case name == "script", name == "style":
			close := strings.Index(markup[at:], "</"+name+">")
			if close < 0 {
				return fmt.Sprintf("<%s> at %d is not closed", name, start)
			}
			at += close + len("</"+name+">")
		default:
			open = append(open, name)
		}
	}
	if len(open) > 0 {
		return "these tags are never closed: " + strings.Join(open, " ")
	}
	return ""
}

// tagEnd is the index of the > that ends the tag opening at at, past any
// quoted attribute value, or -1.
func tagEnd(markup string, at int) int {
	var quote byte
	for i := at + 1; i < len(markup); i++ {
		switch c := markup[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

func TestUnbalancedFindsAMismatch(t *testing.T) {
	for markup, ok := range map[string]bool{
		`<div><p>a<br>b</p><svg><path d="M0 0"/><use href="#x"></use></svg></div>`: true,
		`<div title="a > b"><script>if (a < b) x('</div>');</script></div>`:        true,
		`<div><p>a</div></p>`: false,
		`<div><span>a</span>`: false,
		`<ul><li>a</ul>`:      false,
	} {
		if got := unbalanced(markup); (got == "") != ok {
			t.Errorf("unbalanced(%q) = %q", markup, got)
		}
	}
}

// Every tag the folder, file and live pages open is closed, in order.
func TestPageIsBalanced(t *testing.T) {
	for name, page := range map[string]string{"folder": folderPage(t), "file": filePage(t), "live": livePage(t)} {
		b := body(page)
		b = b[:strings.LastIndex(b, "</html>")]
		if why := unbalanced(b); why != "" {
			t.Errorf("the %s page is not balanced: %s", name, why)
		}
	}
}

var (
	idLookup  = regexp.MustCompile(`getElementById\('([^']+)'\)|querySelector(?:All)?\('#([\w-]+)`)
	dataAttr  = regexp.MustCompile(`\sdata-([a-z][a-z-]*)[\s=>]`)
	scriptTag = regexp.MustCompile(`(?s)<script>.*?</script>|<style>.*?</style>`)
)

// dataForTheTests are the data- attributes only the Go tests read.
var dataForTheTests = map[string]string{
	"model": "names a decision model's row in Setup, as data-agent names an agent's",
}

// The page's hooks and its scripts agree: every id a script looks up is
// on the template, and every data- attribute the pages carry is read by a
// script, a style or a browser test's script.
func TestPageCarriesWhatTheScriptsReach(t *testing.T) {
	tmpl, err := assetFiles.ReadFile("assets/page.html.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var scripts, styles strings.Builder
	err = fs.WalkDir(assetFiles, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := assetFiles.ReadFile(p)
		switch path.Ext(p) {
		case ".js":
			scripts.Write(b)
		case ".css":
			styles.Write(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range idLookup.FindAllStringSubmatch(scripts.String(), -1) {
		id := m[1] + m[2]
		if !strings.Contains(string(tmpl), `id="`+id+`"`) {
			t.Errorf("a script looks up #%s, which the template does not have", id)
		}
	}
	read := scripts.String() + styles.String()
	for _, test := range pageTestScripts(t) {
		b, err := os.ReadFile(test)
		if err != nil {
			t.Fatal(err)
		}
		read += string(b)
	}
	seen := map[string]bool{}
	for _, page := range []string{folderPage(t), filePage(t), livePage(t), setupPage(t, nil)} {
		for _, m := range dataAttr.FindAllStringSubmatch(scriptTag.ReplaceAllString(body(page), ""), -1) {
			name := m[1]
			if seen[name] {
				continue
			}
			seen[name] = true
			if _, ok := dataForTheTests[name]; !ok && !readsData(read, name) {
				t.Errorf("the page carries data-%s, which no script or style reads", name)
			}
		}
	}
}

// readsData says whether code reads the data- attribute name: as
// dataset.<name> in camel case, in a selector, or by its name in quotes.
func readsData(code, name string) bool {
	camel := strings.Split(name, "-")
	for i := 1; i < len(camel); i++ {
		camel[i] = strings.ToUpper(camel[i][:1]) + camel[i][1:]
	}
	for _, form := range []string{"dataset." + strings.Join(camel, ""), "[data-" + name, "'data-" + name + "'"} {
		if strings.Contains(code, form) {
			return true
		}
	}
	return false
}
