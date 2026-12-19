// Package storageid proves that a root directory a part keeps its data on is the one the database recorded. A root is written by
// the part (a Git server's repositories, a blob placement's objects) and lives outside the database, so an empty volume mounted
// by mistake, a root restored from an old copy, or the root of another server would pass for "no data yet". The proof has two
// halves: a marker in the root (an id, the kind, the holder, the time, a format version, written with its file and directory
// flushed and never rewritten except by an operator's adopt), and a row of kernel.storage_roots with the same id.
//
// Verify is run when the holder starts and before it serves anything. It is small and generic: the root is reached through the Root
// interface (bytes of a marker, and whether anything is stored), so a Git storage and a blob placement use the same table.
package storageid
