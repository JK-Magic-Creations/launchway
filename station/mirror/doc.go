// Package mirror is the Station's half of a push mirror: the handler of the items of kind git.mirror_push. The server queues an item
// for a mirror, and this handler asks the server what to push (the repository, where to read it, where to push it and which refs), reads
// the repository from the platform's Git server and pushes it to the mirror's address with force and prune, then reports an outcome and
// a short result code. Both credentials are references that this Station resolves in its own stores, and each goes only to its own
// address; the server never holds a value, and the result carries no message of the target's, only a code.
package mirror
