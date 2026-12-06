package operator

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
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
	if err := writeAtomic(f.ReflectionPath(), []byte(withNewline(f.hidden(text)))); err != nil {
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

// shellReferenced is plainReferenced for sh text, except that an
// [env.<NAME>] inside single quotes becomes '"${<NAME>}"', which closes the
// quote, expands the variable in double quotes and reopens it. Text whose
// quotes do not balance gets the plain rewrite. Quoted heredocs and $'…'
// strings are not told apart, so they get the plain rewrite too.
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
		if quoted[m[0]] {
			ref = `'"` + ref + `"'`
		}
		b.WriteString(ref)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// singleQuoted says, for each byte of the sh text s, whether it is inside
// single quotes, and whether s closes every quote it opens.
func singleQuoted(s string) ([]bool, bool) {
	const (
		bare = iota
		single
		double
	)
	quoted := make([]bool, len(s))
	state := bare
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch state {
		case single:
			if c == '\'' {
				state = bare
			} else {
				quoted[i] = true
			}
		case double:
			switch {
			case c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0:
				i++
			case c == '"':
				state = bare
			}
		default:
			switch c {
			case '\\':
				i++
			case '\'':
				state = single
			case '"':
				state = double
			}
		}
	}
	return quoted, state == bare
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
