#!/usr/bin/env python3
"""Writes one for_each entry to its own file: save.py <dir> <name> <json>."""
import json
import os
import sys


def main() -> int:
    if len(sys.argv) != 4:
        print("usage: save.py <dir> <name> <json>", file=sys.stderr)
        return 2
    folder, name, raw = sys.argv[1:]
    data = json.loads(raw)
    os.makedirs(folder, exist_ok=True)
    path = os.path.join(folder, f"{name}.json")
    with open(path, "w", encoding="utf-8") as f:
        json.dump(data, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(path)
    return 0


if __name__ == "__main__":
    sys.exit(main())
