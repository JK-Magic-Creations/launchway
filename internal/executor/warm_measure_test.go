package executor

import (
	"os"
	"os/exec"
	"sort"
	"testing"
	"time"
)

// TestMeasureWarmContainerStart times a step's start on a container engine with its image cold and warmed, as
// docs/guide/fast-start.md reports. It pulls from a registry, so it runs only when LAUNCHWAY_WARM_MEASURE names the
// image to use (for example docker.io/library/alpine:3.22).
func TestMeasureWarmContainerStart(t *testing.T) {
	image := os.Getenv("LAUNCHWAY_WARM_MEASURE")
	if image == "" {
		t.Skip("set LAUNCHWAY_WARM_MEASURE to an image to run")
	}
	c, err := DetectContainer()
	if err != nil {
		t.Skip(err)
	}
	if err := c.ConfigureWarm(WarmOptions{Images: true}); err != nil {
		t.Fatal(err)
	}
	const rounds = 8
	run := func() time.Duration {
		start := time.Now()
		if out, err := exec.Command(c.Bin, "run", "--rm", "--pull=missing", image, "true").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return time.Since(start)
	}
	var cold, warm []time.Duration
	for i := 0; i < rounds; i++ {
		_ = exec.Command(c.Bin, "image", "rm", "-f", image).Run()
		cold = append(cold, run())
		_ = exec.Command(c.Bin, "image", "rm", "-f", image).Run()
		c.warm.set = newWarmSet(20, 0)
		c.Warm(t.Context(), []string{image}) // what the Station does between steps
		warm = append(warm, run())
	}
	pct := func(d []time.Duration, p float64) time.Duration {
		s := append([]time.Duration(nil), d...)
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
		return s[int(float64(len(s)-1)*p+0.5)]
	}
	t.Logf("start to the step's command, %d rounds: image absent p50 %s p95 %s; image warmed p50 %s p95 %s",
		rounds, pct(cold, .5).Round(time.Millisecond), pct(cold, .95).Round(time.Millisecond), pct(warm, .5).Round(time.Millisecond), pct(warm, .95).Round(time.Millisecond))
}
