//go:build !race

package mime

// raceEnabled is false in a normal build, where the plan's absolute targets are
// asserted as written.
const raceEnabled = false
