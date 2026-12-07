package cli

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// The completion protocol. A script that sets completeProtocolEnv to
// completeProtocol gets each candidate as value<TAB>description, then a last
// line, the directive, that says what the shell offers besides them.
// Without it, __complete prints the values alone, one a line, as the scripts
// before the protocol read them, so an installed old script keeps working
// with a new binary.
const (
	completeProtocolEnv = "LOOPRAIL_COMPLETE"
	completeProtocol    = "2"
)

// directive is the protocol's last line: what the shell offers besides the
// candidates.
type directive string

const (
	offerNothing directive = ":none"
	offerFiles   directive = ":files"
	offerFolders directive = ":folders"
)

// aboutWidth is the most runes of a description a candidate carries.
const aboutWidth = 72

type candidate struct {
	value, about string
}

// completion is what __complete prints: the candidates for the word being
// completed, cur, and the directive.
type completion struct {
	cur        string
	candidates []candidate
	offer      directive
}

// add offers value, described by about, when it starts with the word being
// completed and is not offered yet.
func (c *completion) add(value, about string) {
	if !strings.HasPrefix(value, c.cur) || slices.ContainsFunc(c.candidates, func(o candidate) bool { return o.value == value }) {
		return
	}
	c.candidates = append(c.candidates, candidate{value, about})
}

// values are the values of the candidates, in order.
func (c *completion) values() []string {
	out := make([]string, len(c.candidates))
	for i, o := range c.candidates {
		out[i] = o.value
	}
	return out
}

// write prints c in the protocol, or the values alone for an old script.
func (c *completion) write(w io.Writer, protocol bool) {
	for _, o := range c.candidates {
		if protocol {
			fmt.Fprintf(w, "%s\t%s\n", o.value, shortAbout(o.about))
		} else {
			fmt.Fprintln(w, o.value)
		}
	}
	if protocol {
		fmt.Fprintln(w, c.offer)
	}
}

// shortAbout is about on one line: its first sentence, cut to aboutWidth.
func shortAbout(about string) string {
	about = strings.Join(strings.Fields(about), " ")
	if i := strings.Index(about, ". "); i >= 0 {
		about = about[:i]
	}
	about = strings.TrimSuffix(about, ".")
	if utf8.RuneCountInString(about) > aboutWidth {
		r := []rune(about)
		about = strings.TrimRight(string(r[:aboutWidth-1]), " ,;:") + "…"
	}
	return about
}

// completeCmd prints the candidates for the last of words, the words after
// looprail. It never fails: on any error or panic it prints what it found,
// writes nothing to stderr and exits 0.
func completeCmd(env environ, words []string, stdout io.Writer) int {
	c := completions(env, words)
	c.write(stdout, env.get(completeProtocolEnv) == completeProtocol)
	return 0
}

// completions are the candidates for the last of words, walking the
// registry. A panic keeps what was found before it.
func completions(env environ, words []string) *completion {
	c := &completion{offer: offerNothing}
	defer func() { _ = recover() }()
	words = joinEquals(words)
	if len(words) == 0 {
		words = []string{""}
	}
	c.cur = words[len(words)-1]
	before := words[:len(words)-1]
	if len(before) == 0 {
		addCommands(c, built())
		return c
	}
	n, depth, _ := lookup(before)
	switch {
	case n == nil:
		c.offer = offerFiles
	case n.path == "help":
		completeHelp(c, n, before[depth:])
	default:
		completeNode(env, c, n, before[depth:])
	}
	return c
}

