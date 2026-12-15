// Package role is the data plane of Git hosting: the repository data of the Organizations a Git server holds, and the smart HTTP
// transport that serves clone, fetch and push from it. It is the code of the Git server role (see docs/architecture/git), which
// runs inside the server process or on its own host, possibly on the customer's side.
//
// The package holds repository data and serves it; it decides nothing about who may. Every request is put to an Authorizer, which
// answers allow, deny or not found for an Organization, a repository id and an operation (read or write), and the answer for a
// caller who has not signed in is the same whether the repository is private or does not exist. A repository is stored by the id
// of its Organization and its own id, never by name, so a rename moves nothing on disk. After a push, a Notifier is told what Git
// reported of it (done, refused or unknown, with the commands acknowledged, refused or unknown); acknowledgment is not independent
// proof that a ref changed. A Gate, called before Git runs, is the place where later rules refuse a push by the names of its refs.
//
// A repository is served only if its configuration is the file this package writes and nothing in its directory sends Git elsewhere.
// Git is run only through a Runner, with an environment built here from a short fixed list, command-line settings that no
// repository's own configuration can override, no hooks of any kind and no inherited variable. A Runner starts the process, keeps it in its
// own process group and kills the whole group when its context ends. The package starts no process itself, and it is not given
// the kernel's process package: a module may import only the kernel's surface for modules. The server's wiring supplies the Runner.
package role
