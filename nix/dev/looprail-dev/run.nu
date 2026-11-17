# Running looprail built from this checkout.
use common.nu *

# Builds looprail from the checkout into .direnv/bin. Go's build cache makes an unchanged build quick.
def lr-bin [] {
  let bin = root | path join ".direnv" "bin" "looprail"
  mkdir ($bin | path dirname)
  ^go build -C (go-dir) -o $bin (go-packages (root) binary)
  $bin
}

# Build looprail from the code in this checkout, then run it with ARGS.
#
# It builds every time, so it always runs the code you have. The binary is kept
# in .direnv/bin, and it runs in your current directory.
# Flags for looprail go through as they are: looprail-dev run run --std tidy.toml
export def --wrapped "main run" [
  ...args: string # passed to looprail
] {
  let bin = lr-bin
  ^$bin ...$args
}

# Run a dummy looprail from the demo folder named in nix/dev/go-packages.toml in
# web mode, with looprail built from this checkout, to try the live page. NAME is
# home or parallel.
#
#   home      a smart-home pipeline: an agent gate with haiku splits "can we turn
#             the lights on in the kitchen?" into intent, action and device, a
#             shell step checks the device against the house's list, and a shell
#             step prints the Home Assistant call (1 haiku turn)
#   parallel  a haiku agent splits one request into six sub-asks, each runs
#             through two agent steps and a shell gate at once, and one gate
#             fails on purpose so a person has to answer (13 haiku turns)
#
# Both need claude-agent-acp. The run folder is a fresh temporary directory.
export def "main demo" [
  name: string = "home" # home or parallel
] {
  let file = match $name {
    "home" => "demo.toml"
    "parallel" => "parallel.toml"
    _ => { error make --unspanned { msg: $"unknown demo ($name): use home or parallel" } }
  }
  let bin = lr-bin
  let dir = ^mktemp -d -t looprail-demo.XXXXXX | str trim
  cd (go-dir | path join (go-packages (root) demo))
  ^$bin run --web --dir $dir $file
}
