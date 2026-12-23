package eval

import "strings"

// kind of a scalar attribute or clause value.
type kind uint8

const (
	kNone kind = iota // not comparable: a map, a struct, nil, anything unknown
	kString
	kNumber
	kBool
)

// scalar is a string, a number or a boolean, held without boxing.
type scalar struct {
	k kind
	s string
	f float64
	b bool
}

func scalarOf(v any) scalar {
	switch x := v.(type) {
	case string:
		return scalar{k: kString, s: x}
	case bool:
		return scalar{k: kBool, b: x}
	}
	if f, ok := number(v); ok {
		return scalar{k: kNumber, f: f}
	}
	return scalar{}
}

// same compares two values of the same type; a string never equals a number.
func same(a, b any) bool {
	x, y := scalarOf(a), scalarOf(b)
	if x.k == kNone || x.k != y.k {
		return false
	}
	switch x.k {
	case kString:
		return x.s == y.s
	case kNumber:
		return x.f == y.f
	}
	return x.b == y.b
}

// matchClause reports whether a clause matches the context.
func (r *run) matchClause(c *Clause, depth int) bool {
	ok, known := r.clauseTrue(c, depth)
	if !known || r.oversize {
		return false // a clause that cannot be read is false whatever Negate says
	}
	return ok != c.Negate
}

// clauseTrue returns whether the clause holds before negation. known is false when the attribute has a type that cannot be
// compared: such a clause never matches, negated or not.
func (r *run) clauseTrue(c *Clause, depth int) (ok, known bool) {
	if len(c.Values) > MaxValues {
		r.oversize = true
		return false, false
	}
	if c.Op == OpInSegment {
		if depth > 0 { // a segment does not name another, as CheckSegment says: one that does is past a bound
			r.oversize = true
			return false, false
		}
		for _, v := range c.Values {
			name, isName := v.(string)
			if !isName {
				continue
			}
			if seg, found := r.rs.Segments[name]; found && r.inSegment(&seg, depth) {
				return true, true
			}
		}
		return false, true
	}
	have, present := r.ctx[c.Attribute]
	if !present || have == nil {
		return false, true
	}
	if c.Op == OpExists {
		return true, true
	}
	if strings.HasPrefix(c.Op, "semver_") && !versionsRead(have, c.Values) {
		return false, false
	}
	if ok, handled := r.matchList(c, have); handled {
		return ok, !r.oversize
	}
	s := scalarOf(have)
	if s.k == kNone {
		return false, false
	}
	return r.matchOne(c.Op, s, c.Values), true
}

// matchList handles a list attribute, which matches when any element does; handled is false when have is not a list. A list longer
// than maxListScan is past a bound: it is not cut and read in part, which could make a negated clause true for a member of the
// list that was never looked at.
func (r *run) matchList(c *Clause, have any) (ok, handled bool) {
	switch list := have.(type) {
	case []any:
		if len(list) > maxListScan {
			r.oversize = true
			return false, true
		}
		for _, el := range list {
			if r.matchOne(c.Op, scalarOf(el), c.Values) {
				return true, true
			}
		}
		return false, true
	case []string:
		if len(list) > maxListScan {
			r.oversize = true
			return false, true
		}
		for _, el := range list {
			if r.matchOne(c.Op, scalar{k: kString, s: el}, c.Values) {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

func (r *run) matchOne(op string, have scalar, values []any) bool {
	switch op {
	case OpEquals:
		return len(values) > 0 && sameScalar(have, scalarOf(values[0]))
	case OpIn:
		for _, v := range values {
			if sameScalar(have, scalarOf(v)) {
				return true
			}
		}
		return false
	case OpPrefix, OpSuffix, OpContains:
		return matchText(op, have, values)
	case OpNumberEq, OpNumberLt, OpNumberLte, OpNumberGt, OpNumberGte:
		return matchNumber(op, have, values)
	case OpSemverEq, OpSemverLt, OpSemverLte, OpSemverGt, OpSemverGte:
		return r.matchSemver(op, have, values)
	}
	return false
}

func sameScalar(x, y scalar) bool {
	if x.k == kNone || x.k != y.k {
		return false
	}
	switch x.k {
	case kString:
		return x.s == y.s
	case kNumber:
		return x.f == y.f
	}
	return x.b == y.b
}

func matchText(op string, have scalar, values []any) bool {
	if have.k != kString {
		return false
	}
	s := have.s
	for _, v := range values {
		t, ok := v.(string)
		if !ok {
			continue
		}
		switch {
		case op == OpPrefix && strings.HasPrefix(s, t), op == OpSuffix && strings.HasSuffix(s, t), op == OpContains && strings.Contains(s, t):
			return true
		}
	}
	return false
}

func matchNumber(op string, have scalar, values []any) bool {
	if have.k != kNumber || len(values) == 0 {
		return false
	}
	want := scalarOf(values[0])
	if want.k != kNumber {
		return false
	}
	a, b := have.f, want.f
	switch op {
	case OpNumberEq:
		return a == b
	case OpNumberLt:
		return a < b
	case OpNumberLte:
		return a <= b
	case OpNumberGt:
		return a > b
	}
	return a >= b
}

func (r *run) matchSemver(op string, have scalar, values []any) bool {
	if have.k != kString || len(values) == 0 {
		return false
	}
	b, ok := values[0].(string)
	if !ok {
		return false
	}
	if len(have.s) > MaxVersionBytes || len(b) > MaxVersionBytes {
		r.oversize = true // a version past the bound is an error, never a comparison that could not be made
		return false
	}
	cmp, ok := CompareSemver(have.s, b)
	if !ok {
		return false
	}
	switch op {
	case OpSemverEq:
		return cmp == 0
	case OpSemverLt:
		return cmp < 0
	case OpSemverLte:
		return cmp <= 0
	case OpSemverGt:
		return cmp > 0
	}
	return cmp >= 0
}

func (r *run) inSegment(seg *Segment, depth int) bool {
	if len(seg.Included)+len(seg.Excluded) > MaxSegmentKeys || len(seg.Rules) > MaxRules {
		r.oversize = true
		return false
	}
	if key := scalarOf(r.ctx["key"]); key.k != kNone {
		var text [64]byte
		k := keyText(text[:0], key)
		if len(k) > 0 {
			for _, e := range seg.Excluded {
				if e == string(k) {
					return false
				}
			}
			for _, e := range seg.Included {
				if e == string(k) {
					return true
				}
			}
		}
	}
	for i := range seg.Rules {
		if r.allMatch(seg.Rules[i].Clauses, depth+1) {
			return true
		}
	}
	return false
}

// keyText renders a context key as the text that segments list.
func keyText(b []byte, s scalar) []byte {
	switch s.k {
	case kString:
		return append(b, s.s...)
	case kBool:
		if s.b {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	}
	return appendNumber(b, s.f)
}

func (r *run) allMatch(cs []Clause, depth int) bool {
	if len(cs) > MaxClauses {
		r.oversize = true
		return false
	}
	for i := range cs {
		if !r.matchClause(&cs[i], depth) {
			return false
		}
	}
	return true
}
