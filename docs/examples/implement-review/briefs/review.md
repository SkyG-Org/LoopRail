A coder worked on this task: {{ inputs.task }}

The coder says: {{ steps.code.outputs.summary }}

Review the uncommitted change (`git diff`) and change no file but `.looprail/findings.md`. A finding is must-fix when it breaks the change or what it is for; leave out matters of taste.

- With no must-fix finding, end your reply with `{"verdict": "accept"}`.
- Otherwise, write each must-fix finding to `.looprail/findings.md`, with a title and what to change, and end your reply with `{"verdict": "reject"}`.
