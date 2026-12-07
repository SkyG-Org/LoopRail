# The Git hooks, which .githooks/ calls: each runs one tier of the check registry.
use cli.nu [no-command]
use shared.nu *
use check.nu [registry tier-checks run-checks]
use test.nu *

# Each hook and the tier of checks it runs. pre-commit checks what is staged.
export const hook_tiers = { pre-commit: commit, pre-push: push }

# Runs HOOK's tier of checks against TOP, and at pre-push then TESTS, by
# default `looprail-dev test affected`, also after a check failed. Returns
# the failed names, `tests` among them when the tests failed.
export def run-hook [top: path, hook: string, --registry: record, --tests: closure] {
  let checks = $registry | default (registry)
  let tier = $hook_tiers | get --optional $hook
  if $tier == null {
    error make --unspanned { msg: $"Unknown hook: ($hook). Use one of: ($hook_tiers | columns | str join ', ')." }
  }
  let failed = run-checks $top (tier-checks $tier --registry $checks) --staged=($hook == "pre-commit") --registry $checks
  if $hook != "pre-push" { return $failed }
  # Not `default`: it would run the closure and hand back its result.
  let tests = if $tests == null { {|| main test affected } } else { $tests }
  print "==> tests"
  let passed = try { do $tests; true } catch {|e| print --stderr $"tests: ($e.msg)"; false }
  if $passed { $failed } else { $failed ++ [tests] }
}

def hook [name: string] {
  let failed = run-hook (root) $name
  if ($failed | is-not-empty) {
    print --stderr $"Failed: ($failed | str join ', '). The ($name) hook stops here; fix what failed, or skip the hook once with --no-verify."
    exit 1
  }
}

# The Git hooks that nix develop registers through core.hooksPath.
export def --wrapped "main hook" [...words: string] { no-command hook $words }

# Run the commit tier of checks on what is staged, as the pre-commit hook.
#
# Reports every check that fails, and exits 1 when any did.
export def "main hook pre-commit" [] { hook pre-commit }

# Run the push tier of checks, then `looprail-dev test affected`, as the
# pre-push hook.
#
# Checks the checkout as it is, uncommitted changes included. Reports every
# check that fails and the tests, and exits 1 when any failed.
export def "main hook pre-push" [] { hook pre-push }
