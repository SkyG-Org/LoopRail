# The local main branch, and commits on the current one.
use shared.nu *

# Commands for the local main branch and commits on the current one.
export def "main branch" [] { help main branch }

# Bring the local main branch up to origin/main, fast-forward only.
#
# Fetches main. When main is checked out here, it merges origin/main with
# --ff-only, which leaves unrelated uncommitted changes alone and fails rather
# than overwrite one; otherwise it moves the main ref. A local main with commits
# origin/main lacks fails either way.
export def "main branch update-main" [] {
  update-main
}

# Commit everything in the checkout with MESSAGE, when anything changed.
# With --issue, the message ends with " (#<issue>)". With --push, the branch
# is then pushed to its own name on origin, also when nothing was committed; on
# main it refuses before committing anything.
export def "main branch commit" [
  message: string # the commit message
  --issue: int # the issue the commit is for
  --push # push the branch afterwards
] {
  commit-all $message --issue=$issue --push=$push
}
