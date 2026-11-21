Implement this task in the current folder:

{{ inputs.task }}

- If `.tmp/findings.md` exists, the task is already implemented and a review found problems with it. Fix only what it names, and do not start over.
- If `.tmp/checks.log` exists, `make check` failed on your last change, and the file holds its output. Fix what it reports. Never weaken or skip a check to make it pass.
- Otherwise, implement the task.

End with a JSON object whose `summary` says in a sentence or two what you changed and why.
