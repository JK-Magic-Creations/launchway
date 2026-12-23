// Package stationrule is what the name of a pool of Stations and a capability label look like. It is the one place that says it: the
// identity part, the queue of station items and every reader of a file that asks for Stations hold a name to these. It imports the
// standard library only.
package stationrule

import "regexp"

// The patterns, for a reader that describes them (a schema) as well as for one that matches.
const (
	// PoolPattern is a pool's name: an address of lower-case letters, digits and dashes, at most MaxPool characters.
	PoolPattern = `^[a-z][a-z0-9-]{0,39}$`
	// LabelPattern is a capability label: lower-case letters, digits, dots, underscores, dashes and equals signs, beginning with a
	// letter or a digit, at most MaxLabel characters.
	LabelPattern = `^[a-z0-9][a-z0-9._=-]{0,62}$`
	// MaxPool and MaxLabel are the longest name and label.
	MaxPool  = 40
	MaxLabel = 63
)

var (
	pool  = regexp.MustCompile(PoolPattern)
	label = regexp.MustCompile(LabelPattern)
)

// Pool says whether text is a pool's name.
func Pool(text string) bool { return pool.MatchString(text) }

// Label says whether text is a capability label.
func Label(text string) bool { return label.MatchString(text) }
