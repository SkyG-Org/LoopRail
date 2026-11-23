#!/usr/bin/env python3
"""The verdict gate: verdict_final.py <workdir>.

Exits 1 when any item still has no verdict, or a DONE or OBSOLETE verdict
still has no evidence, naming each; exits 0 otherwise. Uses the same check as
check_verdicts.py, which is in the same folder.
"""
import os
import sys

from check_verdicts import find_flagged


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: verdict_final.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    flagged = find_flagged(workdir)
    if flagged:
        print(f"{len(flagged)} item(s) still have no usable verdict:")
        for row in flagged:
            print(f"  {row['id']}: {row['problem']}")
        return 1
    print("every item has a verdict, and every DONE or OBSOLETE has evidence")
    return 0


if __name__ == "__main__":
    sys.exit(main())
