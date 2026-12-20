// Package refs is how a pattern names refs: the one meaning of "refs/heads/release/*" for every part that matches a ref against a pattern
// (the rules of a repository's refs, the refs a secret may be given to), so no two parts can disagree about it. It has no database and
// no Git, and is on the surface of every module.
package refs
