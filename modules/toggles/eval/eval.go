package eval

// Bounds on the work one evaluation does, which hold for any ruleset, including one that was never checked.
const (
	// maxDepth is how many prerequisites deep an evaluation goes before it gives up. A loop of prerequisites is refused when a
	// toggle is saved, so this only guards a ruleset that was written by hand.
	maxDepth = 10
	// MaxPrerequisiteDepth is maxDepth for a caller that loads the toggles an evaluation will read: nothing below this many levels of
	// prerequisites is ever evaluated, and a toggle one level past it is enough to be answered as too deep.
	MaxPrerequisiteDepth = maxDepth
	// MaxPrerequisiteEvaluations is how many prerequisite toggles one call evaluates in all. Without it, a chain of toggles that
	// each list the next ten times over (no loop) would cost ten to the power of the depth.
	MaxPrerequisiteEvaluations = 64
	// maxListScan is the longest list attribute a clause reads; a longer one is past a bound.
	maxListScan = 1000
)

// The explanations in Detail.Why for the reasons that need one.
const (
	WhyLoop      = "prerequisites_too_deep"       // a loop, or a chain deeper than the evaluator follows
	WhyBudget    = "prerequisites_too_many"       // more prerequisite evaluations than MaxPrerequisiteEvaluations
	WhyOversize  = "definition_past_a_bound"      // a rule, clause, value, share or key list past its limit
	WhyUnbucket  = "rollout_attribute_not_usable" // reason missing_bucket_key
	WhyMissingPQ = "prerequisite_toggle_missing"  // reason prerequisite_failed because the toggle is not in the ruleset
	WhyArchived  = "toggle_archived"              // reason off, for a kill switch that was archived: its safe value is served
)

// Detail is a Result with the reasoning behind it. Bucket and Share are -1 when no rollout decided.
type Detail struct {
	Result
	// Bucket is the bucket, 0 to 9999, that the rollout used.
	Bucket int `json:"bucket"`
	// Share is the index of the share of the rollout that holds the bucket.
	Share int `json:"share"`
	// Prerequisite is the toggle whose value did not match, when the reason is prerequisite_failed.
	Prerequisite string `json:"prerequisite,omitempty"`
	// Why says, for the reasons that are not the ordinary path, what went wrong, as one of the Why constants.
	Why string `json:"why,omitempty"`
}

// run is the bookkeeping of one call.
type run struct {
	rs       *Ruleset
	ctx      Context
	prereqs  int  // prerequisite toggles evaluated so far
	oversize bool // a bound was passed while matching the toggle being evaluated
	seen     [memoSize]memo
	nSeen    int
}

// memoSize is how many prerequisite results one call remembers, so that a toggle several others name is evaluated once.
const memoSize = 16

// shape is what an evaluation says of the prerequisites below it, so that a remembered answer is used only where evaluating again at
// the new depth would give the same one.
type shape struct {
	height  int  // the longest chain of prerequisites below the toggle
	limited bool // a depth, budget or size bound was passed below it, so the answer depends on where it was reached
}

type memo struct {
	key string
	d   Detail
	sh  shape
}

// Evaluate returns the value of the toggle key for a context. A toggle that is not in the ruleset gives ReasonNotFound and a nil
// value: the caller's own default applies. It never panics and never changes its arguments.
func Evaluate(rs *Ruleset, key string, ctx Context) Result {
	return Explain(rs, key, ctx).Result
}

// Explain is Evaluate with the reasoning: which rule, which bucket and share, which prerequisite, and why a malformed ruleset gave
// an error.
func Explain(rs *Ruleset, key string, ctx Context) Detail {
	if rs == nil {
		return Detail{Result: Result{Reason: ReasonNotFound}, Bucket: -1, Share: -1}
	}
	r := run{rs: rs, ctx: ctx}
	d, _ := r.evaluate(key, 0)
	return d
}

// evaluate evaluates a toggle at a depth of prerequisites. What a bound flags while matching it is its own: the flag is restored
// for the toggle that asked.
func (r *run) evaluate(key string, depth int) (Detail, shape) {
	outer := r.oversize
	r.oversize = false
	d, sh := r.evaluateOne(key, depth)
	r.oversize = outer
	return d, sh
}

