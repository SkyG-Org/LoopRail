def "nu-complete looprail-dev auto-fix" [] { [list all go nix go-format tidy toml-format generated nix-format] }
def "nu-complete looprail-dev lint" [] { [go nix all] }
def "nu-complete looprail-dev test" [] { [unit affected race all] }
def "nu-complete looprail-dev gen" [] { [spec pages all] }
def "nu-complete looprail-dev demo" [] { [home parallel foreach wave state] }
def "nu-complete looprail-dev check" [] { [all conflicts docs lrp go-format nix-format toml-format toml-lint vet staticcheck tidy parity generated format std mcp acp shell web tooling looprails nix-build security] }
def "nu-complete looprail-dev close-if" [] { [true false] }

export extern "looprail-dev" []
export extern "looprail-dev check" [
  name?: string@"nu-complete looprail-dev check"
  --staged
  --json
  --state
]
export extern "looprail-dev check list" []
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
  --json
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
export extern "looprail-dev branch" []
export extern "looprail-dev branch update-main" []
export extern "looprail-dev branch start" [
  --base: string
  --message: string
]
def "nu-complete looprail-dev remote branches" [] {
  ^git for-each-ref '--format=%(refname:lstrip=2)' refs/remotes | lines
}
export extern "looprail-dev diff" [
  remote_branch?: string@"nu-complete looprail-dev remote branches"
  --base: string
]
export extern "looprail-dev merge" []
export extern "looprail-dev merge start" [
  message?: string
  --remote: string
]
export extern "looprail-dev merge settle" [
  message: string
  conflicted: bool
  --remote: string
]
export extern "looprail-dev branch commit" [
  message: string
  --issue: int
  --push
]
export extern "looprail-dev worktree" []
export extern "looprail-dev worktree add" [
  branch: string
  root?: string
  --base: string
  --issue: int
  --title: string
]
export extern "looprail-dev scratch" []
export extern "looprail-dev worktree remove" [
  path: string
  --into: string
]
export extern "looprail-dev ticket" []
export extern "looprail-dev ticket read" [
  issue: int
  root?: string
  --base: string
  --prefix: string
  --reuse: string
]
export extern "looprail-dev ticket pr" [
  issue: int
]
export extern "looprail-dev pr" []
export extern "looprail-dev pr open" [
  issue: int
  title: string
  --base: string
  --empty
]
export extern "looprail-dev pr merge" [
  url: string
  --close: int
  --close-if: string@"nu-complete looprail-dev close-if"
]
export extern "looprail-dev pr scrap" [
  url: string
  --comment: string
]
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
  --parent: int
]
export extern "looprail-dev scope link" [
  source?: string
  --title: string
  --summary: string
  --parent: int
]
export extern "looprail-dev wave" []
export extern "looprail-dev wave open" [
  waves: string
  --base: string
]
export extern "looprail-dev wave report" [
  waves: string
  --base: string
]
export extern "looprail-dev wave close" [
  wave_issues: string
  waves: string
  --base: string
]
export extern "looprail-dev followup" []
export extern "looprail-dev followup list" [
  root?: string
]
export extern "looprail-dev followup check" [
  --sha: string
]
export extern "looprail-dev followup items" [
  answer: string
  --sha: string
]
export extern "looprail-dev followup close" [
  --sha: string
]
export extern "looprail-dev followup report" [
  --sha: string
]
export extern "looprail-dev planned" []
export extern "looprail-dev planned list" [
  root?: string
]
export extern "looprail-dev planned triage" [
  root?: string
  --checkout: string
  --sha: string
]
export extern "looprail-dev planned check" [
  ...tickets: int
  --summary: string
]
export extern "looprail-dev planned done" [
  ...tickets: int
]
export extern "looprail-dev release" []
export extern "looprail-dev release check" [
  since?: string
]
export extern "looprail-dev release docs" []
export extern "looprail-dev release build" []
export extern "looprail-dev release publish" [
  version: string
  dir: string
  notes: string
]
export extern "looprail-dev fix-main" []
export extern "looprail-dev fix-main status" [
  root?: string
]
export extern "looprail-dev fix-main check" [
  branch?: string
]
export extern "looprail-dev fix-main push" [
  worktree: string
  commit: string
  url?: string
]
export extern "looprail-dev fix-main report" []
export extern "looprail-dev decide" []
export extern "looprail-dev decide diff" [
  patch: path
]
export extern "looprail-dev decide review-diff" [
  patch: path
]
export extern "looprail-dev decide audit-slice" [
  patch: path
  ...files: string
]
export extern "looprail-dev decide audit" [
  --answer: string
  --confidence: number
]
export extern "looprail-dev decide docs" []
