// Package openfeature is the server side of OpenFeature for Launchway's
// toggles and live settings: the evaluation of a flag as the OpenFeature
// Remote Evaluation Protocol (OFREP) answers it, and the compilation of a
// ruleset into the flag definitions flagd reads. It has no database and no
// HTTP; internal/api serves the routes and internal/configstore builds the
// ruleset an application's key may read.
//
// Any OpenFeature SDK points at Launchway in one of two ways: the OFREP
// provider (the SDK asks Launchway for each value, or for all of them) or the
// flagd provider in file or HTTP mode (the SDK downloads flag definitions
// and evaluates them itself). docs/guide/configuration-and-toggles.md shows
// both for each language.
package openfeature
