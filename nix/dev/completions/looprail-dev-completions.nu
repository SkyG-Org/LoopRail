def "nu-complete looprail-dev lint" [] { [go nix all] }
def "nu-complete looprail-dev test" [] { [unit affected race all] }
def "nu-complete looprail-dev gen" [] { [spec pages all] }
def "nu-complete looprail-dev demo" [] { [home parallel] }

def "nu-complete looprail-dev check" [] { [all go-format nix-format vet staticcheck tidy generated format std mcp acp shell tooling nix-build] }

export extern "looprail-dev" []
export extern "looprail-dev list-checks" [
  --failed
  --exit-code
]
export extern "looprail-dev task-init" [
  task: string
  --feedback: string
]
export extern "looprail-dev diff-compute" [
  base?: string
]
export extern "looprail-dev review-findings" [
  --clear
  --exit-code
]
export extern "looprail-dev check" [
  name?: string@"nu-complete looprail-dev check"
  --staged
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
  ...pkgs: string
]
export extern "looprail-dev gen" [
  what?: string@"nu-complete looprail-dev gen"
  --check
]
export extern "looprail-dev demo" [
  name?: string@"nu-complete looprail-dev demo"
]
