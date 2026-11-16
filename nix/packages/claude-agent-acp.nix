# Claude Code's ACP agent, as the devshell's tests and demos run it. Claude
# Code's default mode needs IS_SANDBOX when it runs as root, as it does in an
# nbot container. An API key would outrank the OAuth token.
{ pkgs }:
pkgs.writeShellScriptBin "claude-agent-acp" ''
  export IS_SANDBOX=1
  if [ -n "''${CLAUDE_CODE_OAUTH_TOKEN:-}" ]; then
    unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN
  fi
  exec ${pkgs.claude-agent-acp}/bin/claude-agent-acp "$@"
''
