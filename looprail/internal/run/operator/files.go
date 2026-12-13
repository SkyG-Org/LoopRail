package operator

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

// WriteAnswer writes the answer to a person's question to the next
// answers/<n>.md, and returns n and the file's path.
func (f *Folder) WriteAnswer(text string) (int, string, error) {
	dir, err := f.mkdir(answersDir)
	if err != nil {
		return 0, "", err
	}
	n, err := createNumbered(dir, numbered{suffix: ".md"}, []byte(withNewline(f.hidden(text))))
	if err != nil {
		return 0, "", fmt.Errorf("answer: %w", err)
	}
	return n, f.AnswerPath(n), nil
}

// ReadAnswer reads answers/<n>.md.
func (f *Folder) ReadAnswer(n int) (string, error) {
	b, err := os.ReadFile(f.AnswerPath(n))
	return string(b), err
}

// WriteReflection writes reflection.md, replacing an earlier one, and
// returns its path.
func (f *Folder) WriteReflection(text string) (string, error) {
	if err := os.MkdirAll(f.root, 0o755); err != nil {
		return "", err
	}
	if err := fsx.Replace(f.ReflectionPath(), []byte(withNewline(f.hidden(text))), fsx.Options{}); err != nil {
		return "", fmt.Errorf("reflection: %w", err)
	}
	return f.ReflectionPath(), nil
}

// ReadReflection reads reflection.md.
func (f *Folder) ReadReflection() (string, error) {
	b, err := os.ReadFile(f.ReflectionPath())
	return string(b), err
}

func withNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// ProposalKind is the kind of step a fix proposal adds.
type ProposalKind string

const (
	ProposalShell ProposalKind = "shell"
	ProposalAgent ProposalKind = "agent"
)

// Proposal is a fix step the operator proposes: a shell step with its
// commands, one per line, or with one multi-line script, or an agent step
// with its brief. A shell step's Verify commands run after them, in the
// same step. Reverts says how to undo it and Checked what the operator
// checked before proposing it, both only shown to a person.
type Proposal struct {
	Kind        ProposalKind `toml:"kind" json:"kind"`
	Description string       `toml:"description" json:"description"`
	Commands    []string     `toml:"commands,omitempty" json:"commands,omitempty"`
	Script      string       `toml:"script,omitempty" json:"script,omitempty"`
	Verify      []string     `toml:"verify,omitempty" json:"verify,omitempty"`
	Brief       string       `toml:"brief,omitempty" json:"brief,omitempty"`
	Reverts     string       `toml:"reverts,omitempty" json:"reverts,omitempty"`
	Checked     []string     `toml:"checked,omitempty" json:"checked,omitempty"`
}

func (p Proposal) check() error {
	if strings.TrimSpace(p.Description) == "" {
		return errors.New("a proposal needs a description")
	}
	switch p.Kind {
	case ProposalShell:
		if len(p.Commands) == 0 && strings.TrimSpace(p.Script) == "" {
			return errors.New("a shell proposal needs commands or a script")
		}
		if len(p.Commands) > 0 && p.Script != "" {
			return errors.New("a shell proposal has commands or a script, not both")
		}
		if p.Brief != "" {
			return errors.New("a shell proposal has no brief")
		}
	case ProposalAgent:
		if strings.TrimSpace(p.Brief) == "" {
			return errors.New("an agent proposal needs a brief")
		}
		if len(p.Commands) > 0 || p.Script != "" || len(p.Verify) > 0 {
			return errors.New("an agent proposal has no commands, script or verify")
		}
	default:
		return fmt.Errorf("a proposal's kind is %q or %q, not %q", ProposalShell, ProposalAgent, p.Kind)
	}
	return nil
}

// Hidden is p with hide applied to its text.
func (p Proposal) Hidden(hide func(string) string) Proposal {
	p.Description, p.Brief, p.Script, p.Reverts = hide(p.Description), hide(p.Brief), hide(p.Script), hide(p.Reverts)
	p.Commands, p.Verify, p.Checked = hideAll(hide, p.Commands), hideAll(hide, p.Verify), hideAll(hide, p.Checked)
	return p
}

// hiddenSecret is the placeholder a hidden secret leaves, [env.<NAME>].
var hiddenSecret = regexp.MustCompile(`\[env\.([A-Za-z_][A-Za-z0-9_]*)\]`)

