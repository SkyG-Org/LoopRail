package cli

import (
	"io"
	"slices"
)

// completeCommand is the hidden command the completion scripts call with
// the words after looprail, the last the word being completed. It walks the
// registry in the binary, so a new command, flag or setting completes with
// no change to the scripts. complete.go holds its protocol.
const completeCommand = "__complete"

// completionShells are the shells completion writes a script for, and
// shellAliases the other names it takes for one.
var (
	completionShells = []string{"bash", "zsh", "fish", "nushell"}
	shellAliases     = map[string]string{"nu": "nushell"}
)

// bashCompletion reads the protocol line by line, so no candidate is
// globbed, and offers files itself, as the directive asks. Bash splits
// --flag=value at the =, so a candidate for a lone = keeps it.
const bashCompletion = `# bash completion for looprail: source it, or install it as
# share/bash-completion/completions/looprail.
_looprail() {
    local cur=${COMP_WORDS[COMP_CWORD]} keep= directive=:none line
    local -a lines=()
    [[ $cur == "=" ]] && keep="=" && cur=
    while IFS= read -r line; do
        [[ -n $line ]] && lines+=("$line")
    done < <(LOOPRAIL_COMPLETE=2 looprail __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null)
    if (( ${#lines[@]} )) && [[ ${lines[${#lines[@]}-1]} == :* ]]; then
        directive=${lines[${#lines[@]}-1]}
        lines=("${lines[@]:0:${#lines[@]}-1}")
    elif (( ! ${#lines[@]} )); then
        directive=:files
    fi
    COMPREPLY=()
    for line in "${lines[@]}"; do
        COMPREPLY+=("$keep${line%%$'\t'*}")
    done
    case $directive in
    :files)
        compopt -o filenames 2>/dev/null
        while IFS= read -r line; do COMPREPLY+=("$line"); done < <(compgen -f -- "$cur" 2>/dev/null)
        ;;
    :folders)
        compopt -o filenames 2>/dev/null
        while IFS= read -r line; do COMPREPLY+=("$line"); done < <(compgen -d -- "$cur" 2>/dev/null)
        ;;
    esac
}
complete -F _looprail looprail
`

const zshCompletion = `#compdef looprail
# zsh completion for looprail: install it as _looprail in a folder of
# $fpath, or source it.
_looprail() {
    local -a lines described
    local directive=:none line value about
    lines=("${(@f)$(LOOPRAIL_COMPLETE=2 looprail __complete "${(@)words[2,CURRENT]}" 2>/dev/null)}")
    lines=("${(@)lines:#}")
    if (( ${#lines} )) && [[ ${lines[-1]} == :* ]]; then
        directive=${lines[-1]}
        lines=("${(@)lines[1,-2]}")
    elif (( ! ${#lines} )); then
        directive=:files
    fi
    for line in "${lines[@]}"; do
        value=${line%%$'\t'*}
        about=
        [[ $line == *$'\t'* ]] && about=${line#*$'\t'}
        described+=("${value//:/\\:}${about:+:$about}")
    done
    (( ${#described} )) && _describe -t looprail looprail described
    case $directive in
    :files) _files ;;
    :folders) _files -/ ;;
    esac
}
if [[ "${funcstack[1]}" == _looprail ]]; then
    _looprail "$@"
else
    compdef _looprail looprail
fi
`

// fishCompletion turns fish's own file completion off, and offers files
// only when the directive asks.
const fishCompletion = `# fish completion for looprail: install it as
# share/fish/vendor_completions.d/looprail.fish, or source it.
function __looprail_complete
    set -lx LOOPRAIL_COMPLETE 2
    set -l words (commandline -opc) (commandline -ct)
    set -l lines (looprail __complete $words[2..-1] 2>/dev/null)
    set -l directive :none
    if set -q lines[1]; and string match -q -- ':*' $lines[-1]
        set directive $lines[-1]
        set -e lines[-1]
    else if not set -q lines[1]
        set directive :files
    end
    if set -q lines[1]
        printf '%s\n' $lines
    end
    switch $directive
        case :files
            __fish_complete_path (commandline -ct)
        case :folders
            __fish_complete_directories (commandline -ct)
    end
end
complete -c looprail -f -a '(__looprail_complete)'
`

