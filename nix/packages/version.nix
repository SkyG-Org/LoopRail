# Versions look like YYYY.MM.DD-HHMMSS-<rev>, from the commit date and short rev, with
# -dirty for an uncommitted tree.
self:
let
  date = self.lastModifiedDate;
in
"${builtins.substring 0 4 date}.${builtins.substring 4 2 date}.${builtins.substring 6 2 date}-${builtins.substring 8 6 date}-${self.shortRev or self.dirtyShortRev or "dirty"}"
