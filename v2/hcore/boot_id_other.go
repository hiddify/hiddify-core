//go:build !linux && !darwin && !windows

package hcore

// bootID names this run of the system; these do not tell. A variable for the tests.
var bootID = func() string { return "" }
