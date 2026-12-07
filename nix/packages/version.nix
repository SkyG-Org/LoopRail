# The versions, from the commit's UTC date and short rev, as semver: stable is
# YYYY.M.D+<rev>, which only a release is stamped with, and dev is
# YYYY.M.D-dev+<rev>, which every other build is. An uncommitted tree's rev ends
# in -dirty. day is the bare YYYY.M.D, the label the website shows.
self:
let
  date = self.lastModifiedDate;
  # The month and the day lose a leading zero, which semver forbids.
  number = s: if builtins.substring 0 1 s == "0" then builtins.substring 1 1 s else s;
  day = "${builtins.substring 0 4 date}.${number (builtins.substring 4 2 date)}.${number (builtins.substring 6 2 date)}";
  rev = self.shortRev or self.dirtyShortRev or "dirty";
in
{
  inherit day;
  stable = "${day}+${rev}";
  dev = "${day}-dev+${rev}";
}
