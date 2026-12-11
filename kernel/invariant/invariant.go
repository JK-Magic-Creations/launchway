// Package invariant is the one place that panics. It is for states the code has
// made impossible, such as a switch that covers every case of a closed set. It is
// not for errors: anything a caller or the outside world can cause is returned.
package invariant

// Broken panics because a state the code has ruled out has happened. The reason says
// what was ruled out, in plain words.
func Broken(reason string) {
	panic("invariant broken: " + reason)
}

// Require panics unless ok is true.
func Require(ok bool, reason string) {
	if !ok {
		Broken(reason)
	}
}
