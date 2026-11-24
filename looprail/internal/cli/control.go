package cli

import "time"

// ownerKillAfter is how long the process running a run has to end it after
// a kill from another process, before that process is killed itself, as the
// supervisor gives a child after SIGINT.
const ownerKillAfter = 10 * time.Second
