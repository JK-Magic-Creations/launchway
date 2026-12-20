// Package pulls is the pure part of pull requests in the Git module: the pull request's record and what opening one takes,
// its state machine, the pick of reviewers, viewed marks, the regions of a conflicted file, and the replacing of the lines a
// suggestion names. It reads no repository and no database; the parts of the module that do (storage, the contract's
// handlers, Git access) hand it plain values and take plain values back, so every rule here is tested without either.
//
// The design this follows is docs/architecture/git/review.md.
package pulls
