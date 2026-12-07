# The command line of looprail-dev: its help, its unknown-command error and
# its shell completions, all read from the signatures of the `main` commands,
# so a new command or flag needs no other file changed.
use run.nu ["main run"]

const main_file = path self | path dirname | path join main.nu

# Every looprail-dev command: its words as typed after looprail-dev, the
# empty string for looprail-dev itself, its description, and its arguments
# and flags. The ...words of a command that groups others, which catch an
# unknown command for no-command, are left out.
export def cli-commands [] {
  let found = scope commands
    | where {|c| $c.name == "main" or ($c.name | str starts-with "main ") }
  let names = $found | get name
  $found | each {|c|
    let words = $c.name | str replace --regex '^main ?' ''
    let grouping = $names | any {|n| $n | str starts-with $"($c.name) " }
    let params = $c.signatures | values | first
      | where parameter_type in [positional rest switch named]
      | where {|p| not ($grouping and $p.parameter_type == rest and $p.parameter_name == words) }
    {
      words: $words
      description: ($c.description | lines | str trim | str join " ")
      extra: $c.extra_description
      positional: ($params | where parameter_type in [positional rest])
      flags: ($params | where parameter_type in [switch named])
    }
  }
  | sort-by words
}

# The commands one word below WORDS.
def children [commands: list, words: string] {
  let depth = if $words == "" { 1 } else { ($words | split row " " | length) + 1 }
  $commands | where {|c|
    $c.words != "" and ($c.words | split row " " | length) == $depth and ($words == "" or ($c.words | str starts-with $"($words) "))
  }
}

# The first sentence of a command's description, for a list of commands.
def summary [description: string] {
  $description | split row ". " | first | str trim --right --char "." | $"($in)."
}

# The last word of a command's words.
def leaf [words: string] { $words | split row " " | last }

# Rows of [left right] as aligned lines, indented by two spaces.
def table-lines [rows: list] {
  if ($rows | is-empty) { return [] }
  let width = $rows | each {|r| $r.0 | str length } | math max
  $rows | each {|r| $"  ($r.0 | fill --width $width)  ($r.1)" | str trim --right }
}

def flag-label [f: record] {
  let long = $"--($f.parameter_name)"
  let value = if $f.parameter_type == named { $" <($f.syntax_shape)>" } else { "" }
  if ($f.short_flag | is-empty) { $"($long)($value)" } else { $"-($f.short_flag), ($long)($value)" }
}

def arg-label [p: record] {
  if $p.parameter_type == rest { return $"[...($p.parameter_name)]" }
  if $p.is_optional { $"[($p.parameter_name)]" } else { $"<($p.parameter_name)>" }
}

# The help of the command WORDS.
def help-text [commands: list, words: string] {
  let c = $commands | where words == $words | first
  let name = $"looprail-dev ($words)" | str trim
  let subs = children $commands $words
  let flags = $c.flags | each {|f| [(flag-label $f) $f.description] }
  let args = $c.positional | each {|p|
    let default = if $p.parameter_default == null { "" } else { $" \(default: ($p.parameter_default)\)" }
    [$"($p.parameter_name) <($p.syntax_shape)>" ($"($p.description)($default)" | str trim)]
  }
  let usage = [
    (if $words == "" or ($c.flags | is-not-empty) or ($c.positional | is-not-empty) or ($subs | is-empty) {
      let flagged = if ($c.flags | is-empty) { "" } else { " [flags]" }
      $"  ($name)($flagged) ($c.positional | each {|p| arg-label $p } | str join ' ')" | str trim --right
    })
    (if ($subs | is-not-empty) { $"  ($name) <command>" })
  ] | compact | uniq
  let usage = if $words == "" { [$"  ($name) <command> [flags]"] } else { $usage }
  [
    $c.description
    ...(if ($c.extra | is-empty) { [] } else { ["" $c.extra] })
    ""
    "Usage:"
    ...$usage
    ...(if ($subs | is-empty) { [] } else { ["" "Commands:" ...(table-lines ($subs | each {|s| [(leaf $s.words) (summary $s.description)] }))] })
    ""
    "Flags:"
    ...(table-lines [["-h, --help" "print this help"] ...$flags])
    ...(if ($args | is-empty) { [] } else { ["" "Arguments:" ...(table-lines $args)] })
    ...(if ($subs | is-empty) { [] } else { ["" $"Run `($name) <command> --help` for what a command does and its flags."] })
  ] | str join "\n"
}

