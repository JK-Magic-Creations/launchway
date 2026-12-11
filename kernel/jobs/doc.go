// Package jobs is the kernel part for background work. It is the only place a goroutine may be started: everything that happens outside a request goes through its queue.
package jobs
