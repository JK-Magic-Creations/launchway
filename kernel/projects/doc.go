// Package projects keeps the Projects of an Organization, the folders its resources are grouped in, and the register of those
// resources. docs/architecture/projects is the design; this is the map.
//
// A Project has a parent (none at the top), a name in the grammar of a slug and a path, the names from the top joined by '/'.
// Projects nest to a depth the Organization sets, below a ceiling the installation sets. Each row keeps its path as bytes and
// the ids of its ancestors, so everything below a Project is one range of an index and the ancestors of a resource are one
// read: a check of a right (package grants) asks one indexed question per ancestor, whatever the Organization holds.
//
// Every Organization has a default Project, whose id is derived from the Organization's id: it is made by the first write that
// needs it, and reads see it before then, so a solo developer never makes one. A rename or a move keeps the old path as an
// alias that leads to the Project until another Project takes the path. A Project is deleted only when it holds nothing, or,
// with recursive, together with the empty Projects below it in one recorded operation; it can be archived, which freezes it.
//
// A module's resource (a repository, a pipeline) lives in exactly one Project. The module declares the kind in its manifest and
// places, moves and removes its resources through Units, in its own unit of work; the kernel knows a resource by the module's
// id and its kind only. Every change is recorded in the Organization's ledger in the transaction that makes it.
package projects
