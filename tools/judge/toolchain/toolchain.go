// Package toolchain gives the judge the Go release the base names, and nothing else.
//
// The release is the go line of the base's go.mod, and the base's tools/toolchain.pins says what it must be: the
// SHA-256 of the official archive and the hash of the extracted tree (TreeHash: the SHA-256 of the sorted lines
// "file hash  ./path" and "./path -> link target" of every file and link). The judge copies the host's Go into its
// own directory when the copy has the pinned tree hash, and otherwise unpacks the official archive from its cache
// when the archive has the pinned archive hash; anything else is refused. The judge fetches nothing. The copy is
// made read-only, mounted read-only into every gate, and hashed again after every gate.
package toolchain
