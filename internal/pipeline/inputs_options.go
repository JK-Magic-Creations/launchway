package pipeline

// Option lists for run forms. A source is a function that gives every option a
// person may see (the caller supplies one for each source name; this package
// knows none of Git, the Depot or the engine). The resolver around it makes
// the list safe to put in front of a person: the parameters are worked out
// from the other answers, the list is cached briefly and shared by callers
// that ask at the same time, a slow or broken source fails its field alone,
// and what comes back is shaped (filtered by a glob or by semver, sorted,
// searched, paged) in one place so every source behaves the same.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway/internal/expression"
)

// Option is one choice: a value, and what a person reads instead of it.
type Option struct {
	Value       string `json:"value"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// SourceQuery is what a source is asked: which source, the parameters worked
// out from the answers, who is asking (the source gives only what they may see),
// and the answers themselves, for a lookup step that reads them.
type SourceQuery struct {
	// Scope is what the form is for (the project's name): a source reads its
	// repository, its Depot repositories and its Airfields.
	Scope  string
	Source string
	Params map[string]string
	Asker  Asker
	// Input is the input the options are for, and Inputs every answer so far.
	Input  string
	Inputs map[string]string
}

// SourceFunc gives the options of a source, most useful first (a source of
// tags gives the newest first). Returning ErrPreparing says the list is being
// made and will be there soon.
type SourceFunc func(ctx context.Context, q SourceQuery) ([]Option, error)

// ErrPreparing is what a source answers while its list is still being made
// (a lookup step that has not finished): the form shows "preparing the list"
// and asks again.
var ErrPreparing = errors.New("the list is being prepared")

// ErrRefused is what a source answers when it will not give the list to this caller or now (not allowed, over a
// limit): the field says why, and the refusal does not count against the source as a failure.
var ErrRefused = errors.New("refused")

// Status of an option list.
const (
	OptionsReady     = "ready"
	OptionsWaiting   = "waiting"   // an answer it depends on is missing
	OptionsPreparing = "preparing" // a lookup step is making the list
	OptionsFailed    = "failed"
)

// OptionList is a page of options for one field.
type OptionList struct {
	Status  string   `json:"status"`
	Options []Option `json:"options"`
	// Total is how many options match, before paging; Next is the cursor of
	// the next page, empty on the last.
	Total int    `json:"total"`
	Next  string `json:"next,omitempty"`
	// AsOf is when the source was asked, Unix milliseconds.
	AsOf    int64  `json:"as_of,omitempty"`
	Message string `json:"message,omitempty"`
	// WaitingFor names the inputs that must be answered first.
	WaitingFor []string `json:"waiting_for,omitempty"`
}

// Resolver looks options up through the sources it is given.
type Resolver struct {
	Sources map[string]SourceFunc
	// Timeout is the longest one source may take; 5 seconds when 0.
	Timeout time.Duration
	Now     func() time.Time

	*resolverState
}

// resolverState is what a resolver and its With copies share.
type resolverState struct {
	mu      sync.Mutex
	cache   map[string]*cached
	flights map[string]*flight
	broken  map[string]*breaker
}

type cached struct {
	at   time.Time
	ttl  time.Duration
	list []Option
}

type flight struct {
	done chan struct{}
	list []Option
	err  error
}

// breaker stops a source that keeps failing from being called again at once.
type breaker struct {
	fails int
	until time.Time
}

const (
	defaultTTL       = 10 * time.Second
	breakAfter       = 3
	breakFor         = time.Minute
	cacheEntriesKept = 512
)

// NewResolver makes a resolver over sources.
func NewResolver(sources map[string]SourceFunc) *Resolver {
	return &Resolver{Sources: sources, resolverState: &resolverState{cache: map[string]*cached{}, flights: map[string]*flight{}, broken: map[string]*breaker{}}}
}

// With returns a resolver that shares this one's cache and has one more
// source, for the length of a call: a source that depends on the pipeline asked.
func (r *Resolver) With(name string, src SourceFunc) *Resolver {
	c := *r
	c.Sources = make(map[string]SourceFunc, len(r.Sources)+1)
	for k, v := range r.Sources {
		c.Sources[k] = v
	}
	c.Sources[name] = src
	return &c
}

func (r *Resolver) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Request narrows a call: a search text, a cursor from an earlier page and a
// page size (DefaultPageSize when 0, at most MaxPageSize).
type Request struct {
	Search string
	Cursor string
	Limit  int
}

// Options gives a page of the options of an input, for the answers so far.
func (r *Resolver) Options(ctx context.Context, in *Input, answers map[string]string, typed map[string]any, who Asker, rq Request) OptionList {
	list, status := r.full(ctx, in, answers, typed, who)
	if status.Status != OptionsReady {
		return status
	}
	return page(list, in.OptionsFrom, rq, status.AsOf)
}

// full gives every option of the input that a person may see: the unpaged list,
// or a status that says why there is none.
func (r *Resolver) full(ctx context.Context, in *Input, answers map[string]string, typed map[string]any, who Asker) ([]Option, OptionList) {
	of := in.OptionsFrom
	if of == nil {
		return nil, OptionList{Status: OptionsFailed, Options: []Option{}, Message: "this input has no source of options"}
	}
	params, waiting, err := workOutParams(ctx, in, typed, who)
	if err != nil {
		return nil, OptionList{Status: OptionsFailed, Options: []Option{}, Message: err.Error()}
	}
	if len(waiting) > 0 {
		return nil, OptionList{Status: OptionsWaiting, Options: []Option{}, WaitingFor: waiting,
			Message: "choose " + strings.Join(waiting, " and ") + " first"}
	}
	src := r.Sources[of.Source]
	if src == nil {
		return nil, OptionList{Status: OptionsFailed, Options: []Option{}, Message: "this server cannot look up " + of.Source}
	}
	q := SourceQuery{Scope: ScopeOf(ctx), Source: of.Source, Params: params, Asker: who, Input: in.Name, Inputs: answers}
	key := cacheKey(q)
	ttl := defaultTTL
	if of.TTL > 0 {
		ttl = time.Duration(of.TTL) * time.Second
	}
	list, at, err := r.fetch(ctx, src, q, key, ttl)
	switch {
	case errors.Is(err, ErrPreparing):
		return nil, OptionList{Status: OptionsPreparing, Options: []Option{}, Message: "preparing the list"}
	case errors.Is(err, ErrRefused):
		return nil, OptionList{Status: OptionsFailed, Options: []Option{}, Message: strings.TrimPrefix(err.Error(), "refused: ")}
	case err != nil:
		return nil, OptionList{Status: OptionsFailed, Options: []Option{}, Message: failureText(of.Source, err)}
	}
	return shape(list, params, of), OptionList{Status: OptionsReady, AsOf: at.UnixMilli()}
}

func failureText(source string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "could not load the list (" + source + " did not answer in time)"
	}
	return "could not load the list (" + clipText(err.Error(), 200) + ")"
}

// workOutParams evaluates the parameters of a source. A parameter that reads an
// answer which is not given yet makes the field wait for it.
func workOutParams(ctx context.Context, in *Input, typed map[string]any, who Asker) (map[string]string, []string, error) {
	params := map[string]string{}
	var waiting []string
	keys := make([]string, 0, len(in.OptionsFrom.With))
	for k := range in.OptionsFrom.With {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := in.OptionsFrom.With[k]
		if p.Expr == "" {
			params[k] = p.Text
			continue
		}
		missing := false
		for _, ref := range refsOf(p.Expr) {
			if v, ok := typed[ref]; ok && (v == nil || v == "") {
				missing = true
				if !slices.Contains(waiting, ref) {
					waiting = append(waiting, ref)
				}
			}
		}
		if missing {
			continue
		}
		v, err := expression.CompileValue(expression.FormEnv, p.Expr)
		if err != nil {
			return nil, nil, fmt.Errorf("the parameter %s of options_from does not work: %v", k, err)
		}
		out, err := v.Evaluate(ctx, formVars(typed, &who, EventManual))
		if err != nil {
			return nil, nil, fmt.Errorf("the parameter %s of options_from failed: %v", k, err)
		}
		if out == nil {
			if len(waiting) == 0 {
				waiting = append(waiting, k)
			}
			continue
		}
		params[k] = expression.Stringify(out)
	}
	sort.Strings(waiting)
	return params, waiting, nil
}

// cacheKey names an answer by what it was asked and of whom: a list is never
// shared between people who may see different things.
func cacheKey(q SourceQuery) string {
	var b strings.Builder
	b.WriteString(q.Scope + "\x00" + q.Source)
	b.WriteByte(0)
	keys := make([]string, 0, len(q.Params))
	for k := range q.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k + "=" + q.Params[k])
		b.WriteByte(0)
	}
	b.WriteString("user=" + q.Asker.User)
	groups := slices.Clone(q.Asker.Groups)
	sort.Strings(groups)
	b.WriteString("|" + strings.Join(groups, ","))
	if q.Source == SourceLookup {
		// These read the answers, or are this input's own.
		b.WriteString("|" + q.Input)
		names := make([]string, 0, len(q.Inputs))
		for n := range q.Inputs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			b.WriteString("|" + n + "=" + q.Inputs[n])
		}
	}
	return b.String()
}

// fetch asks the source, unless a recent answer is kept, a failing source is
// being left alone, or someone else is asking the same thing right now.
func (r *Resolver) fetch(ctx context.Context, src SourceFunc, q SourceQuery, key string, ttl time.Duration) ([]Option, time.Time, error) {
	r.mu.Lock()
	if c, ok := r.cache[key]; ok && r.now().Sub(c.at) < c.ttl {
		r.mu.Unlock()
		return c.list, c.at, nil
	}
	bk := q.Scope + "\x00" + q.Source + "\x00" + paramsKey(q.Params)
	if b := r.broken[bk]; b != nil && r.now().Before(b.until) {
		r.mu.Unlock()
		return nil, time.Time{}, fmt.Errorf("%s failed recently, and is not asked again until %s", q.Source, b.until.Format("15:04:05"))
	}
	if f, ok := r.flights[key]; ok {
		r.mu.Unlock()
		select {
		case <-f.done:
			return f.list, r.now(), f.err
		case <-ctx.Done():
			return nil, time.Time{}, ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	r.flights[key] = f
	r.mu.Unlock()

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	list, err := safely(func() ([]Option, error) { return src(cctx, q) })
	cancel()
	list = clean(list)

	r.mu.Lock()
	delete(r.flights, key)
	at := r.now()
	switch {
	case err == nil:
		delete(r.broken, bk)
		if len(r.cache) >= cacheEntriesKept {
			r.evict()
		}
		r.cache[key] = &cached{at: at, ttl: ttl, list: list}
	case !errors.Is(err, ErrPreparing) && !errors.Is(err, ErrRefused):
		b := r.broken[bk]
		if b == nil {
			b = &breaker{}
			r.broken[bk] = b
		}
		if b.fails++; b.fails >= breakAfter {
			b.until = at.Add(breakFor)
		}
	}
	f.list, f.err = list, err
	r.mu.Unlock()
	close(f.done)
	return list, at, err
}

// paramsKey writes parameters in a fixed order.
func paramsKey(p map[string]string) string {
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + p[k] + "\x00")
	}
	return b.String()
}

// safely runs a source, and turns its panic into an error, so one broken
// source cannot take the server down.
func safely(fn func() ([]Option, error)) (list []Option, err error) {
	defer func() {
		if v := recover(); v != nil {
			list, err = nil, fmt.Errorf("the source failed: %v", v)
		}
	}()
	return fn()
}

// evict drops the entries that have expired, and then the oldest half.
func (r *Resolver) evict() {
	now := r.now()
	for k, c := range r.cache {
		if now.Sub(c.at) >= c.ttl {
			delete(r.cache, k)
		}
	}
	if len(r.cache) < cacheEntriesKept {
		return
	}
	keys := make([]string, 0, len(r.cache))
	for k := range r.cache {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return r.cache[keys[i]].at.Before(r.cache[keys[j]].at) })
	for _, k := range keys[:len(keys)/2] {
		delete(r.cache, k)
	}
}

// clean makes options safe to show: plain text without control characters, of
// bounded length, with no empty value and no value twice, at most MaxOptionsKept.
func clean(in []Option) []Option {
	out := make([]Option, 0, min(len(in), MaxOptionsKept))
	seen := map[string]bool{}
	for _, o := range in {
		o.Value = plain(o.Value, MaxInputValueLen)
		if o.Value == "" || seen[o.Value] {
			continue
		}
		seen[o.Value] = true
		o.Label, o.Description, o.Group = plain(o.Label, MaxOptionLabel), plain(o.Description, 500), plain(o.Group, 100)
		out = append(out, o)
		if len(out) >= MaxOptionsKept {
			break
		}
	}
	return out
}

// plain removes control characters and cuts text to at most n bytes.
func plain(s string, n int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "")
	}
	return s
}

// shape filters and orders a list as the parameters ask: match (a glob) and
// semver (only versions, newest first).
func shape(list []Option, params map[string]string, of *OptionsFrom) []Option {
	out := list
	if g := params["match"]; g != "" {
		re := globRegexp(g)
		out = out[:0:0]
		for _, o := range list {
			if re.MatchString(o.Value) {
				out = append(out, o)
			}
		}
	}
	if params["semver"] == "true" {
		var vs []Option
		for _, o := range out {
			if _, ok := parseVersion(o.Value); ok {
				vs = append(vs, o)
			}
		}
		sort.SliceStable(vs, func(i, j int) bool {
			a, _ := parseVersion(vs[i].Value)
			b, _ := parseVersion(vs[j].Value)
			return a.compare(b) > 0
		})
		out = vs
	}
	return out
}

// globRegexp turns a glob (* any text, ? one character) into a regular expression.
func globRegexp(g string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for _, r := range g {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// page searches a list and cuts one page of it.
func page(list []Option, of *OptionsFrom, rq Request, asOf int64) OptionList {
	if s := strings.ToLower(strings.TrimSpace(rq.Search)); s != "" {
		var hit []Option
		for _, o := range list {
			if strings.Contains(strings.ToLower(o.Value), s) || strings.Contains(strings.ToLower(o.Label), s) ||
				strings.Contains(strings.ToLower(o.Description), s) {
				hit = append(hit, o)
			}
		}
		list = hit
	}
	limit := rq.Limit
	if limit <= 0 {
		limit = DefaultPageSize
	}
	limit = min(limit, MaxPageSize)
	from, _ := strconv.Atoi(rq.Cursor)
	from = max(0, min(from, len(list)))
	to := min(from+limit, len(list))
	out := OptionList{Status: OptionsReady, Options: append([]Option{}, list[from:to]...), Total: len(list), AsOf: asOf}
	if to < len(list) {
		out.Next = strconv.Itoa(to)
	}
	return out
}

// version is a semantic version, as far as ordering needs it.
type version struct {
	nums [3]int
	pre  string
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

func parseVersion(s string) (version, bool) {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range 3 {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		v.nums[i] = n
	}
	v.pre = m[4]
	return v, true
}

// compare orders versions; a release comes after its own prereleases.
func (v version) compare(o version) int {
	for i := range 3 {
		if v.nums[i] != o.nums[i] {
			if v.nums[i] < o.nums[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.pre == o.pre:
		return 0
	case v.pre == "":
		return 1
	case o.pre == "":
		return -1
	}
	return strings.Compare(v.pre, o.pre)
}

// Contains reports whether the list has an option with the value.
func Contains(list []Option, value string) bool {
	return slices.ContainsFunc(list, func(o Option) bool { return o.Value == value })
}

type scopeKey struct{}

// WithScope says what a form is for, so that sources look in the right place.
func WithScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

// ScopeOf is what the context says a form is for.
func ScopeOf(ctx context.Context) string {
	s, _ := ctx.Value(scopeKey{}).(string)
	return s
}