func (r *run) evaluateOne(key string, depth int) (Detail, shape) {
	f, ok := r.rs.Toggles[key]
	if !ok {
		return Detail{Result: Result{Reason: ReasonNotFound}, Bucket: -1, Share: -1}, shape{}
	}
	d := Detail{Result: Result{Value: f.OffValue}, Bucket: -1, Share: -1}
	if depth > maxDepth {
		d.Reason, d.Why = ReasonError, WhyLoop
		return d, shape{limited: true}
	}
	if !f.On {
		d.Reason = ReasonOff
		return d, shape{}
	}
	if len(f.Rules) > MaxRules || len(f.Prerequisites) > MaxPrereqs {
		d.Reason, d.Why = ReasonError, WhyOversize
		return d, shape{limited: true}
	}
	sh, failed := r.prerequisitesFail(&f, &d, depth)
	if failed {
		return d, sh
	}
	r.decide(&d, &f)
	return d, sh
}

// decide finds the rule that serves, or the fallthrough. A bound passed while matching, in a rule that matched or not, ends the
// evaluation with an error and the off value: a size that cannot be read is never taken for a match, negated or not.
func (r *run) decide(d *Detail, f *Flag) {
	for i := range f.Rules {
		rule := &f.Rules[i]
		matched := r.allMatch(rule.Clauses, 0)
		if r.oversize {
			d.Reason, d.Why = ReasonError, WhyOversize
			return
		}
		if matched {
			r.serve(d, f, &rule.Serve, ReasonRule)
			d.RuleID = rule.ID
			return
		}
	}
	r.serve(d, f, &f.Fallthrough, ReasonFallthrough)
}

// prerequisitesFail evaluates the prerequisites of f for the context. When one fails it fills d with the off value's reason and
// returns true. Each toggle is evaluated once however many name it; the budget counts the evaluations made.
func (r *run) prerequisitesFail(f *Flag, d *Detail, depth int) (sh shape, failed bool) {
	for _, p := range f.Prerequisites {
		got, below, reused := r.recall(p.Toggle, depth+1)
		if !reused {
			if r.prereqs++; r.prereqs > MaxPrerequisiteEvaluations {
				d.Reason, d.Why = ReasonError, WhyBudget
				return shape{limited: true}, true
			}
			got, below = r.evaluate(p.Toggle, depth+1)
			r.remember(p.Toggle, got, below)
		}
		sh.height = max(sh.height, below.height+1)
		sh.limited = sh.limited || below.limited
		if got.Why == WhyBudget {
			d.Reason, d.Why = ReasonError, WhyBudget
			sh.limited = true
			return sh, true
		}
		if got.Reason == ReasonNotFound || got.Reason == ReasonError || !same(got.Value, p.Value) {
			d.Reason, d.Prerequisite = ReasonPrerequisite, p.Toggle
			if got.Reason == ReasonNotFound {
				d.Why = WhyMissingPQ
			}
			return sh, true
		}
	}
	return sh, false
}

// recall gives the remembered evaluation of a toggle when evaluating it again at this depth would give the same answer.
func (r *run) recall(key string, depth int) (Detail, shape, bool) {
	for i := 0; i < r.nSeen; i++ {
		m := &r.seen[i]
		if m.key == key && !m.sh.limited && depth+m.sh.height <= maxDepth {
			return m.d, m.sh, true
		}
	}
	return Detail{}, shape{}, false
}

func (r *run) remember(key string, d Detail, sh shape) {
	if r.nSeen < memoSize && !sh.limited {
		r.seen[r.nSeen] = memo{key: key, d: d, sh: sh}
		r.nSeen++
	}
}

// serve resolves what a rule or the fallthrough hands out into d.
func (r *run) serve(d *Detail, f *Flag, s *Serve, ordinary string) {
	d.Reason = ordinary
	if s.Rollout == nil {
		d.Value = s.Value
		return
	}
	by := s.Rollout.By
	if by == "" {
		by = "key"
	}
	b, ok := bucketOf(f.Salt, r.ctx[by])
	if !ok {
		d.Reason, d.Why = ReasonNoBucketKey, WhyUnbucket
		return
	}
	if n := len(s.Rollout.Buckets); n == 0 || n > MaxBuckets {
		d.Reason, d.Why = ReasonError, WhyOversize
		return
	}
	i := s.Rollout.pick(b)
	d.Value, d.Bucket, d.Share = s.Rollout.Buckets[i].Value, b, i
}
