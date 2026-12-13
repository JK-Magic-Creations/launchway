// Package module defines what a module is: the interface a module implements, the manifest it declares, and the kit the kernel
// gives it when it starts.
//
// A module is a part of the product built on the kernel. It says everything it brings in its Manifest, as plain data the kernel
// reads before anything runs: its name, the modules it needs, its migrations and the part of the API contract it owns, the kinds
// of entry it records, the kinds of job and of stored object it has, its settings, the tables of its own it keeps as bookkeeping,
// its part in the deletion of an Organization and the names of its health checks. Load checks every manifest and the set of them
// (Load); Set.Start then starts each module in a fixed order with a Kit through which it binds the handlers of what it declared.
// The server does not start when a declared operation, kind of job or health check has no handler, or a handler was bound for
// something not declared.
//
// What a module is given at work is a unit of work (kernel/work), never the Organization's scope: the API door, the stream door
// and the jobs server make the unit, and the module's handlers take it.
package module
