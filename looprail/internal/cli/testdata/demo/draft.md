Somebody asked their house for this:

{{ inputs.ask }}

The house has these Home Assistant devices, as entity ids:

{{ inputs.devices }}

Pick the one device on the list that the request is about, and the action to take on it: one of `turn_on`, `turn_off`, `toggle`, `lock`, `unlock`, `open` or `close`. Never make an entity id up.

Do not change any file or run any command. End with a JSON object holding `device` and `action`.
