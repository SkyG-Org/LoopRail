#!/bin/sh
# The looprail-dev command. looprail-dev.nix fills in the placeholders for
# the scripts built with it and the nushell binary; the tooling check runs
# this file with fakes for both.
store=@store@
if [ -n "$LOOPRAIL_DEV_SRC" ]; then
  if [ "$LOOPRAIL_DEV_SRC" = store ]; then
    dir=$store
  else
    dir=$LOOPRAIL_DEV_SRC
    if [ ! -f "$dir/main.nu" ]; then
      echo "looprail-dev: LOOPRAIL_DEV_SRC=$dir holds no main.nu; set it to a folder that does, such as <checkout>/nix/dev/looprail-dev, or to store" >&2
      exit 2
    fi
  fi
else
  # The main checkout, not the worktree the command runs in: its scripts
  # match its looprail files, and a worktree's edits cannot change them.
  dir=$store
  common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || common=
  if [ -n "$common" ]; then
    main=$(dirname "$common")/nix/dev/looprail-dev
    if [ -f "$main/main.nu" ]; then
      dir=$main
    fi
  fi
fi

# `nu main.nu ARGS` joins ARGS into a command line, and leaves an argument
# that starts with -- unquoted, so `--title '--web2: a b'` reaches main as
# three words, and `--title '--a;b'` even runs b. The launcher builds that
# line itself: each argument is a quoted string, but for a flag, a number or
# a plain word, which nu reads as it would have, and --name=VALUE, whose
# VALUE alone follows that rule, so --issue=7 stays an int.

# Sets q to $1 as a nushell string: in single quotes, or as a raw string
# r#'…'# when it holds a quote. Its #s outnumber those after any quote in
# it, which would close it, and those it starts with, which nu rejects.
quote() {
  case $1 in
    *"'"*)
      h='#'
      while :; do
        case $1 in
          *"'$h"* | "$h"*) h="$h#" ;;
          *) break ;;
        esac
      done
      q="r$h'$1'$h"
      ;;
    *) q="'$1'" ;;
  esac
}

# Sets q to the word of the command line that nu reads as the argument $1.
word() {
  case $1 in
    --?*=*)
      name=${1%%=*}
      case $name in
        --*[!A-Za-z0-9_-]*) quote "$1" ;;
        *)
          value "${1#*=}"
          q="$name=$q"
          ;;
      esac
      ;;
    *) value "$1" ;;
  esac
}

# Sets q to $1 as is when it is a plain word, which nu reads as a flag, a
# number, a bool or a string, as the command expects; else quoted.
value() {
  case $1 in
    '' | *[!A-Za-z0-9_./+-]*) quote "$1" ;;
    *) q=$1 ;;
  esac
}

quote "$dir/main.nu"
source=$q
line="source $source; main"
help=
for a do
  word "$a"
  line="$line $q"
  case $a in
    -h | --help) help=1 ;;
  esac
done

# With -h or --help, nushell would print its own help, which names `main`:
# cli.nu's looprail-dev-help prints looprail-dev's instead, from the
# arguments, each as a string. It is handed the line too, and runs it when
# each -h or --help is the value of a flag, as in `--comment -h`.
if [ -n "$help" ]; then
  quote "$line"
  line="source $source; looprail-dev-help $q"
  for a do
    quote "$a"
    line="$line $q"
  done
fi
exec @nu@ --no-config-file -c "$line"
