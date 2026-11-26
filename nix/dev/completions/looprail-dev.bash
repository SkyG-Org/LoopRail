_looprail_dev() {
  local cur=${COMP_WORDS[COMP_CWORD]} cmd=${COMP_WORDS[1]} sub=${COMP_WORDS[2]} opts
  if [ "$COMP_CWORD" -eq 1 ]; then
    opts="check hook auto-fix lint test gen run demo diff task review worktree merge branch ticket issue project pr ci wave parallel scope release atlas"
  elif [ "$COMP_CWORD" -eq 2 ]; then
    case $cmd in
      check) opts="list all conflicts docs lrp go-format nix-format vet staticcheck tidy parity generated format std mcp acp shell web tooling nix-build security --staged" ;;
      hook) opts="pre-commit pre-push" ;;
      auto-fix) opts="list all go nix go-format tidy generated nix-format" ;;
      lint) opts="go nix all --watch -w" ;;
      test) opts="unit affected race all --run --count --verbose -r -n -v" ;;
      gen) opts="spec pages all --check" ;;
      demo) opts="home parallel foreach wave state" ;;
      diff) opts="compute" ;;
      task) opts="init failures broken blocked" ;;
      review) opts="findings followup" ;;
      worktree) opts="add remove" ;;
      merge) opts="main broken commit early settle" ;;
      branch) opts="update-main commit push land" ;;
      ticket) opts="read" ;;
      issue) opts="create fields" ;;
      project) opts="set file read verdicts waves move" ;;
      pr) opts="open merge" ;;
      ci) opts="check diagnose pr-open run verdict" ;;
      wave) opts="plan done report prepare start next overlaps finish" ;;
      parallel) opts="plan strays overlaps merge merged cleanup" ;;
      scope) opts="read print issues filed link" ;;
      release) opts="check docs version build publish" ;;
      atlas) opts="scan report" ;;
    esac
  else
    case "$cmd $sub" in
      "check list") opts="--failed --exit-code" ;;
      check\ *) opts="--staged" ;;
      lint\ *) opts="go nix all --watch -w" ;;
      test\ *) opts="unit affected race all --run --count --verbose -r -n -v" ;;
      "gen pages")
        if [ "$COMP_CWORD" -eq 3 ]; then
          opts="--check --watch -w"
        else
          opts=""
        fi ;;
      gen\ *) opts="spec pages all --check" ;;
      "task init") opts="--feedback" ;;
      "task failures") opts="--exit-code --report" ;;
      "diff compute") opts="--fetch" ;;
      "review findings") opts="--clear --exit-code --json --task" ;;
      "task broken") opts="--task" ;;
      "worktree add") opts="--base" ;;
      "merge main") opts="--task" ;;
      "merge broken") opts="true false --task" ;;
      "merge settle") opts="true false" ;;
      "branch commit") opts="--issue --push" ;;
      "ticket read") opts="--wave" ;;
      "pr open") opts="--start" ;;
      "wave start") opts="--branch --scope --task" ;;
      "scope read") opts="--issue --dir" ;;
      "scope print" | "scope issues" | "scope filed" | "scope link") opts="--dir" ;;
      "issue create") opts="--area --type --related" ;;
      "issue fields") opts="--priority --effort" ;;
      "project read" | "project verdicts" | "project waves") opts="--dir" ;;
      "ci check" | "ci run") opts="--interval --timeout" ;;
      "release build") opts="linux darwin amd64 arm64" ;;
      "atlas scan") opts="--outputs" ;;
      "atlas report") opts="--out" ;;
    esac
  fi
  mapfile -t COMPREPLY < <(compgen -W "$opts" -- "$cur")
}
complete -F _looprail_dev looprail-dev
