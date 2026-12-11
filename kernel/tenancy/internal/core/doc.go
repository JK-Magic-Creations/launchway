// Package core is the tenancy part itself: the Cell, the Organization and Scope values that cannot be made outside it, the
// door (InOrg), global work, the lifecycle, the limits and the deletion sweep. It is internal so that nothing outside
// kernel/tenancy can reach it. Two packages offer it to the world, each with its own audience:
//
//   - kernel/tenancy is what a module may import: the door, the values it is handed, the errors it can meet.
//   - kernel/tenancy/admin is what only the kernel's request path, the jobs part, the wiring and the tests may import: every
//     function that can name an arbitrary Organization or change one. An architecture rule (tenancy-admin) keeps the list of
//     its importers pinned.
//
// The documentation of the door and of how a scope works is in kernel/tenancy.
package core
