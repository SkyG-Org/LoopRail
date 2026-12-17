# The sdist root: python/ plus the repo license beside pyproject.toml.
{ pkgs, root }:
pkgs.runCommand "looprail-python-source" { } ''
  mkdir $out
  cp -R ${root}/python/. $out/
  cp ${root}/LICENSE $out/LICENSE
  chmod -R u+w $out
''