# The longest run of WORDS, from the first, that names a command.
def command-of [commands: list, words: list<string>] {
  let names = $commands | get words
  mut found = ""
  for w in $words {
    let next = $"($found) ($w)" | str trim
    if $next not-in $names { break }
    $found = $next
  }
  $found
}

# Whether ARGS, after the words of the command FOUND, hold -h or --help as a
# flag, not as the value of a flag of FOUND that takes one, as in
# `pr scrap URL --comment -h`. A --name=value or a -abc whose last letter
# takes a value is read as nushell reads it.
export def help-wanted [commands: list, found: string, args: list<string>] {
  let c = $commands | where words == $found | first
  let named = $c.flags | where parameter_type == named
  let long = $named | get parameter_name | each {|n| $"--($n)" }
  let short = $named | get short_flag | compact --empty
  let rest = $args | skip ($found | split row " " | where {|w| $w != "" } | length)
  mut value = false
  for a in $rest {
    if $value {
      $value = false
      continue
    }
    if $a in [-h --help] { return true }
    $value = ($a in $long) or ($a =~ '^-[A-Za-z0-9]+$' and ($a | split chars | last) in $short)
  }
  false
}

# Prints the help of the command ARGS name, for `looprail-dev ... --help`. The
# launcher calls it, with each argument a string, when one is -h or --help,
# and with LINE, the command line it would have run without them. When each
# -h or --help is the value of a flag, it runs LINE instead. `run` hands its
# arguments to looprail, help flags too.
export def looprail-dev-help [line: string, ...args: string] {
  if $args.0? == "run" {
    return (main run ...($args | skip 1))
  }
  let commands = cli-commands
  let words = $args | take while {|a| not ($a | str starts-with "-") }
  let found = command-of $commands $words
  if $found == "" and ($words | is-not-empty) {
    no-command "" $words
  }
  if not (help-wanted $commands $found $args) {
    exec $nu.current-exe --no-config-file -c $line
  }
  print (help-text $commands $found)
}

# For GROUP, a command that groups others, the empty string for looprail-dev
# itself, called with WORDS that name none of them: with no word it prints
# GROUP's help on stderr, else one line that names the first word, and exits
# 2, as a bare looprail does. GROUP is --wrapped, so a flag after an unknown
# word reaches it too; -h or --help, which only `nu main.nu` hands it, prints
# GROUP's help.
export def no-command [group: string, words: list<string>] {
  if ($words | any {|w| $w in [-h --help] }) {
    print (help-text (cli-commands) $group)
    return
  }
  if ($words | is-empty) {
    print --stderr (help-text (cli-commands) $group)
  } else {
    let typed = $"($group) ($words | first)" | str trim
    print --stderr $"looprail-dev: \"($typed)\" is not a command"
  }
  exit 2
}

# The values each argument or flag of a command completes to: its list, what
# its completer command returns, or true and false for a bool. A completer
# command runs in a nu of its own, which sources main.nu.
def values-of [p: record] {
  let c = $p.completion
  if ($c | describe | str starts-with list) { return ($c | each {|v| $v | into string }) }
  if ($c | is-not-empty) {
    let run = ^$nu.current-exe --no-config-file -c $"source '($main_file)'; ($c) | to json --raw" | complete
    if $run.exit_code != 0 {
      error make --unspanned { msg: $"the completer ($c) failed: ($run.stderr)" }
    }
    return ($run.stdout | from json | each {|v| $v | into string })
  }
  if ($p.syntax_shape | default "") =~ '\bbool\b' { return ["true" "false"] }
  []
}

# Every command with the values its arguments and flags complete to.
def completion-model [] {
  let commands = cli-commands
  $commands | each {|c|
    $c | merge {
      subs: (children $commands $c.words)
      values: ($c.positional | each {|p| values-of $p } | flatten | uniq)
      flags: ($c.flags | each {|f| $f | insert values (values-of $f) })
    }
  }
}

