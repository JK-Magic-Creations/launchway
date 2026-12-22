// Package registry is the container registry module: it serves the OCI distribution protocol at /v2/ so that the standard tools push
// and pull the images of an Organization, signed in with an access token.
//
// A repository's name is the whole path after the Organization in its address, /v2/{organization}/{name...}; the Project the
// repository lives in is a property of its record, so moving it breaks no pull. Everything a repository holds is found through the
// repository: a blob is shared between two only by a mount the caller may make. The bytes of blobs and manifests are objects of blob
// storage; the database holds what belongs where.
package registry
