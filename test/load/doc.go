// Package load is the load test harness of Launchway (design doc 77, stage 0:
// measure before building). It drives a running server with many fake
// Stations that speak the real Station protocol but run nothing, and with
// runs started at a chosen rate, and it measures what the server does with
// that. It never changes the server; it only asks it and times the answers.
//
// The command is cmd/launchway-load. The way to run it is in
// docs/development/load-testing.md.
package load
