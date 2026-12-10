#!/bin/sh
# list.sh <folder> writes to $LOOPRAIL_OUTPUTS items, a JSON list of the
# TODO and FIXME comments under <folder>, each its file, line and text. A
# folder with none gives an empty list; a folder grep cannot read fails.
set -u
found=$(grep -rnIE '\b(TODO|FIXME)\b' "$1")
[ $? -le 1 ] || exit 2
printf '%s' "$found" | jq -R -s '{items: [split("\n")[] | select(length > 0)
	| capture("^(?<file>[^:]+):(?<line>[0-9]+):(?<text>.*)$")
	| .line |= tonumber | .text |= gsub("^\\s+|\\s+$"; "")]}' >>"$LOOPRAIL_OUTPUTS"
