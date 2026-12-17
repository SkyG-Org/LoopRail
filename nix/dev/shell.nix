# The development shell `nix develop` opens, for one system.
{ nixpkgs, system, looprail, looprailDev }:
let
  pkgs = nixpkgs.legacyPackages.${system};
  pythonTools = import ../packages/python-tools.nix { inherit pkgs; };
  # Claude Code, Command Code and Antigravity are unfree; allow only them.
  unfreePkgs = import nixpkgs {
    inherit system;
    config.allowUnfreePredicate = pkg: builtins.elem (nixpkgs.lib.getName pkg) [
      "claude-code"
      "command-code"
      "antigravity-cli"
      "antigravity-acp"
    ];
  };
  agentHomeWrapper = import ../packages/agent-home-wrapper.nix { inherit pkgs; };
  claudeAgentAcp = import ../packages/claude-agent-acp.nix { pkgs = unfreePkgs; };
  antigravity = import ../packages/antigravity.nix { pkgs = unfreePkgs; };
  staticcheck = import ../packages/staticcheck.nix { inherit pkgs; };
  piAcp = import ../packages/pi-acp.nix { inherit pkgs; };
  commandCode = import ../packages/command-code.nix { pkgs = unfreePkgs; };
  # Each test's headless Chromium stays off the desktop's session bus: thousands
  # of launches leak memory in xdg-desktop-portal (flatpak/xdg-desktop-portal#1416).
  chromium = pkgs.symlinkJoin {
    name = "chromium";
    paths = [ pkgs.chromium ];
    nativeBuildInputs = [ pkgs.makeWrapper ];
    postBuild = "wrapProgram $out/bin/chromium --set DBUS_SESSION_BUS_ADDRESS disabled:";
  };
