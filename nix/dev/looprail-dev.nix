# Lint, test and codegen commands for working on this repo.
#
# The launcher runs the main checkout's scripts on every call, so a change
# to them takes effect without re-entering the shell. LOOPRAIL_DEV_SRC picks
# another folder holding main.nu, or `store` for the copy built here. The
# launcher is looprail-dev-launcher.sh, with the store folder and nu filled in.
#
# The bash, zsh, fish and nushell completions are generated here, by cli.nu,
# from the commands' own signatures, so a new command or flag completes with
# no file to update. Sourcing main.nu runs git, which finds no checkout here.
{ pkgs }:
pkgs.runCommand "looprail-dev"
{
  nativeBuildInputs = [ pkgs.installShellFiles pkgs.nushell pkgs.git ];
} ''
  mkdir -p $out/share/looprail-dev
  cp ${./looprail-dev}/*.nu $out/share/looprail-dev/
  mkdir -p $out/bin
  substitute ${./looprail-dev-launcher.sh} $out/bin/looprail-dev \
    --subst-var-by store $out/share/looprail-dev \
    --subst-var-by nu ${pkgs.nushell}/bin/nu
  chmod 755 $out/bin/looprail-dev
  for shell in bash zsh fish nu; do
    nu --no-config-file -c "source '$out/share/looprail-dev/main.nu'; looprail-dev-completions $shell" > completions.$shell
  done
  installShellCompletion --bash --name looprail-dev completions.bash
  installShellCompletion --zsh --name _looprail-dev completions.zsh
  installShellCompletion --fish --name looprail-dev.fish completions.fish
  install -Dm644 completions.nu $out/share/looprail-dev/completions.nu
''
