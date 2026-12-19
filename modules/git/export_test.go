package git

// DiskQueue is the queue a Hosting that keeps repositories on disk is given, for the tests of the records of the module.
type DiskQueue = diskQueue

// KeepOnDisk gives the Hosting a disk and a queue to make its jobs in, as the module has once the server starts it with a disk.
func (h *Hosting) KeepOnDisk(d Disk, q DiskQueue) { h.disk, h.jobs = d, q }
