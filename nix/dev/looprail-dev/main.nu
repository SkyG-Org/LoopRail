# looprail-dev: the repo's checks, lint, test and codegen commands in one place.
# Run it from anywhere in the repo, inside `nix develop`. Each use lives in its
# own file next to this one, its commands nested under the use's name, such as
# `looprail-dev worktree add`; shared.nu holds the helpers more than one needs.
use check.nu *
use hook.nu *
use lint.nu *
use autofix.nu *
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
use issue.nu *
use project.nu *
use pr.nu *
use ci.nu *
use wave.nu *
use parallel.nu *
use scope.nu *
use release.nu *
use atlas.nu *
use shared.nu [use-scratch-dir]

# In a checkout `task init` set up, every command and what it runs keep their
# temp files in its scratch folder.
use-scratch-dir

# Dev tooling for the Looprail repo.
def main [] {
  help main
}
