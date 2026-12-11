// Package tenancy is the kernel part that knows which Organization a piece of work belongs to and which cell it runs in. It owns the one database handle that carries the Organization, so no statement can run without one.
package tenancy
