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
exec @nu@ --no-config-file "$dir/main.nu" "$@"
