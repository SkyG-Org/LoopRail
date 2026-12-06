{ pkgs, version }:
let
  schema = ../../looprail/looprail.schema.json;
  schemaName = baseNameOf (builtins.fromJSON (builtins.readFile schema))."$id";
in
# The pages are static files under site/: nothing is generated or compiled
  # here. The landing page is the site's index, and the docs and the frozen
  # guide it links into are served beside it. The build changes only the
  # version: the docs and the guide each hold @@LOOPRAIL_VERSION@@ once, and
  # version, which flake.nix sets, replaces it. The downloads are not here: the
  # page and install.sh fetch them from the latest GitHub release.
pkgs.runCommandLocal "looprail-site" { } ''
  mkdir -p "$out/docs" "$out/guide"
  cp ${../../site/index.html} "$out/index.html"
  substitute ${../../site/docs.html} "$out/docs/index.html" --replace-fail @@LOOPRAIL_VERSION@@ "${version}"
  substitute ${../../site/guide.html} "$out/guide/index.html" --replace-fail @@LOOPRAIL_VERSION@@ "${version}"
  cp ${./install.sh} "$out/install.sh"
  cp ${schema} "$out/${schemaName}"
  if grep -rlF @@LOOPRAIL_VERSION@@ "$out"; then
    echo "The site still holds @@LOOPRAIL_VERSION@@ in the files above" >&2
    exit 1
  fi
''