# S as a single-quoted shell word.
def sh-quote [s: string] { $"'($s | str replace --all "'" "'\\''")'" }

def bash [model: list] {
  let paths = $model | where words != "" | get words | each {|w| sh-quote $w } | str join "|"
  let value_flags = $model | each {|c|
    $c.flags | where parameter_type == named | each {|f|
      let keys = [$"--($f.parameter_name)" ...(if ($f.short_flag | is-empty) { [] } else { [$"-($f.short_flag)"] })]
        | each {|k| sh-quote $"($c.words) ($k)" } | str join "|"
      $"    ($keys)\) opts=(sh-quote ($f.values | str join ' ')); return_opts=1 ;;"
    }
  } | flatten
  let opts = $model | each {|c|
    let flags = $c.flags | each {|f| [$"--($f.parameter_name)" ...(if ($f.short_flag | is-empty) { [] } else { [$"-($f.short_flag)"] })] } | flatten
    let words = [...($c.subs | each {|s| leaf $s.words }) ...$c.values ...$flags]
    $"    (sh-quote $c.words)\) opts=(sh-quote ($words | str join ' ')) ;;"
  }
  [
    "# Generated by looprail-dev's cli.nu from its commands; do not edit."
    "_looprail_dev() {"
    "  local cur=${COMP_WORDS[COMP_CWORD]} prev=${COMP_WORDS[COMP_CWORD-1]} cmd= next i opts= return_opts="
    "  for ((i = 1; i < COMP_CWORD; i++)); do"
    "    next=${cmd:+$cmd }${COMP_WORDS[i]}"
    "    case $next in"
    $"      ($paths)\) cmd=$next ;;"
    "      *) break ;;"
    "    esac"
    "  done"
    "  case \"$cmd $prev\" in"
    ...$value_flags
    "  esac"
    "  if [ -z \"$return_opts\" ]; then"
    "    case $cmd in"
    ...($opts | each {|l| $"  ($l)" })
    "    esac"
    "  fi"
    "  mapfile -t COMPREPLY < <(compgen -W \"$opts\" -- \"$cur\")"
    "}"
    "complete -F _looprail_dev looprail-dev"
  ] | str join "\n"
}

# S with zsh's : escaped, for the name half of a _describe entry.
def zsh-entry [name: string, description: string] {
  sh-quote $"($name | str replace --all ':' '\:'):($description)"
}

def zsh [model: list] {
  let paths = $model | where words != "" | get words | each {|w| sh-quote $w } | str join "|"
  let value_flags = $model | each {|c|
    $c.flags | where parameter_type == named | each {|f|
      let keys = [$"--($f.parameter_name)" ...(if ($f.short_flag | is-empty) { [] } else { [$"-($f.short_flag)"] })]
        | each {|k| sh-quote $"($c.words):($k)" } | str join "|"
      let values = $f.values | each {|v| sh-quote $v } | str join " "
      $"    \(($keys)\) values=\(($values)\); compadd -a values; return ;;"
    }
  } | flatten
  let cases = $model | each {|c|
    let subs = $c.subs | each {|s| zsh-entry (leaf $s.words) (summary $s.description) } | str join " "
    let flags = $c.flags | each {|f|
      [$"--($f.parameter_name)" ...(if ($f.short_flag | is-empty) { [] } else { [$"-($f.short_flag)"] })]
      | each {|k| zsh-entry $k $f.description }
    } | flatten | str join " "
    let values = $c.values | each {|v| sh-quote $v } | str join " "
    $"    \((sh-quote $c.words)\) commands=\(($subs)\); values=\(($values)\); flags=\(($flags)\) ;;"
  }
  [
    "#compdef looprail-dev"
    "# Generated by looprail-dev's cli.nu from its commands; do not edit."
    "_looprail_dev() {"
    "  local cmd= next i prev=${words[CURRENT-1]}"
    "  local -a commands values flags"
    "  for ((i = 2; i < CURRENT; i++)); do"
    "    next=${cmd:+$cmd }${words[i]}"
    "    case $next in"
    $"      \(($paths)\) cmd=$next ;;"
    "      (*) break ;;"
    "    esac"
    "  done"
    "  case \"$cmd:$prev\" in"
    ...$value_flags
    "  esac"
    "  case $cmd in"
    ...$cases
    "  esac"
    "  if [[ $PREFIX == -* ]]; then"
    "    _describe -t flags flag flags"
    "  else"
    "    _describe -t commands 'looprail-dev command' commands"
    "    compadd -a values"
    "  fi"
    "}"
    "_looprail_dev \"$@\""
  ] | str join "\n"
}

