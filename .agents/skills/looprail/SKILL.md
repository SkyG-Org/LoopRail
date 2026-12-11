---
name: looprail
description: When anything to do with looprails comes up, use the looprail MCP tools; if they are not available, run looprail install and restart the session.
---
<!-- looprail-install: sha256:ae26846b406647ddacab2dfc4cfc9231591897e7f9c0a04f826f732f68c0b684 -->

When anything to do with looprails comes up, use the looprail MCP tools; if they are not available, run `looprail install` and restart the session.

Call `get_looprail_guide` before you find, start, follow, answer, stop or resume a run, and before you write or change a looprail. It says how, and each tool's argument table gives the values its arguments take.

Before you call a `looprail` command you have not used, read its schema first. Call `get_looprail_cli` with that command, or run `looprail help --json <command>` when the MCP tools are not available. It gives the command's arguments, flags, exit codes and the shape of its `--json` output.

## While a run goes

`start_looprail` returns long before the run ends, so the run is yours to follow and report. Do not go quiet until it ends.

- Tell the user the run started: the looprail, its `run_id` and its inputs.
- A status answer is data: the run's state, its steps, what it waits for under `pending` and `next`, the one call to make next. Show the user that data in the way that suits them.
- Follow the run with `get_looprail_status` often, with a short `wait_seconds` and `since` the last cursor, so each change reaches the user soon.
- After each wait, say in a line or two what changed. Show the steps once more when the run ends; on a failure name the failed step and its last output, and after a limited step say when to resume.
- When the run asks for something, say what it asks. Answer with `provide_looprail_input` only if the user has already given you the answer; otherwise ask them.
- That tool answers a run another process runs too. The user can also answer it in that process, or with the `looprail runs answer` command the request's `terminal` shows.
- Report only what the status says; never guess at a step's result.
