#!/bin/sh
# hello.sh <backend> <row> checks one agent backend: row <row> of
# hello-provider.toml, beside this script. It writes to $LOOPRAIL_OUTPUTS
# status, which is skipped when looprail doctor reports the backend is not
# set up, passed when its run passes, and failed when the run or doctor
# itself fails, and reason, which
# says why. It exits 0 whatever the backend did, so that one backend never
# stops the others.
set -u
name=$1
row=$2
file=$(dirname "$0")/hello-provider.toml
dir=$LOOPRAIL_CURRENT_RUN_DIR/providers/$name
mkdir -p "$(dirname "$dir")"

result() {
	printf 'status=%s\nreason=%s\n' "$1" "$(printf '%s' "$2" | tr '\n' ' ')" >>"$LOOPRAIL_OUTPUTS"
	echo "$name: $1: $2"
	exit 0
}

# doctor --json is the output a script reads, and jq reads it. Only doctor's
# exit 1 with this row checked and failed means the backend is not set up. The
# reason is that row's error, such as its harness not found on PATH or not
# signed in. Any other failure, such as looprail or jq missing from PATH, the
# file not loading or the --set rejected, is a broken check, not a skip.
doctor=$(looprail doctor --json --set @hello llm="$row" "$file" 2>"$dir.doctor")
code=$?
if [ "$code" -ne 0 ]; then
	reason=$(printf '%s\n' "$doctor" | jq -r --argjson row "$row" '.named_agents[]? | select(.name == "hello") | .llm[]? | select(.index == $row and .ok == false) | .error // empty' 2>/dev/null | head -n 1)
	[ "$code" -eq 1 ] && [ -n "$reason" ] && result skipped "$reason"
	errors=$(printf '%s\n' "$doctor" | jq -r '[.. | objects | .error? // empty] | unique | join("; ")' 2>/dev/null)
	stderr=$(cat "$dir.doctor")
	result failed "looprail doctor exited $code: $stderr${stderr:+${errors:+ }}$errors"
fi

# The run folder is the same on every check of this backend, so --fresh
# starts over from any checkpoint an earlier check left, which an unattended
# run would otherwise refuse with exit 2.
looprail run --unattended --std --fresh --dir "$dir" --set @hello llm="$row" "$file" </dev/null >/dev/null 2>"$dir.log"
case $? in
0) result passed "wrote, read back and matched a file under \$TMPDIR" ;;
1) reason=$(looprail status --dir "$dir" 2>/dev/null | sed -n 's/^ *error: //p' | head -n 1) ;;
*) reason=$(tail -n 1 "$dir.log") ;;
esac
result failed "${reason:-the run failed} (run folder $dir)"
