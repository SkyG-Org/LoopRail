Somebody asked their house for this:

{{ inputs.ask }}

The house has these Home Assistant devices, as entity ids:

{{ inputs.devices }}

A first pass picked the device {{ steps.draft.outputs.device }} and the action {{ steps.draft.outputs.action }}. Check that against the request and the list. Keep it when it is right. When the device is not on the list, or the action does not suit the device or the request, pick a better one from the list.

Do not change any file or run any command. End with a JSON object holding `device`, `action` and `note`, where `note` says in one sentence what you changed or confirmed.
