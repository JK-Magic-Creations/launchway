// Package git is the Git hosting module: the repositories an Organization keeps on the platform. This first part holds the
// repository record (its name and old names, visibility, default branch, archived mark and trash), its operations in the
// contract, its entries in the ledger and its part in the deletion of an Organization. The storage of repository data and the
// push and fetch path are not built yet.
//
// A repository's name is the last segment of its address, /{organization}/{repository}.git, unique among the live repositories
// of its Organization in any case. Every function that works for an Organization takes the unit of work the kernel made for it,
// and every change is recorded in the same transaction.
package git
