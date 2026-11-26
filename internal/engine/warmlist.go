package engine

import (
	"sort"
	"sync"
	"time"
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
	warmRuns    = 40
	warmListTTL = 5 * time.Second
	// warmPopularKept bounds the images remembered for each pool, and warmPopularAge how long one stays after its
	// last use.
	warmPopularKept = 200
	warmPopularAge  = 7 * 24 * time.Hour
)

// imageUse counts the images the jobs of each pool used, in memory: a server that restarts starts the count again,
// which costs a little warmth, never correctness.
type imageUse struct {
	mu   sync.Mutex
	pool map[string]map[string]*useCount
}

type useCount struct {
	n    int
	last time.Time
}

func (u *imageUse) note(pool, image string, at time.Time) {
	if image == "" {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pool == nil {
		u.pool = map[string]map[string]*useCount{}
	}
	m := u.pool[pool]
	if m == nil {
		m = map[string]*useCount{}
		u.pool[pool] = m
	}
	c := m[image]
	if c == nil {
		c = &useCount{}
		m[image] = c
	}
	c.n++
	c.last = at
	if len(m) > warmPopularKept {
		// Forget the image used longest ago.
		oldest, when := "", at
		for k, v := range m {
			if v.last.Before(when) {
				oldest, when = k, v.last
			}
		}
		delete(m, oldest)
	}
}

// top returns the pool's most used images, most used first, ignoring those not used for warmPopularAge.
func (u *imageUse) top(pool string, n int, now time.Time) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	type kv struct {
		image string
		n     int
		last  time.Time
	}
	var all []kv
	for k, v := range u.pool[pool] {
		if now.Sub(v.last) <= warmPopularAge {
			all = append(all, kv{k, v.n, v.last})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		if !all[i].last.Equal(all[j].last) {
			return all[i].last.After(all[j].last)
		}
		return all[i].image < all[j].image
	})
	var out []string
	for i := 0; i < len(all) && i < n; i++ {
		out = append(out, all[i].image)
	}
	return out
}

// warmData is what an engine keeps for the list: the last list of waiting steps' images, and the images used.
// It is held beside the engine, not in it, so that the engine's own type does not change for it.
type warmData struct {
	mu   sync.Mutex
	at   time.Time
	list []WarmImage
	uses imageUse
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
func (e *Engine) noteImageUse(runner, image string) {
	pool, _ := runnerPools.Load(runner)
	p, _ := pool.(string)
	e.warmData().uses.note(p, image, e.now())
}

// WarmImages lists, for a Station, up to limit images to keep ready: first those that steps waiting for a Station
// need, then those that steps waiting for other steps need, then the most used images of its pool. Images the
// Station's accept: section refuses are left out.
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
	for _, w := range waiting {
		add(w.Ref, w.Why)
	}
	for _, ref := range e.warmData().uses.top(r.Pool, limit, e.now()) {
		add(ref, WarmPopular)
	}
	return out, nil
}

// waitingImages is the images of the steps that wait, queued steps first, each image once. It is reused for
// warmListTTL.
func (e *Engine) waitingImages() ([]WarmImage, error) {
	w := e.warmData()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.at.IsZero() && e.now().Sub(w.at) < warmListTTL {
		return w.list, nil
	}
	rows, err := e.db.Query(`SELECT s.run_id, MIN(CASE WHEN s.status = 'queued' THEN 0 ELSE 1 END) AS urgency, MIN(s.queued_at) AS since
		FROM steps s JOIN runs r ON r.id = s.run_id
		WHERE s.status IN ('queued', 'pending') AND r.status IN ('queued', 'running')
		GROUP BY s.run_id ORDER BY urgency, since, s.run_id LIMIT ?`, warmRuns)
	if err != nil {
		return nil, err
	}
	var runs []string
	for rows.Next() {
		var id string
		var urgency, since int64
		if err := rows.Scan(&id, &urgency, &since); err != nil {
			rows.Close()
			return nil, err
		}
		runs = append(runs, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var queued, upcoming []WarmImage
	seen := map[string]bool{}
	for _, id := range runs {
		st, err := e.State(id)
		if err != nil || st == nil || st.Pipeline == nil {
			continue // a run that vanished or is not understood adds nothing
		}
		for _, sid := range st.Order {
			s, def := st.Steps[sid], st.Pipeline.Step(sid)
			if s == nil || def == nil || def.Image == "" || seen[def.Image] {
				continue
			}
			switch s.Status {
			case StepQueuedS:
				seen[def.Image] = true
				queued = append(queued, WarmImage{Ref: def.Image, Why: WarmQueued})
			case StepPending:
				seen[def.Image] = true
				upcoming = append(upcoming, WarmImage{Ref: def.Image, Why: WarmUpcoming})
			}
		}
	}
	w.list, w.at = append(queued, upcoming...), e.now()
	return w.list, nil
}
