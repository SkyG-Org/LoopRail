// Package highlight colours code for the site at build time: HTML returns the
// code escaped, its tokens in spans the site's CSS colours.
//
//	tk-h  a TOML table header, or a shell command's name
//	tk-k  a key, or a shell flag
//	tk-s  a string
//	tk-t  a {{ }} template inside a string, or a shell variable
//	tk-n  a number
//	tk-b  true, false or null
//	tk-c  a comment
package highlight

import (
	"html"
	"regexp"
	"strings"
)

// HTML returns code as escaped HTML with the token spans of lang: toml, json,
// or shell (sh, bash, console). Any other language gives the escaped text.
func HTML(lang, code string) string {
	switch strings.ToLower(lang) {
	case "toml":
		return lines(code, (&tomlState{}).line)
	case "json", "jsonc":
		return lines(code, jsonLine)
	case "sh", "shell", "bash", "zsh", "console":
		return lines(code, shellLine)
	}
	return esc(code)
}

// Lang is the language of a file by its extension, or "" when HTML knows none.
func Lang(name string) string {
	switch {
	case strings.HasSuffix(name, ".toml"):
		return "toml"
	case strings.HasSuffix(name, ".json"):
		return "json"
	case strings.HasSuffix(name, ".sh"):
		return "shell"
	}
	return ""
}

func lines(code string, line func(string) string) string {
	parts := strings.Split(code, "\n")
	for i, l := range parts {
		parts[i] = line(l)
	}
	return strings.Join(parts, "\n")
}

func esc(s string) string { return html.EscapeString(s) }

func span(class, inner string) string {
	return `<span class="` + class + `">` + inner + "</span>"
}

var templ = regexp.MustCompile(`\{\{.*?\}\}`)

// str is a string token, its {{ }} templates marked.
func str(s string) string {
	return span("tk-s", templ.ReplaceAllStringFunc(esc(s), func(t string) string { return span("tk-t", t) }))
}

var (
	tomlHeader = regexp.MustCompile(`^(\s*)(\[\[?)([^\]]+)(\]\]?)(\s*)(#.*)?$`)
	tomlKey    = regexp.MustCompile(`^(\s*)([A-Za-z_][\w.-]*)(\s*=)`)
	tomlToken  = regexp.MustCompile(`(""".*?"""|'''.*?''')|("""|''')|("(?:[^"\\]|\\.)*"|'[^']*')|((?:^|\s)#.*$)|\b(true|false)\b|\b(\d+(?:\.\d+)?)\b|([A-Za-z_][\w-]*)(\s*=)`)
)

// tomlState carries a multi-line string from one line to the next.
type tomlState struct{ open string }

func (s *tomlState) line(line string) string {
	out := ""
	if s.open != "" {
		end := strings.Index(line, s.open)
		if end < 0 {
			return str(line)
		}
		end += len(s.open)
		out, line, s.open = str(line[:end]), line[end:], ""
		return out + s.rest(line)
	}
	if m := tomlHeader.FindStringSubmatch(line); m != nil {
		out = m[1] + m[2] + span("tk-h", esc(m[3])) + m[4] + m[5]
		if m[6] != "" {
			out += span("tk-c", esc(m[6]))
		}
		return out
	}
	if k := tomlKey.FindStringSubmatch(line); k != nil {
		out = k[1] + span("tk-k", esc(k[2])) + esc(k[3])
		line = line[len(k[0]):]
	}
	return out + s.rest(line)
}

func (s *tomlState) rest(rest string) string {
	var b strings.Builder
	last := 0
	for _, m := range tomlToken.FindAllStringSubmatchIndex(rest, -1) {
		b.WriteString(esc(rest[last:m[0]]))
		last = m[1]
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return rest[m[2*i]:m[2*i+1]]
		}
		switch {
		case g(1) != "":
			b.WriteString(str(g(1)))
		case g(2) != "":
			s.open = g(2)
			b.WriteString(str(rest[m[0]:]))
			return b.String()
		case g(3) != "":
			b.WriteString(str(g(3)))
		case g(4) != "":
			b.WriteString(spaced("tk-c", g(4)))
		case g(5) != "":
			b.WriteString(span("tk-b", g(5)))
		case g(6) != "":
			b.WriteString(span("tk-n", g(6)))
		default:
			b.WriteString(span("tk-k", esc(g(7))) + esc(g(8)))
		}
	}
	b.WriteString(esc(rest[last:]))
	return b.String()
}

var jsonToken = regexp.MustCompile(`("(?:[^"\\]|\\.)*")(\s*:)?|\b(true|false|null)\b|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|(//.*$)`)

func jsonLine(line string) string {
	var b strings.Builder
	last := 0
	for _, m := range jsonToken.FindAllStringSubmatchIndex(line, -1) {
		b.WriteString(esc(line[last:m[0]]))
		last = m[1]
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return line[m[2*i]:m[2*i+1]]
		}
		switch {
		case g(1) != "" && g(2) != "":
			b.WriteString(span("tk-k", esc(g(1))) + esc(g(2)))
		case g(1) != "":
			b.WriteString(str(g(1)))
		case g(3) != "":
			b.WriteString(span("tk-b", g(3)))
		case g(4) != "":
			b.WriteString(span("tk-n", g(4)))
		default:
			b.WriteString(span("tk-c", esc(g(5))))
		}
	}
	b.WriteString(esc(line[last:]))
	return b.String()
}

// shellToken finds, in order: a comment, a string, a variable, a separator
// after which a new command starts, a flag, a number and a word.
var shellToken = regexp.MustCompile(`((?:^|\s)#.*$)|("(?:[^"\\]|\\.)*"|'[^']*')|(\$\{[^}]*\}|\$[A-Za-z_]\w*|\$[0-9@#?*!$-])|(\|\|?|&&|;|\$\(|\(|\))|((?:^|\s)--?[A-Za-z0-9][\w-]*)|(\b\d+\b)|([^\s"'$|&;()]+)`)

// spaced is a token that may start with the space before it, which stays
// outside its span.
func spaced(class, token string) string {
	word := strings.TrimLeft(token, " \t")
	return token[:len(token)-len(word)] + span(class, esc(word))
}

var shellPrompt = regexp.MustCompile(`^\s*\$ `)

func shellLine(line string) string {
	var b strings.Builder
	if p := shellPrompt.FindString(line); p != "" {
		b.WriteString(esc(p))
		line = line[len(p):]
	}
	command := true
	last := 0
	for _, m := range shellToken.FindAllStringSubmatchIndex(line, -1) {
		b.WriteString(esc(line[last:m[0]]))
		last = m[1]
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return line[m[2*i]:m[2*i+1]]
		}
		switch {
		case g(1) != "":
			b.WriteString(spaced("tk-c", g(1)))
		case g(2) != "":
			b.WriteString(str(g(2)))
			command = false
		case g(3) != "":
			b.WriteString(span("tk-t", esc(g(3))))
			command = false
		case g(4) != "":
			b.WriteString(esc(g(4)))
			command = true
		case g(5) != "":
			b.WriteString(spaced("tk-k", g(5)))
			command = false
		case g(6) != "" && !command:
			b.WriteString(span("tk-n", g(6)))
		default:
			word := line[m[0]:m[1]]
			switch {
			case command && strings.Contains(word, "=") && !strings.HasPrefix(word, "="):
				b.WriteString(esc(word))
			case command:
				b.WriteString(span("tk-h", esc(word)))
				command = false
			default:
				b.WriteString(esc(word))
			}
		}
	}
	b.WriteString(esc(line[last:]))
	return b.String()
}
