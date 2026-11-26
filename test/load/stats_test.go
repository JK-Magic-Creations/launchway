package load

import (
	"testing"
	"time"
)

func TestPercentileNearestRank(t *testing.T) {
	v := make([]float64, 100)
	for i := range v {
		v[i] = float64(i + 1)
	}
	for _, c := range []struct{ p, want float64 }{{0, 1}, {1, 1}, {50, 50}, {95, 95}, {99, 99}, {100, 100}} {
		if got := Percentile(v, c.p); got != c.want {
			t.Errorf("p%v = %v, want %v", c.p, got, c.want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("no values should give 0")
	}
	if got := Percentile([]float64{7}, 99); got != 7 {
		t.Errorf("one value: %v", got)
	}
}

func TestSummarize(t *testing.T) {
	d := Summarize([]time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond})
	if d.Count != 4 || d.Min != 10 || d.Max != 40 || d.P50 != 20 || d.Mean != 25 {
		t.Fatalf("%+v", d)
	}
	if (Summarize(nil) != Dist{}) {
		t.Fatal("empty input should give the zero Dist")
	}
}

func TestSamplesAreSafeForManyGoroutines(t *testing.T) {
	var s Samples
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				s.Add(time.Millisecond)
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	if s.Dist().Count != 800 {
		t.Fatalf("%+v", s.Dist())
	}
}

func TestRate(t *testing.T) {
	if Rate(10, 2*time.Second) != 5 || Rate(10, 0) != 0 {
		t.Fatal("rate")
	}
}
