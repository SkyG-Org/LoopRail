//go:build !race

package scripting

// raceSlowdown scales the time budgets of the tests, which a build without
// the race detector keeps as they are.
const raceSlowdown = 1
