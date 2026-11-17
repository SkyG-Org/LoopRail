package specdoc

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	headingRe     = regexp.MustCompile(`(?m)^#+ (.+)$`)
	headingLineRe = regexp.MustCompile(`(?m)^(#+ )`)
	idRe          = regexp.MustCompile(`<a id="([^"]+)"></a>`)
	linkRe        = regexp.MustCompile(`\]\(([^)\s]+)\)`)
)

func slug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func outside(md string) string {
	var b strings.Builder
	for i, part := range strings.Split(md, "```") {
		if i%2 == 0 {
			b.WriteString(part)
		}
	}
	return b.String()
}

func anchorsOf(md string) []string {
	text := outside(md)
	var ids []string
	for _, h := range headingRe.FindAllStringSubmatch(text, -1) {
		ids = append(ids, slug(h[1]))
	}
	for _, a := range idRe.FindAllStringSubmatch(text, -1) {
		ids = append(ids, a[1])
	}
	return ids
}

// anchorPages maps every anchor to the page that holds it. An anchor must
// be unique across the pages, so a link can be written #anchor anywhere.
func anchorPages(pages []Page) (map[string]string, error) {
	where := map[string]string{}
	for _, p := range pages {
		for _, id := range anchorsOf(string(p.Text)) {
			if other, ok := where[id]; ok {
				if other == p.Path {
					return nil, fmt.Errorf("spec: two headings or anchors of %s have the id #%s", p.Path, id)
				}
				return nil, fmt.Errorf("spec: %s and %s both have the id #%s", other, p.Path, id)
			}
			where[id] = p.Path
		}
	}
	return where, nil
}

// eachLink rewrites every link of md outside its code blocks.
func eachLink(md string, f func(target string) string) string {
	var out strings.Builder
	for i, part := range strings.Split(md, "```") {
		if i > 0 {
			out.WriteString("```")
		}
		if i%2 == 1 {
			out.WriteString(part)
			continue
		}
		out.WriteString(linkRe.ReplaceAllStringFunc(part, func(l string) string {
			return "](" + f(linkRe.FindStringSubmatch(l)[1]) + ")"
		}))
	}
	return out.String()
}

// resolveLinks turns each link written #anchor into a link to the page
// that holds the anchor. A link to a page's title links to the page.
func resolveLinks(pages []Page) error {
	where, err := anchorPages(pages)
	if err != nil {
		return err
	}
	titles := map[string]string{}
	for _, p := range pages {
		titles[p.Path] = slug(p.Title)
	}
	for i, p := range pages {
		var failed error
		text := eachLink(string(p.Text), func(target string) string {
			frag, ok := strings.CutPrefix(target, "#")
			if !ok {
				return target
			}
			page, ok := where[frag]
			switch {
			case !ok:
				failed = cmp.Or(failed, fmt.Errorf("spec: the link #%s on %s goes to no heading", frag, p.Path))
				return target
			case page == p.Path:
				return target
			case titles[page] == frag:
				return relPath(p.Path, page)
			}
			return relPath(p.Path, page) + "#" + frag
		})
		if failed != nil {
			return failed
		}
		pages[i].Text = []byte(text)
	}
	return nil
}

func relPath(from, to string) string {
	dir := path.Dir(from)
	if dir == "." {
		return to
	}
	if rest, ok := strings.CutPrefix(to, dir+"/"); ok {
		return rest
	}
	return strings.Repeat("../", strings.Count(dir, "/")+1) + to
}

// outsideFiles are the files outside the spec's folder a page may link
// to, relative to the repo's root.
var outsideFiles = []string{"looprail/" + SchemaFile}

// checkLinks fails on a link to an anchor or a page the pages do not
// hold.
func checkLinks(pages []Page) error {
	anchors := map[string]map[string]bool{}
	for _, p := range pages {
		anchors[p.Path] = map[string]bool{}
		for _, id := range anchorsOf(string(p.Text)) {
			anchors[p.Path][id] = true
		}
	}
	for _, p := range pages {
		for _, l := range linkRe.FindAllStringSubmatch(outside(string(p.Text)), -1) {
			target := l[1]
			if external(target) {
				continue
			}
			file, frag, _ := strings.Cut(target, "#")
			page := p.Path
			if file != "" {
				page = path.Join(path.Dir(p.Path), file)
			}
			if frag == "" && slices.Contains(outsideFiles, path.Join(DirFromRoot, page)) {
				continue
			}
			have, ok := anchors[page]
			switch {
			case !ok:
				return fmt.Errorf("spec: the link %s on %s goes to no page", target, p.Path)
			case frag != "" && !have[frag]:
				return fmt.Errorf("spec: the link %s on %s goes to no heading", target, p.Path)
			}
		}
	}
	return nil
}

// combine joins the pages into one document. Their anchors are unique
// across the pages, so a link to another page becomes a link to its anchor.
func combine(pages []Page) ([]byte, error) {
	titles := map[string]string{}
	for _, p := range pages {
		titles[p.Path] = slug(p.Title)
	}
	var b strings.Builder
	b.WriteString(notice())
	for _, p := range pages {
		text := eachLink(strings.TrimPrefix(string(p.Text), notice()), func(target string) string {
			if external(target) || strings.HasPrefix(target, "#") {
				return target
			}
			file, frag, _ := strings.Cut(target, "#")
			file = path.Join(path.Dir(p.Path), file)
			title, ok := titles[file]
			switch {
			case !ok && frag != "":
				return file + "#" + frag
			case !ok:
				return file
			case frag == "":
				return "#" + title
			}
			return "#" + frag
		})
		if p.Name != IndexName {
			text = demote(text)
		}
		b.WriteString(strings.TrimRight(text, "\n") + "\n\n")
	}
	return []byte(strings.TrimRight(b.String(), "\n") + "\n"), nil
}

func demote(md string) string {
	parts := strings.Split(md, "```")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = headingLineRe.ReplaceAllString(parts[i], "#$1")
	}
	return strings.Join(parts, "```")
}

func external(target string) bool {
	return strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:")
}
