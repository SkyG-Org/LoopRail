# Development commands for the Looprail repository.
use check.nu *
use hook.nu *
use lint.nu *
use autofix.nu *
use test.nu *
use gen.nu *
use run.nu *
use branch.nu *
use diff.nu *
use merge.nu *
use worktree.nu *
use ticket.nu *
use pr.nu *
use scope.nu *
use wave.nu *
use followup.nu *
use planned.nu *
use release.nu *
use fixmain.nu *
use scratch.nu *
use decide.nu *
use shared.nu [use-scratch-dir]
use cli.nu [looprail-dev-help looprail-dev-completions no-command]

# Every command and what it runs keep their temp files in the looprail run's
# temp folders inside a run, and in the checkout's scratch folder, which this
# makes on first use, outside one.
use-scratch-dir

# Bare, looprail-dev prints its help on stderr and exits 2; a word that names
# no command exits 2 with one line that names it. The launcher sends -h and
# --help to cli.nu, which prints the help of the command they follow.

# Dev tooling for the Looprail repo.
def --wrapped main [...words: string] {
  no-command "" $words
}
