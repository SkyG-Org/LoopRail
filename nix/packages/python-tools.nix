# The Python interpreters and tools the package, the shell and the checks share.
{ pkgs }:
{
  # Hatchling, build and pip on the default interpreter, so `python -m build`
  # works offline, and pydantic, the package's one runtime dependency, so the
  # checks import the Looprail model. python3.11 is the minimum the package
  # declares, and its tests run there too.
  python = pkgs.python3.withPackages (ps: [ ps.hatchling ps.build ps.pip ps.pydantic ]);
  # nixpkgs tests pydantic with a numpy that needs Python 3.12, so 3.11 takes
  # the same pydantic without its test suite.
  python311 = pkgs.python311.withPackages (ps: [
    (ps.pydantic.overridePythonAttrs { doCheck = false; })
  ]);
  ruff = pkgs.ruff;
  ty = pkgs.ty;
}
