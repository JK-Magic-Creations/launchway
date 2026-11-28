package store

import "sort"

// The limits of an Organization (base_limits, schema 81): its weight in the share of the Runners and the ceilings the
// operator sets for it. No row means the defaults: weight 1, no ceiling. What the limits are enforced against (the
// repositories a Base may make, the steps it may run at once) is in the code that makes or runs them; this file is
// storage and the share.

// BaseLimits is an Organization's row of limits. A zero ceiling is no ceiling.
type BaseLimits struct {
	// Weight is the Organization's share of the Runners when several have work waiting (at least 1).
	Weight int
	// MaxRunning is how many steps it may have running at once (0: no ceiling beyond its share).
	MaxRunning int
	// MaxRepos is how many repositories it may have (0: no ceiling).
	MaxRepos int
}

// Limits is the store of the Organizations' limits.
type Limits struct{ env *Env }

// NewLimits returns the limits store on the environment.
func NewLimits(env *Env) *Limits { return &Limits{env: env} }

// Of returns the Organization's limits, the defaults when it has none.
func (l *Limits) Of(sc Scope) (BaseLimits, error) {
	out := BaseLimits{Weight: 1}
	err := l.env.Do(sc, false, func(q *Q) error {
		err := q.QueryRow(`SELECT weight, max_running, max_repos FROM base_limits WHERE base_id = ?`, q.Base()).Scan(&out.Weight, &out.MaxRunning, &out.MaxRepos)
		if isNoRows(err) {
			out = BaseLimits{Weight: 1}
			return nil
		}
		return err
	})
	if out.Weight < 1 {
		out.Weight = 1
	}
	return out, err
}

// Set stores the Organization's limits.
func (l *Limits) Set(sc Scope, v BaseLimits, by string, at int64) error {
	if v.Weight < 1 {
		v.Weight = 1
	}
	return l.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO base_limits(base_id, weight, max_running, max_repos, updated_at, updated_by) VALUES(?,?,?,?,?,?)
			ON CONFLICT(base_id) DO UPDATE SET weight = excluded.weight, max_running = excluded.max_running, max_repos = excluded.max_repos,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by`, q.Base(), v.Weight, v.MaxRunning, v.MaxRepos, at, by)
		return err
	})
}

// Demand is what one Organization asks of the Runners: its weight, how many steps wait or run for it, and its ceiling.
type Demand struct {
	Base    BaseID
	Weight  int
	Wanted  int // steps waiting and running
	Ceiling int // 0: none
}

// FairShare divides slots (the Runners' places) among the Organizations that want some, by weight. An Organization never
// gets more than it wants or than its ceiling, whatever it asks for, so that one at a hundred times its limit leaves
// the others the places their weights give them; places an Organization cannot use go to the others (nothing is left
// idle while someone waits), and the remainder of each division goes to the heaviest first, so that the answer is the
// same on every server.
func FairShare(slots int, in []Demand) map[BaseID]int {
	out := map[BaseID]int{}
	want := map[BaseID]int{}
	weight := map[BaseID]int{}
	var open []BaseID
	for _, d := range in {
		w := d.Wanted
		if d.Ceiling > 0 && w > d.Ceiling {
			w = d.Ceiling
		}
		if w <= 0 {
			continue
		}
		if d.Weight < 1 {
			d.Weight = 1
		}
		want[d.Base], weight[d.Base] = w, d.Weight
		open = append(open, d.Base)
	}
	sort.Slice(open, func(i, j int) bool {
		if weight[open[i]] != weight[open[j]] {
			return weight[open[i]] > weight[open[j]]
		}
		return open[i] < open[j]
	})
	left := slots
	for left > 0 && len(open) > 0 {
		total := 0
		for _, b := range open {
			total += weight[b]
		}
		given, next := 0, open[:0:0]
		type part struct {
			b    BaseID
			rest int
		}
		var parts []part
		for _, b := range open {
			share := left * weight[b] / total
			give := min(share, want[b]-out[b])
			out[b] += give
			given += give
			if out[b] < want[b] {
				next = append(next, b)
				parts = append(parts, part{b, left * weight[b] % total})
			}
		}
		if given == 0 {
			// Only remainders are left: one place each to the largest remainders, heavier first.
			sort.SliceStable(parts, func(i, j int) bool { return parts[i].rest > parts[j].rest })
			for _, p := range parts {
				if left == 0 {
					break
				}
				out[p.b]++
				left--
			}
			break
		}
		left -= given
		open = next
	}
	return out
}
