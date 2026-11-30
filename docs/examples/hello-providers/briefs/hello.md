hi, can you test writing a file to a TMPDIR and reading a file?

1. Make a file of your own under the folder `$TMPDIR` names, with a name no other agent would pick, such as one with your process id or a random suffix in it.
2. Write the line `hello from looprail` into it.
3. Read the file back, and compare what you read with what you wrote.

Use your own tools for each step, and change nothing outside `$TMPDIR`.

End your reply with a JSON object:

- `wrote`: true when you wrote the file.
- `read_back`: true when you read it back.
- `matches`: true when what you read is exactly what you wrote.
- `note`: one short sentence: the file's path, or what went wrong.
