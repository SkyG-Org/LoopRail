# The versions, from the commit's UTC date and short rev. stable is
# YYYY.M.D+<rev>, which only a CLI release is stamped with, and dev is
# YYYY.M.D-dev+<rev>, which every other CLI build is. An uncommitted tree's rev
# ends in -dirty. day is the bare YYYY.M.D, the label the website shows.
# python is the PEP 440 form of that date for a local build. A public Python
# release passes its own version into the dist derivation.
self:
let
  date = self.lastModifiedDate;
  # The month and the day lose a leading zero, which semver forbids.
  number = s: if builtins.substring 0 1 s == "0" then builtins.substring 1 1 s else s;
  day = "${builtins.substring 0 4 date}.${number (builtins.substring 4 2 date)}.${number (builtins.substring 6 2 date)}";
  rev = self.shortRev or self.dirtyShortRev or "dirty";
  # A PEP 440 local version rejects a hyphen, and a dirty rev ends in -dirty.
  pyRev = builtins.replaceStrings [ "-" ] [ "." ] rev;
  pyLocal = if rev == "dirty" then "dirty" else "g${pyRev}";
in
{
  inherit day;
  stable = "${day}+${rev}";
  dev = "${day}-dev+${rev}";
  python = "${day}.dev0+${pyLocal}";
}
