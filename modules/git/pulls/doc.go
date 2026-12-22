// Package pulls is the pure part of pull requests in the Git module: what opening one takes and how a title is checked, the states of a
// pull request and its state machine. It reads no repository and no database; the parts of the module that do (storage, the contract's
// handlers, Git access) hand it plain values and take plain values back, so every rule here is tested without either.
//
// The design this follows is docs/architecture/git/review.md.
package pulls