// joinEquals drops the = bash splits off --flag=value into a word of its
// own, so the value is the word after the flag. A lone = last is an empty
// value.
func joinEquals(words []string) []string {
	var out []string
	for i, w := range words {
		if w == "=" && i > 0 && strings.HasPrefix(words[i-1], "-") && !strings.Contains(words[i-1], "=") {
			if i == len(words)-1 {
				out = append(out, "")
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

// addCommands offers the commands of ns that are not hidden: those that
// run, and those that hold a command.
func addCommands(c *completion, ns []*node) {
	for _, n := range ns {
		if offered(n) {
			c.add(n.name, n.summary)
		}
	}
}

// offered says whether completion offers n: it is not hidden, and it runs
// or holds a command it offers.
func offered(n *node) bool {
	return !n.hidden && (n.run != nil || slices.ContainsFunc(n.children, offered))
}

// completeHelp completes help's words: the commands, then the commands
// under the one named so far.
func completeHelp(c *completion, n *node, rest []string) {
	if strings.HasPrefix(c.cur, "-") {
		addFlags(c, n)
		return
	}
	var path []string
	for _, w := range rest {
		if !strings.HasPrefix(w, "-") {
			path = append(path, w)
		}
	}
	if len(path) == 0 {
		addCommands(c, built())
		return
	}
	if named, depth, _ := lookup(path); named != nil && depth == len(path) {
		addCommands(c, named.children)
	}
}

// completeNode completes the word after rest, the words typed after n's
// path: a command under n, a flag, a flag's value or a positional argument.
func completeNode(env environ, c *completion, n *node, rest []string) {
	fs := n.flagSet()
	var pos []string
	var pending string
	left, dashes := 0, false
	for _, w := range rest {
		switch {
		case left > 0:
			left--
		case dashes || w == "-" || !strings.HasPrefix(w, "-"):
			pos = append(pos, w)
		case w == "--":
			dashes = true
		default:
			name, _, inline := strings.Cut(strings.TrimLeft(w, "-"), "=")
			left = flagWords(fs, name)
			if inline && left > 0 {
				left--
			}
			pending = name
		}
	}
	at := values{env: env, n: n, pos: pos}
	if left > 0 {
		at.flagValue(c, pending)
		return
	}
	if !dashes && strings.HasPrefix(c.cur, "-") {
		if name, typed, ok := strings.Cut(strings.TrimLeft(c.cur, "-"), "="); ok && name != "" {
			prefix := strings.TrimSuffix(c.cur, typed)
			sub := &completion{cur: typed, offer: offerNothing}
			at.flagValue(sub, name)
			for _, o := range sub.candidates {
				c.add(prefix+o.value, o.about)
			}
			c.offer = sub.offer
			return
		}
		addFlags(c, n)
		// A lone - is also a word of its own, stdin for a looprail, and a
		// notify event can start with -, which turns it off.
		if a, ok := n.argumentAt(len(pos)); ok && n.run != nil && (c.cur == "-" || a.complete == completeNotifyEvent) {
			at.complete(c, a.complete, a.choices)
		}
		return
	}
	if len(pos) == 0 && !dashes {
		addCommands(c, n.children)
	}
	if a, ok := n.argumentAt(len(pos)); ok && n.run != nil {
		at.complete(c, a.complete, a.choices)
	}
}

// argumentAt is n's positional argument at index i: a variadic last one
// takes every word after it.
func (n *node) argumentAt(i int) (argument, bool) {
	switch {
	case i < len(n.arguments):
		return n.arguments[i], true
	case len(n.arguments) > 0 && n.arguments[len(n.arguments)-1].variadic:
		return n.arguments[len(n.arguments)-1], true
	}
	return argument{}, false
}

// flagWords is how many words after it the flag name takes: none for a
// bool flag or one fs does not have, two for --set, one otherwise.
func flagWords(fs *flag.FlagSet, name string) int {
	if fs == nil {
		return 0
	}
	f := fs.Lookup(name)
	if f == nil {
		return 0
	}
	if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
		return 0
	}
	if name == setName {
		return setArgs
	}
	return 1
}

// addFlags offers n's flags that are not deprecated, described by their
// usage.
func addFlags(c *completion, n *node) {
	fs := n.flagSet()
	if fs == nil {
		return
	}
	fs.VisitAll(func(f *flag.Flag) {
		if slices.Contains(n.deprecated, f.Name) {
			return
		}
		// The usage names the value in backquotes first, as `path`.
		usage := f.Usage
		if _, after, ok := strings.Cut(usage, "`"); ok && strings.HasPrefix(usage, "`") {
			_, usage, _ = strings.Cut(after, "`")
		}
		c.add("--"+f.Name, strings.TrimSpace(usage))
	})
}
