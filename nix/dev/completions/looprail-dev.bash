_looprail_dev() {
  local cur=${COMP_WORDS[COMP_CWORD]} cmd=${COMP_WORDS[1]} sub=${COMP_WORDS[2]} opts
  if [ "$COMP_CWORD" -eq 1 ]; then
    opts="check hook auto-fix lint test gen run demo branch diff merge worktree ticket pr scope wave followup planned release fix-main decide scratch"
  elif [ "$COMP_CWORD" -eq 2 ]; then
    case $cmd in
      check) opts="list all conflicts docs lrp go-format nix-format toml-format toml-lint vet staticcheck tidy parity generated format std mcp acp shell web tooling looprails nix-build security --staged --json --state" ;;
      hook) opts="pre-commit pre-push" ;;
      auto-fix) opts="list all go nix go-format tidy toml-format generated nix-format" ;;
      lint) opts="go nix all --watch -w" ;;
      test) opts="unit affected race all --json --state --run --count --verbose -r -n -v" ;;
      gen) opts="spec pages all --check" ;;
      demo) opts="home parallel foreach wave state" ;;
      branch) opts="update-main commit start" ;;
      merge) opts="start settle" ;;
      worktree) opts="add remove" ;;
      ticket) opts="read pr" ;;
      pr) opts="open merge scrap" ;;
      scope) opts="read print issues link" ;;
      wave) opts="report open close" ;;
      followup) opts="list check items close report" ;;
      planned) opts="list triage check done" ;;
      release) opts="check docs build publish" ;;
      fix-main) opts="status check push report" ;;
      decide) opts="diff review-diff audit-slice audit docs" ;;
      diff) opts=$(git for-each-ref --format='%(refname:lstrip=2)' refs/remotes) ;;
    esac
  else
    case "$cmd $sub" in
      check\ *) opts="--staged --json --state" ;;
      lint\ *) opts="go nix all --watch -w" ;;
      test\ *) opts="unit affected race all --json --state --run --count --verbose -r -n -v" ;;
      "gen pages")
        if [ "$COMP_CWORD" -eq 3 ]; then
          opts="--check --watch -w"
        else
          opts=""
        fi ;;
      gen\ *) opts="spec pages all --check" ;;
      "worktree add") opts="--base --issue --title" ;;
      "worktree remove") opts="--into" ;;
      "ticket read") opts="--base --prefix --reuse" ;;
      "pr scrap") opts="--comment" ;;
      "pr open") opts="--base --empty" ;;
      "pr merge") opts="--close --close-if" ;;
      "merge start"|"merge settle") opts="--remote" ;;
      "scope issues"|"scope link") opts="--title --summary --parent" ;;
      "wave open"|"wave report"|"wave close") opts="--base" ;;
      "followup check"|"followup items"|"followup close"|"followup report") opts="--sha" ;;
      "planned triage") opts="--checkout --sha" ;;
      "planned check") opts="--summary" ;;
      "branch start") opts="--base --message" ;;
      diff\ *) opts="--base" ;;
    esac
  fi
  mapfile -t COMPREPLY < <(compgen -W "$opts" -- "$cur")
}
complete -F _looprail_dev looprail-dev
