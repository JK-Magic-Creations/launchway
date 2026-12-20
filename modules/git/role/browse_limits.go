package role

import "time"

// BrowseLimits bound the read operations (refs, commits, trees, files, comparisons, blame). Every read is a Git process that runs under
// a time and an output bound, takes a slot of its own and then one of the slots the fetches and pushes share, so reads can fill their
// own share of the server but never every slot.
type BrowseLimits struct {
	// Timeout is how long one Git command of a read may run. Default 10 seconds.
	Timeout time.Duration
	// MaxOutput is the most one Git command of a read may write before it is cut. Default 8 MiB.
	MaxOutput int64
	// MaxConcurrent is how many reads run at once, and MaxPerCaller one caller's share of them. Defaults a quarter of the server's
	// concurrent requests (at least 1) and 2.
	MaxConcurrent, MaxPerCaller int
	// QueueWait is how long a read waits for a free slot. Default 2 seconds.
	QueueWait time.Duration
	// MaxBlob is the most of a file a read returns, in bytes. Default 512 KiB. MaxPatch is the most of one file's patch. Default 256 KiB.
	MaxBlob, MaxPatch int64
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
	b.QueueWait = orDuration(b.QueueWait, 2*time.Second)
	b.CountBudget = orDuration(b.CountBudget, 5*time.Second)
	b.LastBudget = orDuration(b.LastBudget, 6*time.Second)
	b.MaxOutput = orBytes(b.MaxOutput, 8<<20)
	b.MaxBlob = orBytes(b.MaxBlob, 512<<10)
	b.MaxPatch = orBytes(b.MaxPatch, 256<<10)
	b.MaxBlameBytes = orBytes(b.MaxBlameBytes, 1<<20)
	b.MaxConcurrent = orInt(b.MaxConcurrent, max(1, maxConcurrent/4))
	b.MaxPerCaller = orInt(b.MaxPerCaller, 2)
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
