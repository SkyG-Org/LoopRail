_looprail_dev() {
  local cur=${COMP_WORDS[COMP_CWORD]} cmd=${COMP_WORDS[1]} opts
  if [ "$COMP_CWORD" -eq 1 ]; then
    opts="check list-checks task-init diff-compute review-findings worktree-add worktree-remove merge-main merge-broken merge-commit main-update commit ticket pr-open pr-merge followup wave-plan wave-done wave-report release-check release-docs release-version release-build release-publish lint test gen run demo"
  else
    case $cmd in
      check) opts="all conflicts go-format nix-format vet staticcheck tidy generated format std mcp acp shell tooling nix-build security --staged" ;;
      list-checks) opts="--failed --exit-code" ;;
      task-init) opts="--feedback" ;;
      merge-broken) opts="true false" ;;
      commit) opts="--issue --push" ;;
      diff-compute) opts="--fetch" ;;
      review-findings) opts="--clear --exit-code" ;;
      lint) opts="go nix all --watch -w" ;;
      test) opts="unit affected race all --run --count --verbose -r -n -v" ;;
      gen) opts="spec pages all --check" ;;
      release-build) opts="linux darwin amd64 arm64" ;;
      demo) opts="home parallel" ;;
    esac
  fi
  mapfile -t COMPREPLY < <(compgen -W "$opts" -- "$cur")
}
complete -F _looprail_dev looprail-dev