// referenced is p with each [env.<NAME>] in what it runs, its commands,
// script, verify and brief, replaced by ${<NAME>}, so a fix step that
// quoted a secret reads it from the environment it runs in, as it would
// have used the value. A fix step's text is taken as written, with no
// {{ }} references.
func (p Proposal) referenced() Proposal {
	p.Brief, p.Script = plainReferenced(p.Brief), shellReferenced(p.Script)
	p.Commands, p.Verify = hideAll(shellReferenced, p.Commands), hideAll(shellReferenced, p.Verify)
	return p
}

func plainReferenced(s string) string { return hiddenSecret.ReplaceAllString(s, "$${$1}") }

// variable is a reference to an environment variable, $<NAME> or
// ${<NAME>…}, the form a saved fix step reads a secret in.
var variable = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)

// EmptySecrets names, once each and in the order they first appear, the
// secrets p reads, in what it runs or its brief, whose value is empty or
// unset, so that unless they are set before it runs, it runs without them.
// p is a saved proposal, which reads a secret as ${<NAME>}.
func (p Proposal) EmptySecrets(secrets []string, value func(string) string) []string {
	var empty []string
	for _, text := range slices.Concat(p.Commands, []string{p.Script}, p.Verify, []string{p.Brief}) {
		for _, m := range variable.FindAllStringSubmatch(text, -1) {
			if name := m[1]; slices.Contains(secrets, name) && !slices.Contains(empty, name) && value(name) == "" {
				empty = append(empty, name)
			}
		}
	}
	return empty
}

