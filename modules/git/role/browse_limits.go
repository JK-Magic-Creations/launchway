package role

import "time"

// BrowseLimits bound the read operations (refs, commits, trees, files, comparisons, blame). Every read is a Git process that runs under
// a time and an output bound, takes a slot of its own and then one of the slots the fetches and pushes share, so reads can fill their
// own share of the server but never every slot.
type BrowseLimits struct {
	// Timeout is how long one Git command of a read may run, and Total how long the whole read may take, whatever the number of its
	// commands. Defaults 10 seconds each.
	Timeout, Total time.Duration
	// MaxAnswer is the most the answer of one read may come to once it is written as JSON. Default 4 MiB.
	MaxAnswer int64
	// MaxOutput is the most one Git command of a read may write before it is cut. Default 8 MiB.
	MaxOutput int64
	// MaxConcurrent is how many reads run at once, MaxPerCaller one caller's share of them and MaxPerOrg one Organization's. A page of
	// the repository view asks for about six reads at once, so one caller may hold 6; an Organization may hold at least as many and
	// up to half of the reads, so one Organization never takes every slot. Defaults: a quarter of the server's concurrent requests
	// (at least 6), 6 and half of MaxConcurrent (at least 6).
	MaxConcurrent, MaxPerCaller, MaxPerOrg int
	// MaxPending is how many reads may wait for a slot at once. Default four times MaxConcurrent.
	MaxPending int
	// QueueWait is how long a read waits for a free slot, well below the time the database waits for a connection. Default 1 second.
	QueueWait time.Duration
	// MaxBlob is the most of a file a read returns, in bytes. Default 512 KiB. MaxPatch is the most of one file's patch. Default 256 KiB.
	MaxBlob, MaxPatch int64
	// MaxRaw is the largest file that is downloaded as it is. Default 16 MiB.
	MaxRaw int64
	// MaxArchive is the most the files of a snapshot of a ref may come to, before compression. Default 512 MiB. ArchiveTotal is the
	// time making one may take. Default 5 minutes.
	MaxArchive   int64
	ArchiveTotal time.Duration
	// MaxFiles is the most changed files a commit or a comparison lists. Default 300. MaxCompareCommits is the most commits a comparison
	// lists. Default 250. MaxTreeEntries is the most entries a directory lists. Default 5000.
	MaxFiles, MaxCompareCommits, MaxTreeEntries int
	// MaxCount is how many commits a count of ahead and behind looks at before it says "at least". Default 1000.
	MaxCount int
	// MaxSkip is how deep into a log a page may start. Default 50000.
	MaxSkip int
	// MaxBlameBytes is the largest file that is blamed and MaxBlameLines the most lines one blame gives. Defaults 1 MiB and 500.
	MaxBlameBytes int64
	MaxBlameLines int
	// CountBudget is the time a page of refs may spend counting ahead and behind, after which the rest are not counted. Default 5 seconds.
	CountBudget time.Duration
	// LastBudget is the time the last commit of the entries of a directory may take to find, and LastWalk the most commits it looks at.
	// Defaults 6 seconds and 4000.
	LastBudget time.Duration
	LastWalk   int
}

func (b BrowseLimits) withDefaults(maxConcurrent int) BrowseLimits {
	b.Timeout = orDuration(b.Timeout, 10*time.Second)
	b.Total = orDuration(b.Total, 10*time.Second)
	b.QueueWait = orDuration(b.QueueWait, time.Second)
	b.CountBudget = orDuration(b.CountBudget, 5*time.Second)
	b.LastBudget = orDuration(b.LastBudget, 6*time.Second)
	b.MaxOutput = orBytes(b.MaxOutput, 8<<20)
	b.MaxBlob = orBytes(b.MaxBlob, 512<<10)
	b.MaxRaw = orBytes(b.MaxRaw, 16<<20)
	b.MaxArchive = orBytes(b.MaxArchive, 512<<20)
	b.ArchiveTotal = orDuration(b.ArchiveTotal, 5*time.Minute)
	b.MaxPatch = orBytes(b.MaxPatch, 256<<10)
	b.MaxBlameBytes = orBytes(b.MaxBlameBytes, 1<<20)
	b.MaxAnswer = orBytes(b.MaxAnswer, 4<<20)
	b.MaxPerCaller = orInt(b.MaxPerCaller, 6)
	b.MaxConcurrent = orInt(b.MaxConcurrent, max(b.MaxPerCaller, maxConcurrent/4))
	b.MaxPerOrg = orInt(b.MaxPerOrg, max(b.MaxPerCaller, b.MaxConcurrent/2))
	b.MaxPending = orInt(b.MaxPending, 4*b.MaxConcurrent)
	b.MaxFiles = orInt(b.MaxFiles, 300)
	b.MaxCompareCommits = orInt(b.MaxCompareCommits, 250)
	b.MaxTreeEntries = orInt(b.MaxTreeEntries, 5000)
	b.MaxCount = orInt(b.MaxCount, 1000)
	b.MaxSkip = orInt(b.MaxSkip, 50000)
	b.MaxBlameLines = orInt(b.MaxBlameLines, 500)
	b.LastWalk = orInt(b.LastWalk, 4000)
	return b
}

func orInt(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}
