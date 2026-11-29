package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/accept"
)

func refs(l []WarmImage) []string {
	var out []string
	for _, w := range l {
		out = append(out, w.Ref+":"+w.Why)
	}
	return out
}

func sameList(t *testing.T, got []WarmImage, want ...string) {
	t.Helper()
	g := refs(got)
	if len(g) != len(want) {
		t.Fatalf("got %v, want %v", g, want)
	}
	for i := range g {
		if g[i] != want[i] {
			t.Fatalf("got %v, want %v", g, want)
		}
	}
}

// The list names the images of queued steps first, then those of steps that wait for others, each once.
func TestWarmImagesNameWhatWaitingStepsNeed(t *testing.T) {
	e, clk := newEngine(t)
	create(t, e, "pipeline: demo\nsteps:\n  a: {image: img-a, run: x}\n  b: {image: img-b, run: x, needs: a}\n  c: {image: img-a, run: x, needs: a}\n", Trigger{})
	got, err := e.WarmImages(runner, 10)
	if err != nil {
		t.Fatal(err)
	}
	sameList(t, got, "img-a:queued", "img-b:upcoming")

	// The limit cuts the list, queued first.
	clk.Add(time.Minute)
	got, _ = e.WarmImages(runner, 1)
	sameList(t, got, "img-a:queued")
	if got, _ := e.WarmImages(runner, 0); len(got) != 0 {
		t.Fatalf("a limit of 0 gave %v", got)
	}
}

// A run that is finished adds nothing, and a Station's accept: section keeps images off its list.
func TestWarmImagesLeaveOutFinishedRunsAndRefusedImages(t *testing.T) {
	e, clk := newEngine(t)
	create(t, e, "pipeline: demo\nsteps:\n  a: {image: img-a, run: x}\n  b: {image: other/img-b, run: x, needs: a}\n", Trigger{})
	r := runner
	r.Accept = &accept.Config{Images: []string{"img-*"}}
	got, _ := e.WarmImages(r, 10)
	sameList(t, got, "img-a:queued")

	j := take(t, e)
	ok(t, e, j, nil)
	j = take(t, e)
	ok(t, e, j, nil)
	clk.Add(time.Minute) // the list is reused for a few seconds
	got, _ = e.WarmImages(runner, 10)
	for _, w := range got {
		if w.Why != WarmPopular {
			t.Fatalf("a finished run is still listed: %v", refs(got))
		}
	}
}

// Images the pool's jobs used are offered after the waiting ones, most used first, and are remembered for the
// pool that used them.
func TestWarmImagesOfferTheMostUsedOfThePool(t *testing.T) {
	e, clk := newEngine(t)
	create(t, e, "pipeline: demo\nsteps:\n  a: {image: img-a, run: x}\n  b: {image: img-b, run: x, needs: a}\n  c: {image: img-b, run: x, needs: b}\n", Trigger{})
	for i := 0; i < 3; i++ {
		j := take(t, e)
		ok(t, e, j, nil)
	}
	clk.Add(time.Minute)
	got, _ := e.WarmImages(runner, 10)
	sameList(t, got, "img-b:popular", "img-a:popular")

	other := runner
	other.Pool = "elsewhere"
	if got, _ := e.WarmImages(other, 10); len(got) != 0 {
		t.Fatalf("another pool was offered %v", refs(got))
	}
}

func TestImageUseForgetsTheOldestWhenFull(t *testing.T) {
	var u imageUse
	all := func(string, string) bool { return true }
	at := time.Now()
	for i := 0; i < warmPopularKept+5; i++ {
		u.note("", "p", "push", "img-"+string(rune('a'+i%26))+string(rune('a'+i/26)), at.Add(time.Duration(i)*time.Second))
	}
	if n := len(u.pool[""]); n != warmPopularKept {
		t.Fatalf("%d images kept, want %d", n, warmPopularKept)
	}
	if got := u.top("", 3, at.Add(time.Hour), all); len(got) != 3 {
		t.Fatalf("top: %v", got)
	}
	if got := u.top("", 3, at.Add(2*warmPopularAge), all); len(got) != 0 {
		t.Fatalf("old uses still offered: %v", got)
	}
}

// A Station is told only of images of work it may take: not the images of waiting steps of a Flight its accept
// section refuses, and not the images that Flight's jobs used.
func TestWarmImagesNeverCrossFlights(t *testing.T) {
	e, clk := newEngine(t)
	mk := func(project, src string) {
		if _, err := e.CreateRun(e.LiveScope(), NewRun{Project: project, Pipeline: parse(t, src), Source: Source{Kind: "dir", Path: "/tmp"}}); err != nil {
			t.Fatal(err)
		}
	}
	mk("flight-a", "pipeline: demo\nsteps:\n  a: {image: img-a, run: x}\n  a2: {image: img-a2, run: x, needs: a}\n")
	mk("flight-b", "pipeline: demo\nsteps:\n  b: {image: private.example/b:1, run: x}\n  b2: {image: private.example/b2:1, run: x, needs: b}\n")
	a := runner
	a.Accept = &accept.Config{Projects: []string{"flight-a"}}
	got, err := e.WarmImages(a, 10)
	if err != nil {
		t.Fatal(err)
	}
	sameList(t, got, "img-a:queued", "img-a2:upcoming")

	// Jobs of both Flights have run on this pool: the popular images are filtered the same way.
	for i := 0; i < 2; i++ {
		j := take(t, e)
		ok(t, e, j, nil)
	}
	clk.Add(time.Minute)
	got, _ = e.WarmImages(a, 10)
	for _, w := range got {
		if strings.Contains(w.Ref, "private.example") {
			t.Fatalf("a runner that may not run flight-b was offered %s", w.Ref)
		}
	}
	b := runner
	b.Accept = &accept.Config{Projects: []string{"flight-b"}}
	got, _ = e.WarmImages(b, 10)
	for _, w := range got {
		if strings.HasPrefix(w.Ref, "img-a") {
			t.Fatalf("a runner that may not run flight-a was offered %s", w.Ref)
		}
	}
	if len(got) == 0 {
		t.Fatal("flight-b's own runner is offered nothing")
	}
}
