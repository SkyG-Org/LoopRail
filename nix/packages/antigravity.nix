# Antigravity CLI (agy) and its ACP server (agy_acp_server) keep login and
# state in $HOME/.gemini with no config-dir override variable. Wrap both so
# they use <main-checkout>/.agent-subs/antigravity unless
# USE_GLOBAL_SUBSCRIPTIONS is enabled.
{ pkgs }:
let
  helper = import ./agent-home-wrapper.nix { inherit pkgs; };
in
pkgs.symlinkJoin {
  name = "antigravity";
  paths = [
    (helper.wrapBin {
      name = "agy";
      bin = "${pkgs.antigravity-cli}/bin/agy";
      subdir = "antigravity";
    })
    (helper.wrapBin {
      name = "agy_acp_server";
      bin = "${pkgs.antigravity-acp}/bin/agy_acp_server";
      subdir = "antigravity";
    })
  ];
}
