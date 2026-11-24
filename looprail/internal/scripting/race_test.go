//go:build race

package scripting

// raceSlowdown scales the time budgets of the tests: the race detector runs
// code 2 to 20 times slower.
const raceSlowdown = 10