def fish [model: list] {
  let paths = $model | where words != "" | get words | each {|w| sh-quote $w } | str join " "
  let lines = $model | each {|c|
    let at = sh-quote $"__looprail_dev_at (sh-quote $c.words)"
    [
      ...($c.subs | each {|s| $"complete -c looprail-dev -n ($at) -a (sh-quote (leaf $s.words)) -d (sh-quote (summary $s.description))" })
      ...(if ($c.values | is-empty) { [] } else { [$"complete -c looprail-dev -n ($at) -a (sh-quote ($c.values | str join ' '))"] })
      ...($c.flags | each {|f|
        let short = if ($f.short_flag | is-empty) { "" } else { $" -s ($f.short_flag)" }
        let value = if $f.parameter_type != named { "" } else if ($f.values | is-empty) { " -r" } else { $" -x -a (sh-quote ($f.values | str join ' '))" }
        $"complete -c looprail-dev -n ($at) -l ($f.parameter_name)($short)($value) -d (sh-quote $f.description)"
      })
    ]
  } | flatten
  [
    "# Generated by looprail-dev's cli.nu from its commands; do not edit."
    $"set -g __looprail_dev_commands ($paths)"
    "# The looprail-dev command the words typed so far name."
    "function __looprail_dev_command"
    "  set -l cmd"
    "  set -l typed (commandline -opc)"
    "  set -e typed[1]"
    "  for w in $typed"
    "    if contains -- (string join -- ' ' $cmd $w) $__looprail_dev_commands"
    "      set cmd $cmd $w"
    "    else"
    "      break"
    "    end"
    "  end"
    "  string join -- ' ' $cmd"
    "end"
    "function __looprail_dev_at"
    "  set -l cmd (__looprail_dev_command)"
    "  test \"$cmd\" = \"$argv[1]\""
    "end"
    "complete -c looprail-dev -f"
    ...$lines
  ] | str join "\n"
}

# The type of an argument or a flag's value in an extern.
def nu-shape [p: record] {
  let shape = if $p.syntax_shape in [string int bool path float number] { $p.syntax_shape } else { "string" }
  let values = values-of $p
  if ($values | is-empty) or $shape == bool { $shape } else { $"($shape)@($values | to nuon)" }
}

def nushell [model: list] {
  let externs = $model | each {|c|
    let name = $"looprail-dev ($c.words)" | str trim
    let params = [
      ...($c.positional | each {|p|
        if $p.parameter_type == rest { $"  ...($p.parameter_name): (nu-shape $p)" } else {
          $"  ($p.parameter_name)(if $p.is_optional { '?' } else { '' }): (nu-shape $p)"
        }
      })
      ...($c.flags | each {|f|
        let short = if ($f.short_flag | is-empty) { "" } else { $" \(-($f.short_flag)\)" }
        let value = if $f.parameter_type == named { $": (nu-shape $f)" } else { "" }
        let doc = if ($f.description | is-empty) { "" } else { $" # ($f.description)" }
        $"  --($f.parameter_name)($short)($value)($doc)"
      })
    ]
    let doc = if ($c.description | is-empty) { [] } else { [$"# ($c.description)"] }
    [...$doc $"export extern ($name | to json) [" ...$params "]"] | str join "\n"
  }
  ["# Generated by looprail-dev's cli.nu from its commands; do not edit." ...$externs] | str join "\n"
}

# Prints looprail-dev's completions for SHELL: bash, zsh, fish or nu.
# looprail-dev.nix installs each when it builds the package.
export def looprail-dev-completions [shell: string] {
  let model = completion-model
  match $shell {
    "bash" => (bash $model)
    "zsh" => (zsh $model)
    "fish" => (fish $model)
    "nu" => (nushell $model)
    _ => (error make --unspanned { msg: $"no completions for ($shell): use bash, zsh, fish or nu" })
  }
}
