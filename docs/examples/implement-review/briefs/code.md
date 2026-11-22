Your task: {{ inputs.task }}

- If `.looprail/findings.md` exists, the task is already done and a review found problems. Fix only what it names, then delete the file.
- If `.looprail/checks.log` exists, the tests failed. Fix what it reports.
- Otherwise, implement the task.

Never weaken or delete a test to make it pass. End your reply with a JSON object holding `summary`: a sentence or two on what you changed and why.
