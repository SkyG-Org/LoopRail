Somebody asked their house this:

{{ inputs.question }}

The house has these Home Assistant devices, as entity ids:

{{ inputs.devices }}

Split the request into three parts:

- `human_intent`: what the person wants, in one short sentence.
- `action`: what to do to the device, one of `turn_on`, `turn_off`, `toggle`, `lock` or `unlock`.
- `device`: the one entity id from the list that the request is about. Never make an entity id up.

Set `verdict` to `understood` when the request maps to exactly one action and one device on the list, and to `unclear` when it does not. For an unclear request, still fill in the three parts with your best guess.

Do not change any file or run any command. End with a JSON object holding `human_intent`, `action`, `device` and `verdict`.
