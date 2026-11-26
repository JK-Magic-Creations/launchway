package config

import (
	"strings"
	"testing"
	"time"
)

func TestStationScalingCheck(t *testing.T) {
	ok := StationScalingConfig{Enabled: true, Pools: []StationScalingPool{{Name: "default", Target: "st", Min: 2, Max: 10}}}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	if err := (StationScalingConfig{Pools: []StationScalingPool{{Name: ""}}}).Check(); err != nil {
		t.Fatalf("a disabled autoscaler is checked: %v", err)
	}
	if ok.IntervalOrDefault() != 15*time.Second || ok.StableWindowOrDefault() != 5*time.Minute {
		t.Fatal("the defaults are 15s and 5m")
	}
	for name, mod := range map[string]func(c *StationScalingConfig){
		"no pools":     func(c *StationScalingConfig) { c.Pools = nil },
		"no target":    func(c *StationScalingConfig) { c.Pools[0].Target = "" },
		"bad kind":     func(c *StationScalingConfig) { c.Pools[0].Kind = "DaemonSet" },
		"min over max": func(c *StationScalingConfig) { c.Pools[0].Min = 11 },
		"zero max":     func(c *StationScalingConfig) { c.Pools[0].Max = 0 },
		"duplicate":    func(c *StationScalingConfig) { c.Pools = append(c.Pools, c.Pools[0]) },
		"fast tick":    func(c *StationScalingConfig) { c.Interval = "1s" },
		"bad window":   func(c *StationScalingConfig) { c.StableWindow = "soon" },
	} {
		c := ok
		c.Pools = append([]StationScalingPool(nil), ok.Pools...)
		mod(&c)
		if err := c.Check(); err == nil || !strings.Contains(err.Error(), "station_scaling") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
