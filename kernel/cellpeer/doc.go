// Package cellpeer is how the servers of one cell prove to one another who they are when one asks another for something only it has.
//
// Cell peers are servers of the same program, with the same database and keyring, in the same trust zone; one of them holds what the
// others do not (the disk of the Git repositories), and they ask it. This is not the protocol of a role server that joined with a
// code: such a server has no database and no keyring, so it has none of these secrets, can be asked nothing this way, and keeps
// dialling out (docs/architecture/server-roles.md, ROLE-1).
//
// Each side shows a certificate and accepts only one made under the cell's peer key, which every server of the cell reads from the
// database and unwraps with the key provider (crypt.PurposePeer). The asking side and the answering side are signed by different
// authorities, so a certificate of one cannot stand for the other.
package cellpeer
