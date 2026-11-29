# The checkout's scratch folder.
use shared.nu [root scratch-dir]

# Print the checkout's scratch folder, the folder looprail-dev keeps its temp files
# in, making it when it is not there. Export it as TMPDIR and GOTMPDIR for the
# commands you run outside looprail-dev, never /tmp, whose tmpfs fills up.
export def "main scratch" [] {
  let dir = scratch-dir (root)
  mkdir $dir
  $dir
}
