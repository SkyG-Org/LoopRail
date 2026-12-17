// Package redact hides secrets from text the operator reads: the run's own
// secret values, exactly, as [env.NAME], through the function a caller
// gives, which Exact makes, and text that looks like a secret, as
// [redacted]. It is best effort: a secret in no known shape and not the
// run's own stays. redacttest holds the fixture its callers' tests read.
package redact

import (
	"cmp"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Mark is what hides text that looks like a secret.
const Mark = "[redacted]"

var (
	pemBlock = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)
	// keyShapes are the formats of known keys and tokens: provider API
	// keys, GitHub, Slack, AWS and Google keys, and JWTs.
	keyShapes = regexp.MustCompile(strings.Join([]string{
		`sk-[A-Za-z0-9][A-Za-z0-9_-]{19,}`,
		`xai-[A-Za-z0-9]{20,}`,
		`gsk_[A-Za-z0-9]{20,}`,
		`AIza[0-9A-Za-z_-]{35}`,
		`(?:AKIA|ASIA)[0-9A-Z]{16}`,
		`gh[pousr]_[A-Za-z0-9]{30,}`,
		`github_pat_[A-Za-z0-9_]{22,}`,
		`xox[abposr]-[A-Za-z0-9-]{10,}`,
		`xapp-[A-Za-z0-9-]{10,}`,
		`hf_[A-Za-z0-9]{30,}`,
		`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`,
	}, "|"))
	// assignment is a name that holds KEY, TOKEN, SECRET or PASSWORD, then
	// = or :, then a value, quoted or not.
	assignment = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:key|token|secret|passwd|password)[A-Za-z0-9_.-]*)(["']?[ \t]*)([:=])([ \t]*)(["'` + "`" + `]?)([^\s"'` + "`" + `,;]+)`)
)

// minValue is the shortest value of an assignment that is hidden: shorter
// ones are flags, numbers or names more often than secrets.
const minValue = 8

// Text hides from s the run's own secrets, through exact, which may be
// nil, then text that looks like a secret.
func Text(s string, exact func(string) string) string {
	if exact != nil {
		s = exact(s)
	}
	return Looks(s)
}

// Looks hides text that looks like a secret: PEM private-key blocks, known
// key formats and the value of an assignment whose name holds KEY, TOKEN,
// SECRET or PASSWORD.
func Looks(s string) string {
	s = pemBlock.ReplaceAllString(s, Mark)
	s = keyShapes.ReplaceAllString(s, Mark)
	return assigned(s)
}

// assigned hides the values of assignments. A value that holds another
// assignment, as the path and line before a grep match do, is looked at
// again from its start, so the inner one is hidden rather than the outer.
func assigned(s string) string {
	var b strings.Builder
	last, pos := 0, 0
	for pos < len(s) {
		m := assignment.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		for i := range m {
			m[i] += pos
		}
		sepEnd, valStart, valEnd := m[7], m[12], m[13]
		if inner := assignment.FindStringIndex(s[valStart:]); inner != nil && valStart+inner[0] < valEnd {
			pos = valStart
			continue
		}
		pos = valEnd
		if !secretValue(s, m[6], sepEnd, s[valStart:valEnd]) {
			continue
		}
		b.WriteString(s[last:valStart])
		b.WriteString(Mark)
		last = valEnd
	}
	b.WriteString(s[last:])
	return b.String()
}

// secretValue says the value after the separator at s[sep:sepEnd] is one to
// hide: not a comparison or a Go declaration, long enough, and not a
// reference to a value held elsewhere.
func secretValue(s string, sep, sepEnd int, v string) bool {
	if sep > 0 && strings.ContainsRune(":!=<>", rune(s[sep-1])) {
		return false
	}
	if sepEnd < len(s) && (s[sepEnd] == '=' || s[sepEnd] == ':') {
		return false
	}
	if len(v) < minValue || v == Mark || v[0] == '=' {
		return false
	}
	if strings.HasPrefix(v, "[env.") || strings.HasPrefix(v, "$") || strings.HasPrefix(v, "{") || strings.HasPrefix(v, "[") ||
		strings.ContainsAny(v, "()") || strings.HasPrefix(v, "os.") || strings.HasPrefix(v, "process.env") {
		return false
	}
	return true
}

// Exact is the replacer that hides the run's own secrets: values, a
// variable's name to its value, each as [env.NAME], and labelled, a value
// to its label, each as [label], with the length of the longest text it
// replaces. Each value is hidden as it is and in the forms JSON, a query
// and a path escape it to, so text that repeats it escaped hides it too. A
// value of both is hidden as the variable. A longer text is hidden first,
// so a value that holds another is hidden whole.
func Exact(values, labelled map[string]string) (*strings.Replacer, int) {
	type form struct{ text, shown string }
	var forms []form
	add := func(v, shown string) {
		if v == "" {
			return
		}
		forms = append(forms, form{v, shown})
		quoted, _ := json.Marshal(v)
		for _, f := range []string{string(quoted[1 : len(quoted)-1]), url.QueryEscape(v), url.PathEscape(v)} {
			if f != v {
				forms = append(forms, form{f, shown})
			}
		}
	}
	env := map[string]bool{}
	for n, v := range values {
		add(v, "env."+n)
		env[v] = true
	}
	for v, label := range labelled {
		if !env[v] {
			add(v, label)
		}
	}
	slices.SortFunc(forms, func(a, b form) int {
		return cmp.Or(cmp.Compare(len(b.text), len(a.text)), strings.Compare(a.text, b.text))
	})
	longest := 0
	if len(forms) > 0 {
		longest = len(forms[0].text)
	}
	pairs := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		pairs = append(pairs, f.text, "["+f.shown+"]")
	}
	return strings.NewReplacer(pairs...), longest
}
