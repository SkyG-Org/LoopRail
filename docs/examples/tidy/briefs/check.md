The Go files in `{{ inputs.target }}` were just formatted with `gofmt -w`.

Read them, and change nothing. Look for what a formatter cannot fix: unused imports, names that do not follow Go's conventions, and comments that no longer match the code.

End your reply with a JSON object whose `verdict` is `clean` when you found nothing, and `dirty` when you found something. Say what you found before the JSON.
