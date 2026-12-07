package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// completeCommand is the hidden command the completion scripts call with
// the words after looprail, the last the word being completed. It prints
// one candidate a line, from the schema in the binary, so a new setting
// completes with no change to the scripts; none leaves the shell to
// complete file names.
const completeCommand = "__complete"

// completionShells are the shells completion writes a script for.
var completionShells = []string{"bash", "zsh", "fish"}

const bashCompletion = `# bash completion for looprail: source it, or install it as
# share/bash-completion/completions/looprail.
_looprail() {
    local IFS=$'\n'
    COMPREPLY=($(looprail __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null))
}
complete -o default -F _looprail looprail
`

const zshCompletion = `#compdef looprail
# zsh completion for looprail: install it as _looprail in a folder of
# $fpath, or source it.
_looprail() {
    local -a candidates
    candidates=("${(@f)$(looprail __complete "${(@)words[2,CURRENT]}" 2>/dev/null)}")
    if (( ${#candidates} )) && [[ -n "${candidates[1]}" ]]; then
        compadd -- "${candidates[@]}"
    else
        _files
    fi
}
if [[ "${funcstack[1]}" == _looprail ]]; then
    _looprail "$@"
else
    compdef _looprail looprail
fi
`

const fishCompletion = `# fish completion for looprail: install it as
# share/fish/vendor_completions.d/looprail.fish, or source it.
function __looprail_complete
    set -l words (commandline -opc)
    looprail __complete $words[2..-1] (commandline -ct) 2>/dev/null
end
complete -c looprail -a '(__looprail_complete)'
`

func init() {
	register(&node{
		name: "completion", group: "Setup", position: 60, quiet: true, usage: "<bash|zsh|fish>",
		summary: "Print a shell completion script for looprail", example: "looprail completion bash",
		details: []string{
			"Prints the script that completes looprail's commands, the config actions, the setting keys after config get, set, unset and edit, and true or false after config set of a boolean.",
			"The script asks looprail for the keys each time, so a new setting completes with no new script. Source it, as source <(looprail completion bash), or install it where your shell reads completions.",
		},
		arguments: []argument{{name: "shell", required: true, choices: completionShells, complete: completeChoices, about: "The shell whose completion script to print."}},
		exits: []exitCode{
			{0, "Printed the script."},
			{2, "The shell was missing or is not one of bash, zsh and fish."},
		},
		run: func(c *call) int { return completionCmd(c.args, c.stdout, c.stderr) },
	})
	register(&node{
		name: completeCommand, hidden: true, quiet: true, rawArgs: true, usage: "[word]...",
		summary: "Print the completions of the last word, for a shell's completion script", example: "looprail " + completeCommand + " config get",
		details: []string{
			"The completion scripts call it with the words after looprail, the last the word being completed, and it prints one candidate a line. None leaves the shell to complete file names.",
			"Every word is completed as it is, --help included, so it prints no help of its own: looprail help " + completeCommand + " does.",
		},
		arguments: []argument{{name: "word", variadic: true, complete: completeNone, about: "The words after looprail, the last the one being completed."}},
		exits:     []exitCode{{0, "Printed the candidates, or none."}},
		run:       func(c *call) int { return completeCmd(c.args, c.stdout) },
	})
}

// completionCmd prints the completion script for a shell.
func completionCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("completion", stderr)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || !slices.Contains(completionShells, pos[0]) {
		return usageError(stderr, "completion")
	}
	io.WriteString(stdout, map[string]string{"bash": bashCompletion, "zsh": zshCompletion, "fish": fishCompletion}[pos[0]])
	return 0
}

// completeCmd prints the candidates for the last of words, the words
// after looprail.
func completeCmd(words []string, stdout io.Writer) int {
	for _, c := range completions(words) {
		fmt.Fprintln(stdout, c)
	}
	return 0
}

// completions are the candidates for the last of words that start with it.
func completions(words []string) []string {
	if len(words) == 0 {
		words = []string{""}
	}
	cur, before := words[len(words)-1], words[:len(words)-1]
	var all []string
	switch {
	case len(before) == 0:
		all = commandWords()
	case before[0] == "completion" && len(before) == 1:
		all = completionShells
	case before[0] != "config":
	case len(before) == 1:
		all = configSubcommands
	case len(before) == 2 && slices.Contains([]string{"get", "set", "unset", "edit"}, before[1]):
		all = userconfig.Names()
	case len(before) == 3 && before[1] == "set":
		if k, ok := userconfig.Lookup(before[2]); ok {
			all = valueWords(k)
		}
	}
	var out []string
	for _, w := range all {
		if strings.HasPrefix(w, cur) {
			out = append(out, w)
		}
	}
	return out
}

// valueWords are the values completion offers after config set <key>.
func valueWords(k userconfig.Key) []string {
	switch {
	case k.Type == userconfig.Bool:
		return []string{"true", "false"}
	case k.Name == "notify.events":
		return notifyWords()
	}
	return nil
}

// commandWords are the first words of the commands.
func commandWords() []string {
	var out []string
	for _, name := range commandNames() {
		first, _, _ := strings.Cut(name, " ")
		if !slices.Contains(out, first) {
			out = append(out, first)
		}
	}
	return out
}
