# A looprail shell step's state: read from $LOOPRAIL_STATE, and changed by one
# line each in $LOOPRAIL_STATE_UPDATES, which looprail applies when the command
# exits 0.

def lr-write-state [line: string] {
  let file = $env.LOOPRAIL_STATE_UPDATES?
  if ($file | is-empty) {
    error make --unspanned { msg: "LOOPRAIL_STATE_UPDATES is not set: run this in a looprail shell step." }
  }
  $"($line)\n" | save --raw --append $file
}

# Appends one entry, as JSON, to the list NAME.
export def lr-append-state [name: string, data: string] {
  lr-write-state $"($name)+=($data)"
}

# Sets NAME to DATA.
export def lr-set-state [name: string, data: string] {
  lr-write-state $"($name)=($data)"
}

# The value NAME of the state, read from $LOOPRAIL_STATE.
export def lr-get-state [name: string] {
  let file = $env.LOOPRAIL_STATE?
  if ($file | is-empty) {
    error make --unspanned { msg: "LOOPRAIL_STATE is not set: run this in a looprail shell step." }
  }
  open --raw $file | from json | get $name
}
