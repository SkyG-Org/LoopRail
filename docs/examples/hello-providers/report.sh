#!/bin/sh
# report.sh <backend> <status> <reason> ... prints a table of the backends
# hello.sh checked, one row each, and exits 1 when any of them failed. A
# skipped backend does not fail the report.
set -u
failed=0
printf '%-8s %-8s %s\n' BACKEND STATUS REASON
while [ $# -ge 3 ]; do
	printf '%-8s %-8s %s\n' "$1" "$2" "$3"
	[ "$2" = failed ] && failed=$((failed + 1))
	shift 3
done
if [ "$failed" -gt 0 ]; then
	echo "$failed backend(s) failed" >&2
	exit 1
fi
