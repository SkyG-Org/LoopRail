# looprail for one system: it runs on laptops too, so flake.nix calls this for
# each system it builds for.
{ nixpkgs, src, version, vendorHash }:
system:
let
  p = nixpkgs.legacyPackages.${system};
in
p.buildGoModule.override { go = import ./go.nix { pkgs = p; }; } {
  pname = "looprail";
  inherit version vendorHash src;
  ldflags = [ "-X main.version=${version}" ];
  subPackages = [ "cmd/looprail" ];
  # Static, so one binary runs on any Linux.
  env.CGO_ENABLED = "0";
  doCheck = false;
  # The pages' TypeScript compiles before the Go that embeds it: Git does
  # not track the compiled scripts, so the source has none. The release and
  # the site build inherit the step.
  postConfigure = ''
    go generate ./...
  '';
  # tsc for go generate, and the completion scripts, as looprail completion
  # prints them. The nushell script goes in share/nushell/vendor/autoload,
  # which nushell sources at startup.
  nativeBuildInputs = [ p.typescript p.installShellFiles ];
  postInstall = ''
    installShellCompletion --cmd looprail \
      --bash <($out/bin/looprail completion bash) \
      --zsh <($out/bin/looprail completion zsh) \
      --fish <($out/bin/looprail completion fish) \
      --nushell <($out/bin/looprail completion nushell)
  '';
  meta.mainProgram = "looprail";
}
