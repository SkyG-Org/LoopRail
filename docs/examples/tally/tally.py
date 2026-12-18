import collections
import json
import sys

data = json.load(sys.stdin)
by_file = collections.Counter(line.split(":", 1)[0] for line in data["comments"])
print(json.dumps({"total": sum(by_file.values()), "by_file": dict(by_file)}))
