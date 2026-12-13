// Package blob keeps the bytes of the platform's objects (sources, artifacts, logs, packages, image layers, caches) in stores
// and the facts about them in the database, one Organization at a time. docs/architecture/blob is the design; this is the map.
//
// An object belongs to exactly one Organization. Its bytes are in a store under a key made of the Organization, the declared
// kind and an id this package generates; no caller supplies a path. Its metadata is a row of a walled table, written in the
// transaction that commits the upload. An upload is a session (created with a reservation of the Organization's quota, filled
// with parts, committed or abandoned); a session that nobody commits is cleaned by a job. An object is deleted in two steps, a
// tombstone and then, a job later, the removal of the bytes; a legal hold or a retention period stops either.
//
// The bytes of an object are encrypted before they reach a store, in chunks that each carry an authentication tag, with a key
// of the object that the kernel's key service derives from the Organization's data key (or, for content the uploader seals, from a
// root key only the uploader holds), and whose commitment the sealed object carries. Bulk bytes go
// straight between a client and a store by short-lived signed URLs when the store can sign and the bytes do not need the
// control plane's key; otherwise they pass through this package, with a bound on how many at a time.
package blob
