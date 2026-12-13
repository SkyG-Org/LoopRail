package cli

import (
	"context"
	"flag"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// node is one command of the tree that dispatch, the help, help --json, the
// usage errors and the reference pages all read. Each command's file
// declares its node and registers it from its init, so adding or moving a
// command edits no shared table.
type node struct {
	// name is the word that calls the command, and parent the path of the
	// command it is under, empty for a top-level one.
	name, parent string
	// group is the overview's heading it is under, and position its place
	// there: the overview sorts by them, a child after its parent. A child
	// takes its parent's group.
	group    string
	position int
	// usage is the arguments its usage line shows after [flags].
	usage   string
	summary string
	// details are what help prints about it, one fact each, and example
	// is a call of it.
	details []string
	example string
	// arguments are its positional arguments.
	arguments []argument
	// values says how each non-bool flag's value completes, by flag name.
	values map[string]value
	// conflicts holds sets of flags of which a call passes at most one.
	conflicts [][]string
	// requires maps a flag to the flags it needs one of.
	requires   map[string][]string
	deprecated []string
	exits      []exitCode
	// output is the JSON Schema of what --json prints.
	output func() (*jsonschema.Schema, error)
	// flags registers its flags on a flag set, which help and help --json
	// list, and returns what holds their values: dispatch parses them and
	// hands that to run as the call's opts.
	flags func(*flag.FlagSet) any
	// oldFlags registers, into what flags returned, the flags only a call
	// by one of its aliases takes, which help does not list.
	oldFlags func(fs *flag.FlagSet, opts any)
	// literal says args, which may look like flags of fs, are its
	// arguments as they are, so dispatch parses none of them.
	literal func(fs *flag.FlagSet, args []string) bool
	// run runs it. A node with none only holds its children.
	run func(*call) int
	// hidden leaves it out of the overview, help --json's listing and
	// completion, though help and help --json name it still print its
	// help. quiet starts no
	// telemetry sender, records nothing and checks no install or update,
	// for it and its children: Claude Code runs hook and statusline every
	// few seconds, telemetry show must not change the queue it prints, the
	// tool servers write nothing but MCP, a shell's startup file sources
	// completion in every new shell, and a shell calls __complete on every
	// Tab.
	hidden, quiet bool
	// rawArgs hands every argument to run as it is, --help included: the
	// completion protocol completes any word.
	rawArgs bool
	// aliases are the old paths that still call it.
	aliases []alias
	// replacedBy is the path of the command that replaces it, if any.
	replacedBy string
	// until is the date, YYYY-MM-DD, a replaced command works until, which
	// its hint prints, and empty for none.
	until string

	// Set as the tree is built.
	path     string
	up       *node
	children []*node
}

// argument is one positional argument of a command.
type argument struct {
	name     string
	required bool
	variadic bool
	choices  []string
	about    string
	complete completeKind
}

// value is how a flag's value completes.
type value struct {
	complete completeKind
	choices  []string
}

type exitCode struct {
	code    int
	meaning string
}

// alias is an old command path that still calls a node until a date, or
// that is removed and only says what replaced it. Nothing expires by the
// clock: until is only the date the hint prints.
type alias struct {
	path    string
	until   string
	removed bool
}

// completeKind is what a value is, for tab completion.
type completeKind string

const (
	completeNone         completeKind = "none"
	completeChoices      completeKind = "choices"
	completeSettingKey   completeKind = "setting-key"
	completeSettingValue completeKind = "setting-value"
	completeLooprail     completeKind = "looprail"
	completeRunID        completeKind = "run-id"
	completeSpecPage     completeKind = "spec-page"
	completeNotifyEvent  completeKind = "notify-event"
	completeFile         completeKind = "file"
	completeFolder       completeKind = "folder"
)

var completeKinds = []completeKind{completeNone, completeChoices, completeSettingKey, completeSettingValue, completeLooprail, completeRunID, completeSpecPage, completeNotifyEvent, completeFile, completeFolder}

// call is one call of a command: what its run function gets.
type call struct {
	ctx  context.Context
	env  environ
	node *node
	// args are the arguments after its path as given. opts is what
	// node.flags returned, its flags parsed, and pos the arguments that
	// are no flag: every one of args for a rawArgs node.
	args, pos      []string
	opts           any
	stdin          io.Reader
	stdout, stderr io.Writer
	ev             *telemetry.CommandEvent
	// alias is the alias path typed, nil for the command's own.
	alias *alias
}

// usage prints the command's usage line, and is the exit code of a wrong
// invocation.
func (c *call) usage() int { return usageError(c.stderr, c.env.get, c.node) }

// errs is where the command writes its errors.
func (c *call) errs() *ui.Out { return ui.New(c.stderr, c.env.get) }

// jsonOption is the flags of a command whose one flag is --json.
type jsonOption struct{ asJSON bool }

// jsonFlag registers --json, which usage describes, as a command's one flag.
func jsonFlag(usage string) func(*flag.FlagSet) any {
	return func(fs *flag.FlagSet) any {
		o := &jsonOption{}
		fs.BoolVar(&o.asJSON, "json", false, usage)
		return o
	}
}

// asJSON says whether the call's --json was given, false for a command
// with no --json.
func (c *call) asJSON() bool {
	o, ok := c.opts.(*jsonOption)
	return ok && o.asJSON
}

// groups are the overview's headings, in order.
var groups = []string{"Run", "Looprails", "Setup"}

// Exit codes more than one command has.
var (
	exitsDone = []exitCode{
		{0, "Done."},
		{2, "The invocation was wrong, or a folder that exists could not be read."},
	}
	exitsQuiet = []exitCode{
		{0, "Done, even on an error, which prints nothing."},
		{2, "The invocation was wrong."},
	}
)

var cmdTree struct {
	once   sync.Once
	nodes  []*node
	byPath map[string]*node
	// roots are the top-level commands, in the overview's order.
	roots []*node
}

// register adds n to the tree. Each command's file calls it from its init.
func register(n *node) {
	cmdTree.nodes = append(cmdTree.nodes, n)
}

// built is the tree, built once every init has registered its node.
func built() []*node {
	cmdTree.once.Do(func() {
		cmdTree.byPath = map[string]*node{}
		pending := slices.Clone(cmdTree.nodes)
		// A child's path needs its parent's, which may come later.
		for len(pending) > 0 {
			var left []*node
			for _, n := range pending {
				switch {
				case n.parent == "":
					n.path = n.name
				case cmdTree.byPath[n.parent] != nil:
					n.up = cmdTree.byPath[n.parent]
					n.path = n.up.path + " " + n.name
					n.up.children = append(n.up.children, n)
				default:
					left = append(left, n)
					continue
				}
				if cmdTree.byPath[n.path] != nil {
					panic("cli: the command " + n.path + " is registered twice")
				}
				cmdTree.byPath[n.path] = n
				if n.up == nil {
					cmdTree.roots = append(cmdTree.roots, n)
				}
			}
			if len(left) == len(pending) {
				panic("cli: the command " + left[0].name + " is under " + left[0].parent + ", which is no command")
			}
			pending = left
		}
		sortNodes(cmdTree.roots)
		for _, n := range cmdTree.nodes {
			sortNodes(n.children)
		}
	})
	return cmdTree.roots
}

func sortNodes(ns []*node) {
	slices.SortStableFunc(ns, func(a, b *node) int {
		if d := slices.Index(groups, a.groupName()) - slices.Index(groups, b.groupName()); d != 0 {
			return d
		}
		if d := a.position - b.position; d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
}

// groupName is n's group, or its parent's.
func (n *node) groupName() string {
	if n.group == "" && n.up != nil {
		return n.up.groupName()
	}
	return n.group
}

// isQuiet says whether n or a command it is under is quiet.
func (n *node) isQuiet() bool {
	return n.quiet || n.up != nil && n.up.isQuiet()
}

// flagSet is n's flags on a quiet flag set of their own, which prints
// nothing on an error or --help: an empty one when n has no flags, as
// hasFlags tells.
func (n *node) flagSet() *flag.FlagSet {
	fs := flag.NewFlagSet(n.path, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	if n.flags != nil {
		n.flags(fs)
	}
	return fs
}

// hasFlags says whether n has any flag.
func (n *node) hasFlags() bool { return hasFlags(n.flagSet()) }

// allNodes is every node of the tree, hidden ones included, a parent before
// its children, in the overview's order.
func allNodes() []*node {
	var out []*node
	var walk func([]*node)
	walk = func(ns []*node) {
		for _, n := range ns {
			out = append(out, n)
			walk(n.children)
		}
	}
	walk(built())
	return out
}

// listedCommands are the commands the overview and help --json show, in order:
// every node that runs and is not hidden. A node that only holds its
// children is no command of its own.
func listedCommands() []*node {
	return slices.DeleteFunc(allNodes(), func(n *node) bool { return n.run == nil || n.hidden })
}

// commandNames are the paths of listedCommands.
func commandNames() []string {
	var out []string
	for _, n := range listedCommands() {
		out = append(out, n.path)
	}
	return out
}

// lookup is the node the first words of args call, how many words its path
// took and, when they were an alias path, that alias. It is the longest
// path that starts args, so a child wins over its parent.
func lookup(args []string) (*node, int, *alias) {
	built()
	var found *node
	var typed *alias
	depth := 0
	try := func(n *node, path string, a *alias) {
		words := strings.Fields(path)
		if len(words) > depth && len(words) <= len(args) && slices.Equal(words, args[:len(words)]) {
			found, depth, typed = n, len(words), a
		}
	}
	for _, n := range cmdTree.nodes {
		try(n, n.path, nil)
		for i := range n.aliases {
			try(n, n.aliases[i].path, &n.aliases[i])
		}
	}
	return found, depth, typed
}

// commandNode is the node of the command path names, nil for none.
func commandNode(path string) *node {
	built()
	return cmdTree.byPath[path]
}

// quiet says whether the command name calls is quiet.
func quiet(name string) bool {
	n, _, _ := lookup(strings.Fields(name))
	return n != nil && n.isQuiet()
}
