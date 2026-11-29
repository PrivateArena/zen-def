//go:build race

package mime

// raceEnabled tells the performance tests that the race detector is inflating
// every measurement (measured on this box: Load 4.3ms -> 13.7ms, 10 000 Search
// calls 21ms -> 193ms).
const raceEnabled = true
