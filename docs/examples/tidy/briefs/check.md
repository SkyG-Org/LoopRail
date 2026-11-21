The formatter has just run over the folder `{{ inputs.target }}`. Check the result, and change no file.

- Run `git diff -- {{ inputs.target }}` to see what the formatter changed.
- Run `gofmt -l {{ inputs.target }}`: it lists the files that are still not formatted.

Your verdict is `clean` when `gofmt -l` lists nothing and the change only moves whitespace. Otherwise it is `dirty`: say which file is wrong and why.