// nushellCompletion is a completer for one extern that takes every word.
// It returns null for nushell's own file completion when the directive
// asks for files and there is no candidate.
const nushellCompletion = `# nushell completion for looprail: save it, and source it from your
# config.nu.
def "nu-complete looprail" [context: string] {
    let words = ($context | str replace --regex '^\s*\S+\s*' '' | split row --regex '\s+')
    let lines = (with-env {LOOPRAIL_COMPLETE: "2"} { ^looprail __complete ...$words | complete } | get stdout | lines | where {|line| $line != "" })
    let directive = if ($lines | is-empty) { ":files" } else if ($lines | last | str starts-with ":") { $lines | last } else { ":none" }
    let items = if ($lines | is-not-empty) and ($lines | last | str starts-with ":") { $lines | drop 1 } else { $lines }
    let records = ($items | each {|line|
        let parts = ($line | split row "\t")
        {value: ($parts | first), description: ($parts | skip 1 | str join "\t")}
    })
    if ($records | is-empty) and $directive in [":files" ":folders"] {
        return null
    }
    {options: {sort: false}, completions: $records}
}

extern "looprail" [...args: string@"nu-complete looprail"]
`

var completionScripts = map[string]string{"bash": bashCompletion, "zsh": zshCompletion, "fish": fishCompletion, "nushell": nushellCompletion}

func init() {
	register(&node{
		name: "completion", group: "Setup", position: 60, quiet: true, usage: "<bash|zsh|fish|nushell>",
		summary: "Print a shell completion script for looprail", example: "looprail completion bash",
		details: []string{
			"Prints the script that completes looprail's commands, flags and values for bash, zsh, fish or nushell (nu): looprails by name, run ids newest first, settings, spec pages and notify events.",
			"The script asks looprail at each Tab, so a new command, flag or setting needs no new script. Source it, as source <(looprail completion bash), or install it where your shell reads completions.",
		},
		arguments: []argument{{name: "shell", required: true, choices: completionShells, complete: completeChoices, about: "The shell whose completion script to print: bash, zsh, fish, or nushell, also named nu."}},
		exits: []exitCode{
			{0, "Printed the script."},
			{2, "The shell was missing or is not one of bash, zsh, fish and nushell."},
		},
		run: func(c *call) int { return completionCmd(c.args, c.stdout, c.stderr) },
	})
	register(&node{
		name: completeCommand, hidden: true, quiet: true, rawArgs: true, usage: "[word]...",
		summary: "Print the completions of the last word, for a shell's completion script", example: "looprail " + completeCommand + " config get",
		details: []string{
			"The completion scripts call it with the words after looprail, the last the word being completed, and it prints one candidate a line.",
			"With " + completeProtocolEnv + "=" + completeProtocol + " each line is the candidate, a tab and its description, and a last line says whether the shell also offers files: :files, :folders or :none.",
			"Every word is completed as it is, --help included, so it prints no help of its own: looprail help " + completeCommand + " does. It never fails: on an error it prints what it found.",
		},
		arguments: []argument{{name: "word", variadic: true, complete: completeNone, about: "The words after looprail, the last the one being completed."}},
		exits:     []exitCode{{0, "Printed the candidates, or none, even on an error."}},
		run:       func(c *call) int { return completeCmd(c.env, c.args, c.stdout) },
	})
}

// completionCmd prints the completion script for a shell.
func completionCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("completion", stderr)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		return usageError(stderr, "completion")
	}
	shell := pos[0]
	if s, ok := shellAliases[shell]; ok {
		shell = s
	}
	if !slices.Contains(completionShells, shell) {
		return usageError(stderr, "completion")
	}
	io.WriteString(stdout, completionScripts[shell])
	return 0
}
