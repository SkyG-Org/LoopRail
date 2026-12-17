# The Python interpreters and tools the package, the shell and the checks share.
{ pkgs }:
{
  # Hatchling, build and pip on the default interpreter, so `python -m build`
  # works offline. python3.11 is the minimum the package declares.
  python = pkgs.python3.withPackages (ps: [ ps.hatchling ps.build ps.pip ]);
  python311 = pkgs.python311;
  ruff = pkgs.ruff;
  ty = pkgs.ty;
}
