Line {{ inputs.line }} of `{{ inputs.file }}` holds this comment:

```
{{ inputs.text }}
```

A person picked it to be fixed now. Do what it asks, then remove the comment. Change nothing it does not need, and if the line has moved, find the comment near it.

Never weaken or delete a test to make it pass. End your reply with a JSON object holding `summary`: a sentence or two on what you changed and why.
