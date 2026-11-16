# Lint, test and codegen commands for working on this repo.
{ pkgs }:
pkgs.runCommand "looprail-dev" { nativeBuildInputs = [ pkgs.installShellFiles ]; } ''
  install -Dm755 /dev/stdin $out/bin/looprail-dev <<'EOF'
  #!${pkgs.nushell}/bin/nu
  EOF
  cat ${./looprail-dev.nu} >> $out/bin/looprail-dev
  installShellCompletion --zsh ${./completions/_looprail-dev}
  installShellCompletion --bash --name looprail-dev ${./completions/looprail-dev.bash}
  install -Dm644 ${./completions/looprail-dev-completions.nu} $out/share/looprail-dev/completions.nu
''
