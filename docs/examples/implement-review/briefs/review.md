Review the change in the current folder against the task below. Read it with `git diff`, and change no file but `.tmp/findings.md`.

{{ inputs.task }}

- A must-fix finding breaks the change or what it is for: a bug, a missing part of the task, or a test that no longer checks what it says.
- Write each must-fix finding to `.tmp/findings.md`, as a heading and a short paragraph that says where it is and what to change.
- Leave out style and nice-to-haves. When nothing must be fixed, delete `.tmp/findings.md` if it exists.

End with a JSON object whose `clean` is true when you found nothing that must be fixed.
