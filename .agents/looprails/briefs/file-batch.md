File one GitHub issue in SkyG-Org/LoopRail that tracks a batch of tickets, using the github-issues skill in `.agents/skills` for the type, labels, project and issue fields. Skip that skill's search for overlapping issues: this issue only tracks tickets that already exist.

- Title: {{ each.title }}
- Type: {{ each.type }}
- The tickets of the batch are #{{ each.children }}, separated by spaces. The body must reference each of them as `#<number>`.

Use this body, adding the sections the skill requires if it is missing any:

{{ each.body }}

Do not close, edit or comment on the tickets. Label the issue so it is easy to tell from an ordinary ticket, if a fitting label exists.

End with a JSON object: `issue` is the new issue's number.
