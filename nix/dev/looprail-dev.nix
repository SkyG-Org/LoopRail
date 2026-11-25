# Lint, test and codegen commands for working on this repo.
{ pkgs }:
pkgs.runCommand "looprail-dev" { nativeBuildInputs = [ pkgs.installShellFiles ]; } ''
  mkdir -p $out/share/looprail-dev
  cp ${./looprail-dev}/*.nu ${./looprail-dev}/*.html $out/share/looprail-dev/
  install -Dm755 /dev/stdin $out/bin/looprail-dev <<EOF
  #!/bin/sh
  exec ${pkgs.nushell}/bin/nu --no-config-file $out/share/looprail-dev/main.nu "\$@"
  EOF
  installShellCompletion --zsh ${./completions/_looprail-dev}
  installShellCompletion --bash --name looprail-dev ${./completions/looprail-dev.bash}
  install -Dm644 ${./completions/looprail-dev-completions.nu} $out/share/looprail-dev/completions.nu
''
