package eval

// Bounds on the work one evaluation does, which hold for any ruleset, including one that was never checked.
const (
	// maxDepth is how many prerequisites deep an evaluation goes before it gives up. A loop of prerequisites is refused when a
	// toggle is saved, so this only guards a ruleset that was written by hand.
	maxDepth = 10
	// MaxPrerequisiteEvaluations is how many prerequisite toggles one call evaluates in all. Without it, a chain of toggles that
	// each list the next ten times over (no loop) would cost ten to the power of the depth.
	MaxPrerequisiteEvaluations = 64
	// maxSegmentDepth is how deep a segment may name another.
	maxSegmentDepth = 5
	// maxListScan is how many elements of a list attribute one clause looks at.
	maxListScan = 1000
)

// The explanations in Detail.Why for the reasons that need one.
const (
	WhyLoop      = "prerequisites_too_deep"       // a loop, or a chain deeper than the evaluator follows
	WhyBudget    = "prerequisites_too_many"       // more prerequisite evaluations than MaxPrerequisiteEvaluations
	WhyOversize  = "definition_past_a_bound"      // a rule, clause, value, share or key list past its limit
	WhyUnbucket  = "rollout_attribute_not_usable" // reason missing_bucket_key
	WhyMissingPQ = "prerequisite_toggle_missing"  // reason prerequisite_failed because the toggle is not in the ruleset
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
	oversize bool // a bound was passed while matching
}

// Evaluate returns the value of the toggle key for a context. A toggle that is not in the ruleset gives ReasonNotFound and a nil
// value: the caller's own default applies. It never panics, never changes its arguments and does not allocate.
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
	return r.evaluate(key, 0)
}

func (r *run) evaluate(key string, depth int) Detail {
	f, ok := r.rs.Toggles[key]
	if !ok {
		return Detail{Result: Result{Reason: ReasonNotFound}, Bucket: -1, Share: -1}
	}
	d := Detail{Result: Result{Value: f.OffValue}, Bucket: -1, Share: -1}
	if depth > maxDepth {
		d.Reason, d.Why = ReasonError, WhyLoop
		return d
	}
	if !f.On {
		d.Reason = ReasonOff
		return d
	}
	if len(f.Rules) > MaxRules || len(f.Prerequisites) > MaxPrereqs {
		d.Reason, d.Why = ReasonError, WhyOversize
		return d
	}
	if r.prerequisitesFail(&f, &d, depth) {
		return d
	}
	for i := range f.Rules {
		rule := &f.Rules[i]
		if r.allMatch(rule.Clauses, 0) {
			r.serve(&d, &f, &rule.Serve, ReasonRule)
			d.RuleID = rule.ID
			return d
		}
		if r.oversize {
			break
		}
	}
	if r.oversize {
		d.Reason, d.Why = ReasonError, WhyOversize
		return d
	}
	r.serve(&d, &f, &f.Fallthrough, ReasonFallthrough)
	return d
}

// prerequisitesFail evaluates the prerequisites of f for the context. When one fails it fills d with the off value's reason and
// returns true.
func (r *run) prerequisitesFail(f *Flag, d *Detail, depth int) bool {
	for _, p := range f.Prerequisites {
		if r.prereqs++; r.prereqs > MaxPrerequisiteEvaluations {
			d.Reason, d.Why = ReasonError, WhyBudget
			return true
		}
		got := r.evaluate(p.Toggle, depth+1)
		r.oversize = false // a bound passed inside the prerequisite already made it fail
		if got.Why == WhyBudget {
			d.Reason, d.Why = ReasonError, WhyBudget
			return true
		}
		if got.Reason == ReasonNotFound || got.Reason == ReasonError || !same(got.Value, p.Value) {
			d.Reason, d.Prerequisite = ReasonPrerequisite, p.Toggle
			if got.Reason == ReasonNotFound {
				d.Why = WhyMissingPQ
			}
			return true
		}
	}
	return false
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
