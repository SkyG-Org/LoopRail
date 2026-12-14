package simple

import (
	"encoding/json"
	"html"
	"html/template"
	"regexp"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// prosed renders the prose of an agent, a step or a question as --web does:
// no raw HTML but as text, links only to the web, mail and the page itself,
// each in a new tab, no images, and a line break kept as one. Its headings
// sit under the page's own h2s.
var prosed = lrinfo.MD{Prefix: "q-", Demote: 2, Breaks: true, NewTab: true, ShowHTML: true}

// md renders the Markdown s as HTML. The page's template calls it on the
// prose it shows whole; template.HTML is safe here only because the text
// reaches it through prosed, which escapes or drops all raw HTML.
func md(s string) template.HTML {
	h, _ := prosed.HTML(s)
	return template.HTML(h)
}

// mdInline renders the Markdown s as inline HTML, with no paragraph or
// other block, for prose inside a line.
func mdInline(s string) template.HTML {
	return template.HTML(prosed.Inline(s))
}

// parser reads Markdown for plainLines, as prosed does.
var parser = goldmark.New(goldmark.WithExtensions(extension.Strikethrough, extension.Linkify, extension.Table, extension.TaskList)).Parser()

// angles turns the angle brackets of a plain line into angle quotes, so no
// line reads as a tag although the text wrote "\<b>" or "&lt;b&gt;".
var angles = strings.NewReplacer("<", "‹", ">", "›")

// plainLines is the text of the Markdown s, one line for each block that
// holds text: no heading marks, bullets, backticks, links' addresses,
// images or angle brackets. Raw HTML stays as the text the body shows, so
// "use <T> here" keeps its words, with angle quotes for its brackets. The
// lines inside a paragraph are joined with a space.
func plainLines(s string) []string {
	src := []byte(s)
	var lines []string
	var b strings.Builder
	end := func() {
		if t := strings.Join(strings.Fields(b.String()), " "); t != "" {
			lines = append(lines, angles.Replace(t))
		}
		b.Reset()
	}
	_ = ast.Walk(parser.Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.Text:
			if entering {
				v := n.Segment.Value(src)
				if !n.IsRaw() {
					v = []byte(html.UnescapeString(string(util.UnescapePunctuations(v))))
				}
				b.Write(v)
				if n.SoftLineBreak() || n.HardLineBreak() {
					b.WriteByte(' ')
				}
			}
		case *ast.String:
			if entering {
				b.Write(n.Value)
			}
		case *ast.AutoLink:
			if entering {
				b.Write(n.Label(src))
			}
		case *ast.RawHTML:
			if entering && rawShown(n, src) {
				b.Write(n.Segments.Value(src))
			}
			return ast.WalkSkipChildren, nil
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.HTMLBlock:
			if entering {
				end()
				for i := 0; i < n.Lines().Len(); i++ {
					seg := n.Lines().At(i)
					b.Write(seg.Value(src))
					end()
				}
				if n.HasClosure() {
					b.Write(n.ClosureLine.Value(src))
					end()
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			if entering {
				end()
				for i := 0; i < n.Lines().Len(); i++ {
					seg := n.Lines().At(i)
					b.Write(seg.Value(src))
					end()
				}
			}
			return ast.WalkSkipChildren, nil
		default:
			if n.Type() == ast.TypeBlock {
				end()
			}
		}
		return ast.WalkContinue, nil
	})
	end()
	return lines
}

// rawShown says whether the body shows the inline raw HTML n as text, as
// lrinfo.MD does: it drops a comment and the tags of an <a id> anchor.
func rawShown(n *ast.RawHTML, src []byte) bool {
	raw := string(n.Segments.Value(src))
	switch {
	case strings.HasPrefix(raw, "<!--"):
		return false
	case anchor.MatchString(raw) && rawOf(n.NextSibling(), src) == "</a>":
		return false
	case raw == "</a>" && anchor.MatchString(rawOf(n.PreviousSibling(), src)):
		return false
	}
	return true
}

// anchor is the opening tag of an <a id> anchor, as lrinfo.MD reads it.
var anchor = regexp.MustCompile(`^<a id="([^"]+)">$`)

// rawOf is the raw HTML of a node, or "" for a node of any other kind.
func rawOf(n ast.Node, src []byte) string {
	if raw, ok := n.(*ast.RawHTML); ok {
		return string(raw.Segments.Value(src))
	}
	return ""
}

// plain is the text of the Markdown s on one line, for a place that clips
// it or takes no HTML: a summary, a title, a tooltip or what the page
// announces.
func plain(s string) string {
	return strings.Join(plainLines(s), " ")
}

// firstPlain is the first line of text of the Markdown s.
func firstPlain(s string) string {
	if lines := plainLines(s); len(lines) > 0 {
		return lines[0]
	}
	return ""
}

// prose says whether a value reads as text to render, not as data, by
// --web's rule: a JSON value, or one word, such as an id or a path, is
// data.
func prose(s string) bool {
	t := strings.TrimSpace(s)
	return strings.IndexFunc(t, unicode.IsSpace) >= 0 && !json.Valid([]byte(t))
}
