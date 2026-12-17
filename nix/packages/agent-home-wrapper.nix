# Helper for agent CLIs and ACP servers that ignore config-dir env vars and
# always read $HOME (Antigravity, Command Code). Wraps a binary so it keeps
# its login and state in <main-checkout>/.agent-subs/<subdir> (shared across
# git worktrees), while keeping Git's real global config. Set
# USE_GLOBAL_SUBSCRIPTIONS=1 (or true/yes/on) in the environment or
# <main-checkout>/.env to bypass isolation and use the real $HOME.
{ pkgs }:
let
  # Resolve the main checkout root (shared across linked git worktrees) and
  # check whether USE_GLOBAL_SUBSCRIPTIONS is enabled in the environment or
  # <root>/.env.
  preamble = ''
    _agent_subs_common_dir="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
    if [ -n "$_agent_subs_common_dir" ] && [ "$(basename "$_agent_subs_common_dir")" = ".git" ]; then
      _agent_subs_root="$(dirname "$_agent_subs_common_dir")"
    else
      _agent_subs_root="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
    fi
    _agent_subs_use_global=""
    if [ -n "''${USE_GLOBAL_SUBSCRIPTIONS+x}" ]; then
      _agent_subs_use_global="''${USE_GLOBAL_SUBSCRIPTIONS}"
    elif [ -f "$_agent_subs_root/.env" ]; then
      while IFS= read -r _agent_subs_line || [ -n "$_agent_subs_line" ]; do
        _agent_subs_line="''${_agent_subs_line%$'\r'}"
        if [[ "$_agent_subs_line" =~ ^[[:space:]]*(export[[:space:]]+)?USE_GLOBAL_SUBSCRIPTIONS[[:space:]]*=(.*)$ ]]; then
          _agent_subs_val="''${BASH_REMATCH[2]}"
          _agent_subs_val="''${_agent_subs_val#"''${_agent_subs_val%%[![:space:]]*}"}"
          _agent_subs_val="''${_agent_subs_val%"''${_agent_subs_val##*[![:space:]]}"}"
          if [[ "$_agent_subs_val" =~ ^\"(.*)\"$ || "$_agent_subs_val" =~ ^\'(.*)\'$ ]]; then
            _agent_subs_val="''${BASH_REMATCH[1]}"
          else
            _agent_subs_val="''${_agent_subs_val%%#*}"
            _agent_subs_val="''${_agent_subs_val%"''${_agent_subs_val##*[![:space:]]}"}"
          fi
          _agent_subs_use_global="$_agent_subs_val"
        fi
      done < "$_agent_subs_root/.env"
    fi
    _agent_subs_global=0
    case "''${_agent_subs_use_global,,}" in
      1|true|yes|on) _agent_subs_global=1 ;;
    esac
  '';

  wrapBin = { name, bin, subdir }:
    pkgs.writeShellScriptBin name ''
      ${preamble}
      if [ "$_agent_subs_global" -eq 0 ]; then
        _agent_subs_dir="''${AGENT_SUBS_DIR:-$_agent_subs_root/.agent-subs}/${subdir}"
        mkdir -p "$_agent_subs_dir"
        export GIT_CONFIG_GLOBAL="''${GIT_CONFIG_GLOBAL:-$HOME/.gitconfig}"
        export HOME="$_agent_subs_dir"
      fi
      exec ${bin} "$@"
    '';

  wrapPackageBins = { name, pkg, subdir }:
    pkgs.runCommand "${name}-agent-subs" { } ''
            mkdir -p "$out/bin"
            for target in ${pkg}/bin/*; do
              [ -e "$target" ] || continue
              bin_name="$(basename "$target")"
              {
                printf '#!%s\n' ${pkgs.lib.escapeShellArg pkgs.runtimeShell}
                cat <<'EOF'
      ${preamble}
      if [ "$_agent_subs_global" -eq 0 ]; then
        _agent_subs_dir="''${AGENT_SUBS_DIR:-$_agent_subs_root/.agent-subs}/${subdir}"
        mkdir -p "$_agent_subs_dir"
        export GIT_CONFIG_GLOBAL="''${GIT_CONFIG_GLOBAL:-$HOME/.gitconfig}"
        export HOME="$_agent_subs_dir"
      fi
      EOF
                printf 'exec %q "$@"\n' "$target"
              } > "$out/bin/$bin_name"
              chmod +x "$out/bin/$bin_name"
            done
    '';
in
{
  inherit preamble wrapBin wrapPackageBins;
}