// shellReferenced is plainReferenced for sh text, except that an
// [env.<NAME>] inside single quotes becomes '"${<NAME>}"', which closes the
// quote, expands the variable in double quotes and reopens it, and one
// inside a $'…' string becomes '"${<NAME>}"$', which reopens a $'…' string,
// so the shell expands it there too. A comment and a heredoc's body get the
// plain rewrite: an unquoted heredoc expands it, a quoted one (<<'EOF')
// keeps the text ${<NAME>}, which a shell that reads the body, as
// sh <<'EOF', expands. Text whose quotes do not balance gets the plain
// rewrite.
func shellReferenced(s string) string {
	ms := hiddenSecret.FindAllStringSubmatchIndex(s, -1)
	if len(ms) == 0 {
		return s
	}
	quoted, ok := singleQuoted(s)
	if !ok {
		return plainReferenced(s)
	}
	var b strings.Builder
	last := 0
	for _, m := range ms {
		b.WriteString(s[last:m[0]])
		ref := "${" + s[m[2]:m[3]] + "}"
		switch quoted[m[0]] {
		case singleQuote:
			ref = `'"` + ref + `"'`
		case dollarQuote:
			ref = `'"` + ref + `"$'`
		}
		b.WriteString(ref)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// quote is the kind of single quotes a byte of sh text is inside.
type quote uint8

const (
	// The zero quote is outside single quotes, if maybe in double quotes.
	_ quote = iota
	// singleQuote is inside '…', which the next ' closes.
	singleQuote
	// dollarQuote is inside $'…', where \ escapes the byte after it, so
	// \' is a quote that does not close it.
	dollarQuote
)

// singleQuoted says, for each byte of the sh text s, which single quotes it
// is inside, and whether s closes every quote it opens. Outside quotes,
// a # that starts a word starts a comment to the end of its line, and a
// heredoc's body runs from the line after its << to its delimiter line, or
// to the end of s: a quote in either is text and opens nothing. Inside
// arithmetic, $(( … )) or (( … )), << is a shift and # no comment.
func singleQuoted(s string) ([]quote, bool) {
	const (
		bare = iota
		single
		dollar
		double
	)
	quoted := make([]quote, len(s))
	state, inWord := bare, false
	// arith is how many parentheses are open in the arithmetic at i, its
	// opening (( counting two, and 0 outside arithmetic.
	arith := 0
	var heredocs []heredoc
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch state {
		case single:
			if c == '\'' {
				state = bare
			} else {
				quoted[i] = singleQuote
			}
		case dollar:
			switch {
			case c == '\'':
				state = bare
			case c == '\\' && i+1 < len(s):
				quoted[i], quoted[i+1] = dollarQuote, dollarQuote
				i++
			default:
				quoted[i] = dollarQuote
			}
		case double:
			switch {
			case c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0:
				i++
			case c == '"':
				state = bare
			}
		default:
			switch {
			case arith > 0 && (c == '(' || c == ')'):
				if c == '(' {
					arith++
				} else {
					arith--
				}
				inWord = false
			case strings.HasPrefix(s[i:], "((") && (!inWord || s[i-1] == '$'):
				i, arith, inWord = i+1, 2, false
			case c == '#' && !inWord && arith == 0:
				for i+1 < len(s) && s[i+1] != '\n' {
					i++
				}
			case c == '\n' && len(heredocs) > 0:
				i = heredocBodies(s, i+1, heredocs) - 1
				heredocs, inWord = nil, false
			case arith > 0 && strings.HasPrefix(s[i:], "<<"):
				i, inWord = i+1, false
			case strings.HasPrefix(s[i:], "<<<"):
				i, inWord = i+2, false
			case strings.HasPrefix(s[i:], "<<"):
				h, end, ok := heredocOperator(s, i+2)
				if !ok {
					return quoted, false
				}
				heredocs = append(heredocs, h)
				i, inWord = end-1, false
			case c == '\\', strings.HasPrefix(s[i:], "$$"):
				i, inWord = i+1, true
			case strings.HasPrefix(s[i:], "$'"):
				i, state, inWord = i+1, dollar, true
			case c == '\'':
				state, inWord = single, true
			case c == '"':
				state, inWord = double, true
			default:
				inWord = strings.IndexByte(wordEnds, c) < 0
			}
		}
	}
	return quoted, state == bare
}

// wordEnds are the bytes that end an unquoted sh word.
const wordEnds = " \t\n;&|()<>"

// heredoc is a heredoc's delimiter, and whether its operator was <<-, which
// strips the tabs that start each line of its body.
type heredoc struct {
	delim string
	tabs  bool
}

// heredocOperator reads the word that follows a << at s[i:], its quotes
// removed, and returns the heredoc and the index after the word. It is not
// ok when there is no word or a quote in it does not close.
func heredocOperator(s string, i int) (heredoc, int, bool) {
	var h heredoc
	if i < len(s) && s[i] == '-' {
		h.tabs = true
		i++
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	start := i
	var d strings.Builder
	for ; i < len(s) && strings.IndexByte(wordEnds, s[i]) < 0; i++ {
		switch c := s[i]; c {
		case '\\':
			if i+1 < len(s) {
				i++
				d.WriteByte(s[i])
			}
		case '\'', '"':
			end := strings.IndexByte(s[i+1:], c)
			if end < 0 {
				return h, 0, false
			}
			d.WriteString(s[i+1 : i+1+end])
			i += 1 + end
		default:
			d.WriteByte(c)
		}
	}
	h.delim = d.String()
	return h, i, i > start
}

// heredocBodies skips the bodies of heredocs, in order, from s[i:], the
// line after their operators, and returns the index after the last one's
// delimiter line, or len(s) when it has none.
func heredocBodies(s string, i int, heredocs []heredoc) int {
	for _, h := range heredocs {
		for i < len(s) {
			line, next := s[i:], len(s)
			if end := strings.IndexByte(line, '\n'); end >= 0 {
				line, next = line[:end], i+end+1
			}
			i = next
			if h.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == h.delim {
				break
			}
		}
	}
	return i
}

// hideAll is lines with hide applied to each, nil for none.
func hideAll(hide func(string) string, lines []string) []string {
	if lines == nil {
		return nil
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = hide(l)
	}
	return out
}

// WriteProposal writes p, its secrets hidden, to the next
// proposals/<n>.toml, numbered from 1, and returns n. In its commands and
// brief a hidden secret, and a placeholder for one, become ${<NAME>}, so
// the fix step reads the secret from its environment and runs as saved.
func (f *Folder) WriteProposal(p Proposal) (int, error) {
	if err := p.check(); err != nil {
		return 0, err
	}
	p = p.Hidden(f.hidden).referenced()
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return 0, err
	}
	dir, err := f.mkdir(proposalsDir)
	if err != nil {
		return 0, err
	}
	n, err := createNumbered(dir, numbered{suffix: ".toml"}, b.Bytes())
	if err != nil {
		return 0, fmt.Errorf("proposal: %w", err)
	}
	return n, nil
}

// ReadProposal reads proposals/<n>.toml.
func (f *Folder) ReadProposal(n int) (Proposal, error) {
	var p Proposal
	md, err := toml.DecodeFile(f.ProposalPath(n), &p)
	if err != nil {
		return Proposal{}, fmt.Errorf("proposal %d: %w", n, err)
	}
	if un := md.Undecoded(); len(un) > 0 {
		return Proposal{}, fmt.Errorf("proposal %d: unknown field %s", n, un[0])
	}
	if err := p.check(); err != nil {
		return Proposal{}, fmt.Errorf("proposal %d: %w", n, err)
	}
	return p, nil
}

// Proposals lists the numbers of the proposals written so far, in order.
func (f *Folder) Proposals() ([]int, error) {
	return numbers(filepath.Join(f.root, proposalsDir), numbered{suffix: ".toml"})
}
