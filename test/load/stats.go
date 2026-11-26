package load

import (
	"math"
	"sort"
	"sync"
	"time"
)

// Dist is a summary of many durations, in milliseconds.
type Dist struct {
	Count int     `json:"count"`
	Min   float64 `json:"min_ms"`
	P50   float64 `json:"p50_ms"`
	P95   float64 `json:"p95_ms"`
	P99   float64 `json:"p99_ms"`
	Max   float64 `json:"max_ms"`
	Mean  float64 `json:"mean_ms"`
}

// Percentile returns the p-th percentile (0 to 100) of sorted values by the
// nearest-rank method: the smallest value that at least p percent of the
// values are less than or equal to. It returns 0 for no values.
func Percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	return sorted[min(max(rank, 1), len(sorted))-1]
}

// Summarize makes a Dist of durations.
func Summarize(ds []time.Duration) Dist {
	if len(ds) == 0 {
		return Dist{}
	}
	ms := make([]float64, len(ds))
	var sum float64
	for i, d := range ds {
		ms[i] = float64(d) / float64(time.Millisecond)
		sum += ms[i]
	}
	sort.Float64s(ms)
	return Dist{Count: len(ms), Min: ms[0], P50: Percentile(ms, 50), P95: Percentile(ms, 95), P99: Percentile(ms, 99),
		Max: ms[len(ms)-1], Mean: sum / float64(len(ms))}
}

// Samples collects durations from many goroutines.
type Samples struct {
	mu sync.Mutex
	ds []time.Duration
}

// Add records one duration.
func (s *Samples) Add(d time.Duration) {
	s.mu.Lock()
	s.ds = append(s.ds, d)
	s.mu.Unlock()
}

// Dist summarizes what was recorded.
func (s *Samples) Dist() Dist {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Summarize(s.ds)
}

// Rate is a count per second over an elapsed time; 0 when no time passed.
func Rate(n float64, elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}
	return n / elapsed.Seconds()
}
