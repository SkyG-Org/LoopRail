#!/bin/sh
# hello.sh <backend> <row> checks one agent backend: row <row> of
# hello-provider.toml, beside this script. It writes to $LOOPRAIL_OUTPUTS
# status, which is skipped when looprail doctor cannot start the backend,
# passed when its run passes and failed when it does not, and reason, which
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

if ! doctor=$(looprail doctor --set @hello llm="$row" "$file" 2>/dev/null); then
	reason=$(printf '%s\n' "$doctor" | sed -n 's/^FAIL .*no llm row started: llm\[[0-9]*\]: //p' | head -n 1)
	result skipped "${reason:-looprail doctor cannot start it}"
fi

looprail run --unattended --std --dir "$dir" --set @hello llm="$row" "$file" </dev/null >/dev/null 2>"$dir.log"
case $? in
0) result passed "wrote, read back and matched a file under \$TMPDIR" ;;
1) reason=$(looprail status --dir "$dir" 2>/dev/null | sed -n 's/^ *error: //p' | head -n 1) ;;
*) reason=$(tail -n 1 "$dir.log") ;;
esac
result failed "${reason:-the run failed} (run folder $dir)"
