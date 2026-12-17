//go:build !race

package format

// raceEnabled: the tests run with -race (much slower), for time limits.
const raceEnabled = false
