package engine

import (
	"sort"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The images a Station should keep ready (fast start; see docs/guide/fast-start.md).
//
// The server knows which images the steps that are waiting need, because it parsed each run's pipeline when the
// run was made, and which images each pool of Stations has used most lately, because it built the jobs. A Station
// that opted in asks for this list every so often and keeps those images on its machine, so that the step it is
// given next starts without waiting for an image to be pulled. The list is advice: it names images, never
// credentials, and the Station pulls with the pull credentials it already has and refuses what its accept: section
// refuses.

// WarmImage is one image a Station may keep ready.
type WarmImage struct {
	Ref string `json:"ref"`
	// Why is queued (a step that waits for a Station needs it), upcoming (a step that waits for others needs it)
	// or popular (the pool's steps have used it most lately).
	Why string `json:"why"`
}

// Reasons a warm image is listed, most urgent first.
const (
	WarmQueued   = "queued"
	WarmUpcoming = "upcoming"
	WarmPopular  = "popular"
)

const (
	// warmRuns is the most runs looked at for one list; warmListTTL is how long a list is reused, so that many
	// Stations asking together cost one look at the runs.
	warmRuns    = 100
	warmListTTL = 5 * time.Second
	// warmPopularKept bounds the images remembered for each pool, and warmPopularAge how long one stays after its
	// last use.
	warmPopularKept = 200
	warmPopularAge  = 7 * 24 * time.Hour
)

// imageUse counts the images the jobs of each pool used, in memory: a server that restarts starts the count again,
// which costs a little warmth, never correctness. Each count is for one Flight and event, so that a Station is
// offered only the images of work it may take (see WarmImages).
type imageUse struct {
	mu   sync.Mutex
	pool map[string]map[useKey]*useCount
}

type useKey struct{ project, event, image string }

type useCount struct {
	n    int
	last time.Time
}

func (u *imageUse) note(pool, project, event, image string, at time.Time) {
	if image == "" {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pool == nil {
		u.pool = map[string]map[useKey]*useCount{}
	}
	m := u.pool[pool]
	if m == nil {
		m = map[useKey]*useCount{}
		u.pool[pool] = m
	}
	k := useKey{project, event, image}
	c := m[k]
	if c == nil {
		c = &useCount{}
		m[k] = c
	}
	c.n++
	c.last = at
	if len(m) > warmPopularKept {
		// Forget the one used longest ago.
		var oldest useKey
		when := at
		for k, v := range m {
			if v.last.Before(when) {
				oldest, when = k, v.last
			}
		}
		delete(m, oldest)
	}
}

// top returns the pool's most used images, most used first, counting only uses that allow says a Station may take
// and ignoring those not used for warmPopularAge.
func (u *imageUse) top(pool string, n int, now time.Time, allow func(project, event string) bool) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	type kv struct {
		n    int
		last time.Time
	}
	total := map[string]*kv{}
	for k, v := range u.pool[pool] {
		if now.Sub(v.last) > warmPopularAge || !allow(k.project, k.event) {
			continue
		}
		t := total[k.image]
		if t == nil {
			t = &kv{}
			total[k.image] = t
		}
		t.n += v.n
		if v.last.After(t.last) {
			t.last = v.last
		}
	}
	var imgs []string
	for img := range total {
		imgs = append(imgs, img)
	}
	sort.Slice(imgs, func(i, j int) bool {
		a, b := total[imgs[i]], total[imgs[j]]
		if a.n != b.n {
			return a.n > b.n
		}
		if !a.last.Equal(b.last) {
			return a.last.After(b.last)
		}
		return imgs[i] < imgs[j]
	})
	if len(imgs) > n {
		imgs = imgs[:n]
	}
	return imgs
}

// waitingStep is an image a waiting step needs, with what decides which Stations may be told of it.
type waitingStep struct {
	ref, why, project, event string
	sel                      *pipeline.RunnerSelector
}

// warmData is what an engine keeps for the list: the waiting steps' images, and the images used. It is held beside
// the engine, not in it, so that the engine's own type does not change for it.
type warmData struct {
	mu    sync.Mutex
	at    time.Time
	steps []waitingStep
	uses  imageUse
}

var warmByEngine sync.Map // *Engine → *warmData

func (e *Engine) warmData() *warmData {
	if w, ok := warmByEngine.Load(e); ok {
		return w.(*warmData)
	}
	w, _ := warmByEngine.LoadOrStore(e, &warmData{})
	return w.(*warmData)
}

// noteImageUse records that a job of the runner's pool uses the image.
func (e *Engine) noteImageUse(runner, project, event, image string) {
	pool, _ := runnerPools.Load(runner)
	p, _ := pool.(string)
	e.warmData().uses.note(p, project, event, image, e.now())
}

// WarmImages lists, for a Station, up to limit images to keep ready: first those that steps waiting for a Station
// need, then those that steps waiting for other steps need, then the most used images of its pool. The Station is
// told only of images of work it may take: every step and every counted use is checked with the rules that decide
// which runs a Station is given (pools, labels, its accept section), so one Flight's images are never offered to a
// Station that may not run that Flight. An image whose pull needs a secret is the Station's own to pull with its
// own pull secrets, so no secret travels, and what it may pull is what its own steps may run. Steps for deploy
// runners are left out, and so are images its accept: section refuses.
func (e *Engine) WarmImages(r RunnerInfo, limit int) ([]WarmImage, error) {
	if limit <= 0 {
		return nil, nil
	}
	waiting, err := e.waitingImages()
	if err != nil {
		return nil, err
	}
	var out []WarmImage
	seen := map[string]bool{}
	add := func(ref, why string) {
		if len(out) >= limit || ref == "" || seen[ref] || (r.Accept != nil && r.Accept.Image(ref) != "") {
			return
		}
		seen[ref] = true
		out = append(out, WarmImage{Ref: ref, Why: why})
	}
	for _, why := range []string{WarmQueued, WarmUpcoming} {
		for _, w := range waiting {
			if w.why == why && e.refusesRun(r, w.project, w.event, w.sel) == "" {
				add(w.ref, why)
			}
		}
	}
	allow := func(project, event string) bool { return e.refusesRun(r, project, event, nil) == "" }
	for _, ref := range e.warmData().uses.top(r.Pool, limit, e.now(), allow) {
		add(ref, WarmPopular)
	}
	return out, nil
}

// waitingImages is the images of the steps that wait, with the run's Flight and event and the runner selector that
// applies, for every image of every step (the caller filters). It is reused for warmListTTL.
func (e *Engine) waitingImages() ([]waitingStep, error) {
	w := e.warmData()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.at.IsZero() && e.now().Sub(w.at) < warmListTTL {
		return w.steps, nil
	}
	runs, err := store.WaitingRuns(e.db, warmRuns)
	if err != nil {
		return nil, err
	}
	var out []waitingStep
	for _, id := range runs {
		st, err := e.State(id)
		if err != nil || st == nil || st.Pipeline == nil {
			continue // a run that vanished or is not understood adds nothing
		}
		for _, sid := range st.Order {
			s, def := st.Steps[sid], st.Pipeline.Step(sid)
			if s == nil || def == nil || def.Image == "" || def.IsDeployKind() {
				continue // deploy runners' steps are not for build Stations
			}
			sel := st.Pipeline.Runner
			if def.HasOwnRunner() {
				sel = def.Runner
			}
			ws := waitingStep{ref: def.Image, project: st.Project, event: st.Trigger.Event, sel: sel}
			switch s.Status {
			case StepQueuedS:
				ws.why = WarmQueued
			case StepPending:
				ws.why = WarmUpcoming
			default:
				continue
			}
			out = append(out, ws)
		}
	}
	w.steps, w.at = out, e.now()
	return out, nil
}
