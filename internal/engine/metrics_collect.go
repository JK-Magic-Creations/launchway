package engine

import (
	"context"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/metrics"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// metricsEvery is how long the gauges read from the database are kept: a
// scraper that asks every few seconds causes one set of cheap count queries
// per interval, never one per scrape.
const metricsEvery = 10 * time.Second

// RegisterMetrics makes the metrics endpoint refresh the gauges that are read
// from the database (queues, Stations, leases, approvals, mirrors, the
// connection pool) when it is scraped. Every number is a count or an age:
// nothing read here names a repository, a branch or a person.
func (e *Engine) RegisterMetrics(reg *metrics.Registry) {
	var mu sync.Mutex
	var last time.Time
	reg.OnScrape(func() {
		mu.Lock()
		defer mu.Unlock()
		if !last.IsZero() && time.Since(last) < metricsEvery {
			return
		}
		last = time.Now()
		e.collectMetrics()
	})
}

func (e *Engine) collectMetrics() {
	now := time.Now().UnixMilli()
	st := e.db.Stats()
	metrics.DBConnections.Set(float64(st.OpenConnections), "open")
	metrics.DBConnections.Set(float64(st.InUse), "in_use")
	metrics.DBConnections.Set(float64(st.Idle), "idle")
	setTotal(metrics.DBWaits, float64(st.WaitCount))
	setTotal(metrics.DBWaitSeconds, st.WaitDuration.Seconds())

	if info, err := e.Schema(context.Background()); err == nil { //nolint:contextcheck // a scrape has no request context
		metrics.SchemaVersion.Set(float64(info.Database))
	}
	if q, err := e.queueByPool(); err == nil {
		fillQueue(q)
	}
	metrics.StationsOnline.Reset()
	_ = e.rosterMetrics(func(q store.Queryer) error {
		rows, err := store.StationsByPool(q, e.scope0(), now-RunnerOffline.Milliseconds())
		for _, r := range rows {
			metrics.StationsOnline.Set(float64(r.N), r.Pool)
		}
		return err
	})
	metrics.LeasesActive.Reset()
	_ = e.rosterMetrics(func(q store.Queryer) error {
		rows, err := store.LeasesByPool(q, e.scope0())
		for _, r := range rows {
			metrics.LeasesActive.Set(float64(r.N), r.Pool)
		}
		return err
	})
	if n, oldest, err := store.ApprovalsWaiting(e.db); err == nil {
		metrics.ApprovalsWaiting.Set(float64(n))
		age := 0.0
		if oldest > 0 && now > oldest {
			age = float64(now-oldest) / 1000
		}
		metrics.ApprovalOldest.Set(age)
	}
	// The longest lag of any Organization's mirror: the operator's gauge, which names no Organization.
	var lag int64
	if err := e.wall.registry.ForEachBase(context.Background(), func(sc store.Scope) error {
		// One Organization that cannot be read does not hide the others' lag.
		if l, err := e.wall.forge.MirrorLagMS(sc, now); err == nil {
			lag = max(lag, l)
		}
		return nil
	}); err == nil {
		metrics.MirrorLag.Set(float64(lag) / 1000)
	}
}

func fillQueue(by map[string]PoolQueue) {
	metrics.QueueDepth.Reset()
	metrics.QueueOldest.Reset()
	now := time.Now().UnixMilli()
	for pool, q := range by {
		metrics.QueueDepth.Set(float64(q.N), pool)
		age := 0.0
		if q.OldestMS > 0 && now > q.OldestMS {
			age = float64(now-q.OldestMS) / 1000
		}
		metrics.QueueOldest.Set(age, pool)
	}
}

// setTotal sets a counter to a total the database/sql pool keeps itself.
func setTotal(v *metrics.Vec, total float64) { v.Set(total) }
