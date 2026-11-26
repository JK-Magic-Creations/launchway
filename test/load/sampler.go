package load

import (
	"context"
	"strings"
	"time"
)

// sampler reads the server's metrics and process now and then, to find the
// start and end values of counters and the peaks of gauges.
type sampler struct {
	scraper *Scraper
	pid     int

	first, last Metrics
	cpuFirst    time.Duration
	cpuLast     time.Duration
	haveProc    bool
	peak        map[string]float64
	rssPeak     uint64
}

var peakGauges = []string{"launchway_go_heap_alloc_bytes", "launchway_go_goroutines", "launchway_stations_online", "launchway_leases_active"}

func newSampler(o Options) *sampler {
	s := &sampler{pid: o.ServerPID, peak: map[string]float64{}}
	if o.MetricsURL != "" {
		s.scraper = &Scraper{URL: o.MetricsURL, Token: o.MetricsToken}
	}
	return s
}

// sample reads once.
func (s *sampler) sample(ctx context.Context) {
	if s.scraper != nil {
		if m, err := s.scraper.Scrape(ctx); err == nil {
			if s.first == nil {
				s.first = m
			}
			s.last = m
			for _, g := range peakGauges {
				s.peak[g] = max(s.peak[g], m.Sum(g))
			}
		}
	}
	if s.pid > 0 {
		if p, ok := ReadProc(s.pid); ok {
			if !s.haveProc {
				s.cpuFirst, s.haveProc = p.CPU, true
			}
			s.cpuLast = p.CPU
			s.rssPeak = max(s.rssPeak, p.RSS)
		}
	}
}

// loop samples every two seconds until ctx ends.
func (s *sampler) loop(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sample(ctx)
		}
	}
}

// delta is how much a counter grew.
func (s *sampler) delta(name string) float64 { return s.last.Sum(name) - s.first.Sum(name) }

// report makes the server part of the report; nil when nothing could be read.
func (s *sampler) report(elapsed time.Duration) *ServerReport {
	if s.first == nil && !s.haveProc {
		return nil
	}
	out := &ServerReport{}
	if s.first != nil {
		out.RunsStarted = s.delta("launchway_runs_started_total")
		out.StepsStarted = s.delta("launchway_steps_started_total")
		out.DBPoolWaitSec = s.delta("launchway_db_pool_wait_seconds_total")
		out.DBStatements, out.DBMeanMs = map[string]float64{}, map[string]float64{}
		for k := range s.last {
			const prefix = "launchway_db_query_duration_seconds_count{family=\""
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			fam := strings.TrimSuffix(strings.TrimPrefix(k, prefix), "\"}")
			n := s.last[k] - s.first[k]
			sumKey := "launchway_db_query_duration_seconds_sum{family=\"" + fam + "\"}"
			out.DBStatements[fam] = n
			if n > 0 {
				out.DBMeanMs[fam] = (s.last[sumKey] - s.first[sumKey]) / n * 1000
			}
		}
		out.DBInsertsPerS = Rate(out.DBStatements["insert"], elapsed)
		if n := s.delta("launchway_queue_wait_seconds_count"); n > 0 {
			out.QueueWaitMeanMs = s.delta("launchway_queue_wait_seconds_sum") / n * 1000
		}
		out.StationsOnline = s.peak["launchway_stations_online"]
		out.LeasesActive = s.peak["launchway_leases_active"]
		out.HeapPeakMB = s.peak["launchway_go_heap_alloc_bytes"] / (1 << 20)
		out.GoroutinesPeak = s.peak["launchway_go_goroutines"]
	}
	if s.haveProc {
		out.CPUSeconds = (s.cpuLast - s.cpuFirst).Seconds()
		out.CPUPercentOfCore = Rate(out.CPUSeconds, elapsed) * 100
		out.RSSPeakMB = float64(s.rssPeak) / (1 << 20)
	}
	return out
}
