//go:build race

package hcore

// raceDetector: the tests run with -race, whose bookkeeping counts as allocated memory too.
const raceDetector = true
