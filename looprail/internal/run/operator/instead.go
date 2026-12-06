package operator

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

// gitInstead is the tool of the tool server, by its served name, that does
// what each git subcommand reads.
var gitInstead = map[string]string{
	"log": "git_log", "status": "git_status", "diff": "git_diff", "show": "git_show", "blame": "git_blame",
	"grep": "git_grep", "ls-files": "git_ls_files", "branch": "git_branches", "worktree": "git_worktrees",
	"rev-parse": "git_state", "stash": "git_state", "describe": "git_state",
}

// commandInstead is the tool that does what each command reads.
var commandInstead = map[string]string{
	"rg": "fs_grep", "grep": "fs_grep", "egrep": "fs_grep", "ag": "fs_grep", "ack": "fs_grep",
	"find": "fs_glob", "fd": "fs_glob",
	"ls": "fs_tree", "tree": "fs_tree",
	"cat": "fs_read", "head": "fs_read", "tail": "fs_read", "sed": "fs_read", "less": "fs_read", "more": "fs_read", "nl": "fs_read", "bat": "fs_read",
	"stat": "fs_stat", "file": "fs_stat", "wc": "fs_stat", "du": "fs_stat",
	"ps": "os_processes", "pgrep": "os_processes", "top": "os_processes",
	"df": "os_resources", "free": "os_resources", "uptime": "os_resources", "nproc": "os_resources",
	"which": "os_which", "command": "os_which", "type": "os_which", "whereis": "os_which",
	"env": "os_env_names", "printenv": "os_env_names",
}

// generalInstead names the tool families, for a command no table names.
const generalInstead = "it has no shell; use the tools of " + ToolsServerName + ": fs_read, fs_grep, fs_glob, fs_tree and fs_stat for files, " +
	"git_status, git_log, git_diff, git_show, git_blame, git_grep, git_ls_files, git_branches, git_worktrees and git_state for the repo, " +
	"os_processes, os_resources, os_which and os_env_names for the machine, and operator_request_command to have a person run a command it must have run"

const writeInstead = "it writes only through notes_write, notes_title, script_write, status_post and the propose tools of " + ToolsServerName

var commandSplit = regexp.MustCompile(`&&|\|\||[;|\n]`)

// Instead says which tools of the operator's tool server do what a call its
// session is refused asked for, for the refusal its agent gets: for a
// command, the tool for each part of it a table names, or else every tool
// family; for a write, the tools it writes with.
func Instead(c harness.RefusedCall) string {
	switch c.Kind {
	case "edit", "delete", "move":
		return writeInstead
	case "execute":
	default:
		return ""
	}
	var uses []string
	for _, part := range commandSplit.Split(c.Command, -1) {
		if use := partInstead(strings.Fields(part)); use != "" && !slices.Contains(uses, use) {
			uses = append(uses, use)
		}
	}
	if len(uses) == 0 {
		return generalInstead
	}
	return "it has no shell; use " + strings.Join(uses, ", ") + " of " + ToolsServerName + " instead, and operator_request_command to have a person run a command it must have run"
}

// partInstead is "<tool> for <command>" for one simple command, or "" when
// no table names it.
func partInstead(words []string) string {
	for len(words) > 0 && (strings.Contains(words[0], "=") || words[0] == "sudo" || words[0] == "time" || words[0] == "(") {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	program := filepath.Base(words[0])
	if program == "git" {
		sub := gitSubcommand(words[1:])
		if tool := gitInstead[sub]; tool != "" {
			return tool + " for git " + sub
		}
		return ""
	}
	if tool := commandInstead[program]; tool != "" {
		return tool + " for " + program
	}
	return ""
}

// gitSubcommand is the first word after git's own options, such as -C dir.
func gitSubcommand(words []string) string {
	for i := 0; i < len(words); i++ {
		switch w := words[i]; {
		case w == "-C" || w == "-c" || w == "--git-dir" || w == "--work-tree":
			i++
		case strings.HasPrefix(w, "-"):
		default:
			return w
		}
	}
	return ""
}