in
pkgs.mkShell {
  packages = with pkgs; [
    (import ../packages/go.nix { inherit pkgs; })
    gopls
    gotools
    staticcheck
    # The security check: dependency vulnerabilities and committed secrets.
    govulncheck
    gitleaks
    delve
    git
    gh
    nixpkgs-fmt
    tombi
    looprail
    looprailDev
    # The nushell looprail-dev runs on, so `nu` and the tooling check match it.
    nushell
    # The completion tests source looprail's scripts in zsh and fish, as in
    # bash and nushell (internal/cli/completion_shell_test.go).
    zsh
    fish
    # The repo's looprail gates read $LOOPRAIL_STATE with jq.
    jq
    # Agent CLIs and ACP harnesses. Logins stay isolated in
    # <main-checkout>/.agent-subs/<agent> unless USE_GLOBAL_SUBSCRIPTIONS is
    # set in the environment or .env. grok and goose stay out of the shell:
    # docs/contributing/checks.md lists them.
    unfreePkgs.claude-code
    claudeAgentAcp
    codex
    codex-acp
    antigravity
    # pi-acp runs pi with Command Code's provider; cmd's `cmd acp` is the
    # harness the repo's operators run on.
    piAcp
    commandCode
    # looprail's pi extension is type-checked against this pi's declarations.
    pi-coding-agent
    typescript
    # Lints the pages' TypeScript (looprail/internal/front/biome.json), in
    # render's TestPageScriptsLint: one binary, no node_modules, no network.
    biome
    # The pi extension's log readers run under node in its tests.
    nodejs
    # Python 3.11 and the default interpreter, plus the build, lint and type
    # checkers. The package derivations import python-tools.nix for the same ones.
    pythonTools.python
    pythonTools.python311
    pythonTools.ruff
    pythonTools.ty
  ] ++ lib.optionals stdenv.hostPlatform.isLinux [
    # The web check exercises the static and live pages in headless Chromium.
    chromium
    # The notifier's integration test starts a private session bus.
    dbus
  ];
  # zsh and bash find looprail-dev's completions through these. A zsh that
  # already ran compinit needs `compinit` run again after entering the shell.
  # zsh never exports FPATH, so it is usually empty here. Exporting only
  # looprail-dev's dir would replace zsh's whole fpath (losing _main_complete),
  # so start from the default fpath of the zsh on PATH.
  shellHook = ''
    if [ -z "''${FPATH:-}" ] && command -v zsh >/dev/null 2>&1; then
      FPATH="$(env -u FPATH zsh -fc 'print -r -- $FPATH')"
    fi
    export FPATH="${looprailDev}/share/zsh/site-functions''${FPATH:+:$FPATH}"
    export XDG_DATA_DIRS="${looprailDev}/share''${XDG_DATA_DIRS:+:$XDG_DATA_DIRS}"
    # Keep agent logins and subscriptions in <main-checkout>/.agent-subs/<agent>
    # (shared across linked git worktrees) so this checkout never touches $HOME.
    # Set USE_GLOBAL_SUBSCRIPTIONS=1 (or true/yes/on) in the environment or
    # <main-checkout>/.env to bypass isolation and use global subscriptions.
    ${agentHomeWrapper.preamble}
    if [ "$_agent_subs_global" -eq 1 ]; then
      export USE_GLOBAL_SUBSCRIPTIONS="$_agent_subs_use_global"
      case "''${AGENT_SUBS_DIR:-}" in
        "$_agent_subs_root/.agent-subs"|"$_agent_subs_root/.agent-subs/"*) unset AGENT_SUBS_DIR ;;
      esac
      case "''${CLAUDE_CONFIG_DIR:-}" in
        "$_agent_subs_root/.agent-subs"|"$_agent_subs_root/.agent-subs/"*) unset CLAUDE_CONFIG_DIR ;;
      esac
      case "''${CODEX_HOME:-}" in
        "$_agent_subs_root/.agent-subs"|"$_agent_subs_root/.agent-subs/"*) unset CODEX_HOME ;;
      esac
    else
      export AGENT_SUBS_DIR="$_agent_subs_root/.agent-subs"
      export CLAUDE_CONFIG_DIR="$AGENT_SUBS_DIR/claude"
      export CODEX_HOME="$AGENT_SUBS_DIR/codex"
      mkdir -p "$CLAUDE_CONFIG_DIR" "$CODEX_HOME" "$AGENT_SUBS_DIR/antigravity" "$AGENT_SUBS_DIR/commandcode"
      if [ -z "''${CI:-}" ] && [ ! -e "$CLAUDE_CONFIG_DIR/.credentials.json" ] && [ ! -e "$CLAUDE_CONFIG_DIR/.claude.json" ]; then
        echo "note: no Claude login in $CLAUDE_CONFIG_DIR yet; run 'claude' and /login once (or set USE_GLOBAL_SUBSCRIPTIONS=1 in .env)." >&2
      fi
    fi
    unset _agent_subs_common_dir _agent_subs_root _agent_subs_use_global _agent_subs_line _agent_subs_val _agent_subs_global
    # Register the repo's Git hooks (.githooks, docs/contributing/checks.md) when the shell
    # is entered inside a checkout of this repo. The path is relative, so each
    # worktree runs its own branch's hooks. An absolute path to this repo's
    # .githooks, the main checkout's or a worktree's, is the same hooks spelled
    # so every worktree would run the main checkout's. Rewrite that to the
    # relative path. Leave a hooksPath that points somewhere else alone.
    if looprail_top="$(git rev-parse --show-toplevel 2>/dev/null)" \
      && [ -x "$looprail_top/.githooks/pre-commit" ] \
      && [ -f "$looprail_top/nix/dev/looprail-dev/hook.nu" ]; then
      looprail_hooks="$(git -C "$looprail_top" config --get core.hooksPath || true)"
      looprail_hooks="''${looprail_hooks%/}"
      case "$looprail_hooks" in
        ""|.githooks|./.githooks) ;;
        *)
          if [ "$(basename "$looprail_hooks")" = .githooks ] \
            && [ -x "$looprail_hooks/pre-commit" ]; then
            looprail_here="$(git -C "$looprail_top" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
            looprail_there="$(git -C "$looprail_hooks" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
            if [ -n "$looprail_here" ] && [ "$looprail_here" = "$looprail_there" ]; then
              looprail_hooks=
            fi
            unset looprail_here looprail_there
          fi
          ;;
      esac
      if [ -z "$looprail_hooks" ] || [ "$looprail_hooks" = ./.githooks ]; then
        git -C "$looprail_top" config core.hooksPath .githooks
        echo "Registered the Git hooks in .githooks (core.hooksPath); see docs/contributing/checks.md." >&2
      elif [ "$looprail_hooks" != .githooks ]; then
        echo "core.hooksPath is $looprail_hooks, so the hooks in .githooks are not registered; see docs/contributing/checks.md." >&2
      fi
      unset looprail_hooks
    fi
    unset looprail_top
  '';
}
