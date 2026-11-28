package main

import (
	"context"
	"log/slog"

	"github.com/jk-magic-creations/launchway/internal/api"
	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/stationscale"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// engineSource gives the autoscaler the engine's view of the pools and its leader check.
type engineSource struct {
	eng    *engine.Engine
	leader *store.Leader
}

func (s engineSource) Loads(context.Context) (map[string]stationscale.Load, error) {
	rows, err := s.eng.PoolLoads()
	if err != nil {
		return nil, err
	}
	out := make(map[string]stationscale.Load, len(rows))
	for _, r := range rows {
		out[r.Pool] = stationscale.Load{Queued: r.Queued, Busy: r.Busy, Leases: r.Leases}
	}
	return out, nil
}

func (s engineSource) Lead(ctx context.Context) bool { return s.leader.Lead(ctx) }

// startStationScaling runs the built-in Station pool autoscaler when station_scaling.enabled is set.
// A cluster that cannot be reached is a warning, never a reason for the product not to start.
func startStationScaling(ctx context.Context, cfg *config.Config, eng *engine.Engine, log *slog.Logger) {
	sc := cfg.StationScaling
	if !sc.Enabled || eng == nil {
		return
	}
	kube, err := stationscale.InCluster()
	if err != nil {
		log.Warn("Station scaling is on but this server is not in a cluster; it scales nothing", "err", err)
		return
	}
	ns := sc.Namespace
	if ns == "" {
		ns = stationscale.PodNamespace()
	}
	pools := make([]stationscale.Pool, 0, len(sc.Pools))
	for _, p := range sc.Pools {
		kind := p.Kind
		if kind == "" {
			kind = stationscale.KindDeployment
		}
		pools = append(pools, stationscale.Pool{Name: p.Name, Kind: kind, Target: p.Target, Min: p.Min, Max: p.Max, Concurrency: p.Concurrency})
	}
	leader := eng.ScalingLeader()
	a := stationscale.New(stationscale.Config{Namespace: ns, Interval: sc.IntervalOrDefault(), StableWindow: sc.StableWindowOrDefault(), Pools: pools},
		engineSource{eng, leader}, kube, log)
	api.SetStationScaling(a.Status)
	go func() {
		a.Run(ctx)
		leader.Release()
	}()
	log.Info("Station scaling is on", "namespace", ns, "pools", len(pools), "interval", sc.IntervalOrDefault(), "stable_window", sc.StableWindowOrDefault())
}
