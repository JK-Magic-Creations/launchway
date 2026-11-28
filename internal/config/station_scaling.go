package config

import (
	"fmt"
	"time"
)

// StationScalingConfig is the built-in Station pool autoscaler (docs/guide/scaling-stations.md). Off
// unless enabled. It is a bootstrap setting: it is read before the database is, and it needs the
// server to run inside the cluster whose workloads it scales.
type StationScalingConfig struct {
	Enabled bool `yaml:"enabled"`
	// Namespace holds the workloads named in pools. Empty: the namespace of the server's own Pod.
	Namespace string `yaml:"namespace"`
	// Interval is how often every pool is looked at (default 15s, at least 5s).
	Interval string `yaml:"interval"`
	// StableWindow is how long a pool must need fewer Stations before any are removed (default 5m).
	StableWindow string `yaml:"stable_window"`
	// Pools are the Station pools to scale, each with the workload that runs its Stations.
	Pools []StationScalingPool `yaml:"pools"`
}

// StationScalingPool ties a Station pool to the Deployment or StatefulSet that runs its Stations.
type StationScalingPool struct {
	// Name is the Station pool; "default" is the pool of Stations that name none.
	Name string `yaml:"name"`
	// Kind is Deployment (the default) or StatefulSet.
	Kind string `yaml:"kind"`
	// Target is the name of the workload.
	Target string `yaml:"target"`
	Min    int    `yaml:"min"`
	Max    int    `yaml:"max"`
	// Concurrency is the steps one of the pool's Stations takes at once (default 1): the count of
	// Stations is the steps wanted divided by it.
	Concurrency int `yaml:"concurrency"`
}

// IntervalOrDefault is the time between rounds.
func (s StationScalingConfig) IntervalOrDefault() time.Duration {
	d, _ := time.ParseDuration(s.Interval)
	if d <= 0 {
		return 15 * time.Second
	}
	return d
}

// StableWindowOrDefault is how long a lull lasts before Stations are removed.
func (s StationScalingConfig) StableWindowOrDefault() time.Duration {
	if s.StableWindow == "" {
		return 5 * time.Minute
	}
	d, _ := time.ParseDuration(s.StableWindow)
	return d
}

// Check validates the settings; it asks nothing of a disabled autoscaler.
func (s StationScalingConfig) Check() error {
	if !s.Enabled {
		return nil
	}
	for key, v := range map[string]string{"interval": s.Interval, "stable_window": s.StableWindow} {
		if v == "" {
			continue
		}
		if _, err := time.ParseDuration(v); err != nil {
			return fmt.Errorf("station_scaling.%s must be a duration such as 15s or 5m: %w", key, err)
		}
	}
	if s.Interval != "" && s.IntervalOrDefault() < 5*time.Second {
		return fmt.Errorf("station_scaling.interval is at least 5s")
	}
	if s.StableWindow != "" && s.StableWindowOrDefault() < 0 {
		return fmt.Errorf("station_scaling.stable_window cannot be negative")
	}
	if len(s.Pools) == 0 {
		return fmt.Errorf("station_scaling.pools lists no pool to scale")
	}
	seen := map[string]bool{}
	for i, p := range s.Pools {
		where := fmt.Sprintf("station_scaling.pools[%d]", i)
		switch {
		case p.Name == "":
			return fmt.Errorf("%s needs a name (the Station pool; default for the shared one)", where)
		case seen[p.Name]:
			return fmt.Errorf("%s: pool %s is listed twice", where, p.Name)
		case p.Target == "":
			return fmt.Errorf("%s: pool %s needs a target, the Deployment or StatefulSet that runs its Stations", where, p.Name)
		case p.Kind != "" && p.Kind != "Deployment" && p.Kind != "StatefulSet":
			return fmt.Errorf("%s: kind is Deployment or StatefulSet", where)
		case p.Concurrency < 0:
			return fmt.Errorf("%s: concurrency is at least 1", where)
		case p.Min < 0 || p.Max < 1 || p.Min > p.Max:
			return fmt.Errorf("%s: pool %s needs 0 <= min <= max and max of at least 1", where, p.Name)
		}
		seen[p.Name] = true
	}
	return nil
}
