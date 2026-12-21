// Package refrule is the rules of a repository's refs and the judgement of a push against them, with no database and no Git: a rule
// names the refs it covers by a pattern of the full ref name and says what may be done to them (deleted, forced, pushed to directly,
// created), who may bypass it, and the module and the Git role each use this to judge, so the two cannot disagree about what a pattern
// means.
//
// A rule of the Organization and a rule of a repository are judged together, and a ref is held to the strictest of every rule that covers
// it: a repository can add a rule or make one of its own stricter, and no rule of a repository loosens a rule of the Organization. A
// bypass belongs to the rule that names it: a person who may bypass a rule of the repository has no bypass of a rule of the Organization.
package refrule
