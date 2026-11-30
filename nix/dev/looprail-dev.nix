# Lint, test and codegen commands for working on this repo.
#
# The launcher runs the main checkout's scripts on every call, so a change
# to them takes effect without re-entering the shell. LOOPRAIL_DEV_SRC picks
# another folder holding main.nu, or `store` for the copy built here. The
# launcher is looprail-dev-launcher.sh, with the store folder and nu filled in.
{ pkgs }:
pkgs.runCommand "looprail-dev" { nativeBuildInputs = [ pkgs.installShellFiles ]; } ''
  mkdir -p $out/share/looprail-dev
  cp ${./looprail-dev}/*.nu $out/share/looprail-dev/
  mkdir -p $out/bin
  substitute ${./looprail-dev-launcher.sh} $out/bin/looprail-dev \
    --subst-var-by store $out/share/looprail-dev \
    --subst-var-by nu ${pkgs.nushell}/bin/nu
  chmod 755 $out/bin/looprail-dev
  installShellCompletion --zsh ${./completions/_looprail-dev}
  installShellCompletion --bash --name looprail-dev ${./completions/looprail-dev.bash}
  install -Dm644 ${./completions/looprail-dev-completions.nu} $out/share/looprail-dev/completions.nu
''
