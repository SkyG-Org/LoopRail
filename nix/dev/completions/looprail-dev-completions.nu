def "nu-complete looprail-dev auto-fix" [] { [list all go nix go-format tidy generated nix-format] }
def "nu-complete looprail-dev lint" [] { [go nix all] }
def "nu-complete looprail-dev test" [] { [unit affected race all] }
def "nu-complete looprail-dev gen" [] { [spec pages all] }
def "nu-complete looprail-dev demo" [] { [home parallel foreach wave state] }
def "nu-complete looprail-dev issue area" [] { [engine spec cli web mcp agents install telemetry docs repo-quality] }
def "nu-complete looprail-dev issue type" [] { [bug feature chore follow-up needs-scoping] }
def "nu-complete looprail-dev issue priority" [] { [Urgent High Medium Low] }
def "nu-complete looprail-dev issue effort" [] { [High Medium Low] }
def "nu-complete looprail-dev project status" [] { ["Follow Up" "Needs Scoping" "Ready for Work" "Planned Next (Simple)" "Planned Next (Complex)" Done] }

def "nu-complete looprail-dev check" [] { [all conflicts docs lrp go-format nix-format vet staticcheck tidy parity generated format std mcp acp shell web tooling nix-build security] }

export extern "looprail-dev" []
export extern "looprail-dev check" [
  name?: string@"nu-complete looprail-dev check"
  --staged
  --state
]
export extern "looprail-dev check list" [
  run?: bool
  --state
]
export extern "looprail-dev hook" []
export extern "looprail-dev hook pre-commit" []
export extern "looprail-dev hook pre-push" []
export extern "looprail-dev auto-fix" [
  target?: string@"nu-complete looprail-dev auto-fix"
]
export extern "looprail-dev lint" [
  target?: string@"nu-complete looprail-dev lint"
  --watch (-w)
]
export extern "looprail-dev test" [
  mode?: string@"nu-complete looprail-dev test"
  --run (-r): string
  --count (-n): int
  --verbose (-v)
  --state
  ...pkgs: string
]
export extern "looprail-dev gen" [
  what?: string@"nu-complete looprail-dev gen"
  --check
]
export extern "looprail-dev gen pages" [
  --check
  --watch (-w)
]
export extern "looprail-dev demo" [
  name?: string@"nu-complete looprail-dev demo"
]
export extern "looprail-dev diff" []
export extern "looprail-dev diff compute" [
  base?: string
  --fetch
]
export extern "looprail-dev task" []
export extern "looprail-dev task init" [
  --feedback: string
  --notes: string
]
export extern "looprail-dev task round" [
  --task: string
  --worktree: string
  --feedback: string
  --noted
]
export extern "looprail-dev task feedback" [
  name: string
]
export extern "looprail-dev task failures" [
  --exit-code
  --report
]
export extern "looprail-dev task broken" [
  --task: string
]
export extern "looprail-dev task blocked" []
export extern "looprail-dev review" []
export extern "looprail-dev review findings" [
  --clear
]
export extern "looprail-dev review must-fix" [
  ...findings: string
]
export extern "looprail-dev review feedback" [
  ...findings: string
]
export extern "looprail-dev review followup" [
  issue: int
  title: string
  pr: string
]
export extern "looprail-dev worktree" []
export extern "looprail-dev worktree add" [
  branch: string
  root?: path
  --base: string
]
export extern "looprail-dev worktree remove" [
  path: path
]
export extern "looprail-dev merge" []
export extern "looprail-dev merge main" [
  --task: string
]
export extern "looprail-dev merge broken" [
  conflicted: bool
  --task: string
]
export extern "looprail-dev merge commit" []
export extern "looprail-dev merge early" [
  message?: string
]
export extern "looprail-dev merge settle" [
  message: string
  conflicted: bool
]
export extern "looprail-dev branch" []
export extern "looprail-dev branch update-main" []
export extern "looprail-dev branch commit" [
  message: string
  --issue: int
  --push
]
export extern "looprail-dev branch push" []
export extern "looprail-dev branch land" []
export extern "looprail-dev ticket" []
export extern "looprail-dev ticket read" [
  issue: int
  root?: path
  --wave
]
export extern "looprail-dev issue" []
export extern "looprail-dev issue create" [
  title: string
  body: string
  --area: string@"nu-complete looprail-dev issue area"
  --type: string@"nu-complete looprail-dev issue type"
  --related: string
]
export extern "looprail-dev issue fields" [
  number: int
  --priority: string@"nu-complete looprail-dev issue priority"
  --effort: string@"nu-complete looprail-dev issue effort"
]
export extern "looprail-dev pr" []
export extern "looprail-dev pr open" [
  issue: int
  title: string
  --start
]
export extern "looprail-dev pr merge" [
  url: string
]
export extern "looprail-dev ci" []
export extern "looprail-dev ci check" [
  branch?: string
  root?: path
  --interval: duration
  --timeout: duration
]
export extern "looprail-dev ci diagnose" [
  branch: string
  worktree: path
]
export extern "looprail-dev ci pr-open" [
  branch: string
  worktree: path
]
export extern "looprail-dev ci run" [
  branch: string
  --interval: duration
  --timeout: duration
]
export extern "looprail-dev ci verdict" [
  problems: string
]
export extern "looprail-dev wave" []
export extern "looprail-dev wave plan" [
  waves: string
  root?: path
]
export extern "looprail-dev wave done" [
  waves: string
  wave: int
]
export extern "looprail-dev wave report" [
  waves: string
]
export extern "looprail-dev wave start" [
  base?: string
  root?: path
  ...waves: string
  --title: string
  --summary: string
  --branch: string
  --task: string
]
export extern "looprail-dev wave next" [
  worktree: path
  root?: path
  push_remote?: bool
]
export extern "looprail-dev wave overlaps" [
  wave: int
  ...entries: string
]
export extern "looprail-dev wave finish" [
  wave: int
]
export extern "looprail-dev wave more" []
export extern "looprail-dev parallel" []
export extern "looprail-dev parallel plan" [
  tasks: string
  branch: string
  root?: path
]
export extern "looprail-dev parallel strays" []
export extern "looprail-dev parallel overlaps" []
export extern "looprail-dev parallel merge" []
export extern "looprail-dev parallel merged" []
export extern "looprail-dev parallel cleanup" []
export extern "looprail-dev scope" []
export extern "looprail-dev scope read" [
  task?: string
  --issue: int
]
export extern "looprail-dev scope print" [
  source?: string
  --title: string
  --summary: string
  --record
]
export extern "looprail-dev scope issues" [
  source?: string
  --title: string
  --summary: string
]
export extern "looprail-dev scope filed" [
  key: string
  number: int
  url: string
]
export extern "looprail-dev scope link" [
  source?: string
  --title: string
  --summary: string
]
export extern "looprail-dev release" []
export extern "looprail-dev release check" [
  since?: string
]
export extern "looprail-dev release docs" []
export extern "looprail-dev release version" []
export extern "looprail-dev release build" [
  os: string
  arch: string
  version: string
]
export extern "looprail-dev release publish" [
  version: string
  notes: string
]
export extern "looprail-dev project" []
export extern "looprail-dev project set" [
  number: int
  status: string@"nu-complete looprail-dev project status"
]
export extern "looprail-dev project file" [
  number: int
  type: string@"nu-complete looprail-dev issue type"
]
export extern "looprail-dev project read" [
  ...statuses: string@"nu-complete looprail-dev project status"
]
export extern "looprail-dev project verdicts" [
  worktrees_root?: path
  --record
]
export extern "looprail-dev project waves" [
  worktrees_root?: path
  --record
]
export extern "looprail-dev project move" [
  number: int
  status: string@"nu-complete looprail-dev project status"
  comment: string
]
export extern "looprail-dev atlas" []
export extern "looprail-dev atlas scan" [
  languages?: string
  --outputs: path
]
export extern "looprail-dev atlas report" [
  state: path
  --out: path
]
