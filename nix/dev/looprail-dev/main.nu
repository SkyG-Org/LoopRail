# looprail-dev: the repo's checks, lint, test and codegen commands in one place.
# Run it from anywhere in the repo, inside `nix develop`. Each use case lives
# in its own module next to this file.
use check.nu *
use lint.nu *
use test.nu *
use gen.nu *
use run.nu *
use diff.nu *
use task.nu *
use review.nu *
use worktree.nu *
use merge.nu *
use branch.nu *
use ticket.nu *
use wave.nu *
use release.nu *

# Dev tooling for the LoopRail repo.
def main [] {
  help main
}
