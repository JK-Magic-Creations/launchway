package main

import (
	"errors"
	"testing"
)

// The flags size a step's pod: the defaults a build can use, and set values as they were given.
func TestTheStepFlagsSizeAStepsPod(t *testing.T) {
	for name, c := range map[string]struct {
		flags             flightFlags
		memory, cpu, disk string
	}{
		"the defaults": {flightFlags{memoryMiB: 2048, cpus: 2}, "2048Mi", "2000m", "20480Mi"},
		"set values":   {flightFlags{memoryMiB: 8192, cpus: 0.5, diskMiB: 4096}, "8192Mi", "500m", "4096Mi"},
	} {
		cfg, err := c.flags.podConfig()
		if err != nil || cfg.Memory != c.memory || cfg.CPULimit != c.cpu || cfg.EphemeralStorage != c.disk || cfg.CPU != "" {
			t.Errorf("%s: %+v, %v", name, cfg, err)
		}
	}
}

// A size under its floor, or one that is no size, is refused and the reason names the flag.
func TestASizeAStepCannotRunWithIsRefused(t *testing.T) {
	good := flightFlags{executor: "kubernetes", memoryMiB: 2048, cpus: 2}
	for flag, change := range map[string]func(*flightFlags){
		"--step-memory-mib": func(f *flightFlags) { f.memoryMiB = 127 },
		"--step-cpus":       func(f *flightFlags) { f.cpus = 0.1 },
		"--step-disk-mib":   func(f *flightFlags) { f.diskMiB = 512 },
	} {
		f := good
		change(&f)
		var refused flagError
		if _, err := f.executorFor("station", nil, nil); !errors.As(err, &refused) || refused.flag != flag {
			t.Errorf("%s: %v", flag, err)
		}
	}
	f := flightFlags{executor: "container", memoryMiB: 2048, cpus: 2, diskMiB: 4096}
	var refused flagError
	if _, err := f.executorFor("station", nil, nil); !errors.As(err, &refused) || refused.flag != "--step-disk-mib" {
		t.Errorf("a disk limit for the container executor: %v", err)
	}
}
