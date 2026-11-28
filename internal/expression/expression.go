// Package expression evaluates the expressions of event filters, run
// triggers, dedupe keys and input mappings. Launchway embeds exactly two
// expression languages and never a third:
//
//   - CEL decides. Wherever an expression answers yes or no (an event filter,
//     a condition) it is CEL, which is typed, has no side effects and has a
//     known cost.
//   - expr produces. Wherever an expression makes a value (an input mapping, a
//     dedupe key, a name, message text) it is expr, which reads like a small
//     program and makes text and lists easily.
//
// The schema, not the author, decides which language a field takes: Check
// refuses the wrong one before anything runs. Both languages see the same
// names (an Env lists them) and the same helper functions (see helpers.go).
//
// A value that is missing is null in both languages, never an error, when it
// is read with the helper at(value, "a.b.0"), which walks a path and gives null
// where the path ends. The languages' own access (body.a.b) is strict: it fails
// on a missing field. CEL's optional access (body.?a.?b.orValue(null)) and
// expr's body?.a?.b give null for a missing field, but fail where the path
// meets something that is not an object, so the converter and the docs use at.
// Evaluation has no side effects and no input or output. It is limited in the
// size of the text, the work done (a cost limit in CEL, a nesting rule and a
// memory budget in expr, and a meter that every helper charges in both), the
// time taken (EvalTimeout, which every helper checks) and the evaluations that
// run at once in the process.
package expression

import (
	"container/list"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Limits. They are the least that every caller gets; the old language of
// events had a thousand characters, a nesting of 24 and 5000 steps.
const (
	// MaxLength is the longest expression text, in characters.
	MaxLength = 1000
	// MaxDepth is how deeply an expression may nest.
	MaxDepth = 24
	// MaxCost is the work one CEL evaluation may do, in CEL's cost units (about one a
	// step; the helpers count more for long text).
	MaxCost = 20000
	// EvalTimeout is the time one evaluation may take.
	EvalTimeout = 500 * time.Millisecond
	// MaxText is the longest text a helper makes.
	MaxText = 64 << 10
	// MaxProgramNodes is how large an expr program may be.
	MaxProgramNodes = 400
	// memoryBudget is expr's allowance for what one evaluation allocates, in values.
	memoryBudget = 100000
	// CacheSize is how many compiled expressions are kept.
	CacheSize = 2048
)

// Language names a language.
type Language string

// The two languages.
const (
	CEL  Language = "CEL"
	Expr Language = "expr"
)

// Env is a context: the names an expression may use. The names and their
// types (any) are the same in both languages.
type Env struct {
	id    string // names the context in the compile cache: unique for each Env, whatever its names
	names []string
	plain map[string]bool // names that always hold text, not JSON values
	once  sync.Once
	cel   *celEnv
	celEr error
}

var envSerial atomic.Uint64

// NewEnv makes an environment of the given names.
func NewEnv(names ...string) *Env {
	return &Env{id: fmt.Sprintf("%d:%s", envSerial.Add(1), strings.Join(names, ",")), names: append([]string(nil), names...)}
}

// withText says that the named values are always text, which lets expr check what is done with them.
func (e *Env) withText(names ...string) *Env {
	e.plain = map[string]bool{}
	for _, n := range names {
		e.plain[n] = true
	}
	return e
}

// The contexts Launchway has: an event source's call, and a run's result.
var (
	// EventEnv is the context of an event source: the body, the headers and the source's name.
	EventEnv = NewEnv("body", "headers", "source").withText("source")
	// ResultEnv is the context of a trigger on a run or a launch: the run, what it shared, and the launch.
	ResultEnv = NewEnv("run", "outputs", "launch")
	// FormEnv is the context of a run form: the answers given so far (every input is a name in it, null while
	// unanswered), the person asking, and the run's event. A field is shown when a CEL decision over it is true,
	// and an option list or a default is made by expr over it.
	FormEnv = NewEnv("inputs", "me", "run")
)

// Names lists the names the context has.
func (e *Env) Names() []string { return append([]string(nil), e.names...) }

// activation makes every name present: a name the caller did not give is null.
func (e *Env) activation(vars map[string]any) map[string]any {
	a := make(map[string]any, len(e.names))
	for _, n := range e.names {
		a[n] = vars[n]
	}
	return a
}

// cache keeps compiled programs, so that many pipelines using the same
// expression compile it once. It is bounded; the least recently used goes.
// It is split into shards, each with its own lock, so that evaluations of
// different expressions on many processors do not wait for one another.
type cache struct {
	shards [cacheShards]shard
}

const cacheShards = 16

type shard struct {
	mu    sync.Mutex
	order *list.List
	items map[string]*list.Element
}

type cacheEntry struct {
	key string
	val any
}

var programs = newCache()

func newCache() *cache {
	c := &cache{}
	for i := range c.shards {
		c.shards[i] = shard{order: list.New(), items: map[string]*list.Element{}}
	}
	return c
}

func (c *cache) shardOf(key string) *shard {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return &c.shards[h.Sum32()%cacheShards]
}

func (c *cache) get(key string) (any, bool) {
	s := c.shardOf(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.items[key]; ok {
		s.order.MoveToFront(el)
		return el.Value.(*cacheEntry).val, true
	}
	return nil, false
}

func (c *cache) put(key string, val any) {
	s := c.shardOf(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.items[key]; ok {
		s.order.MoveToFront(el)
		return
	}
	s.items[key] = s.order.PushFront(&cacheEntry{key, val})
	for s.order.Len() > CacheSize/cacheShards {
		last := s.order.Back()
		s.order.Remove(last)
		delete(s.items, last.Value.(*cacheEntry).key)
	}
}

// CacheLen is how many compiled expressions are kept now.
func CacheLen() int {
	n := 0
	for i := range programs.shards {
		s := &programs.shards[i]
		s.mu.Lock()
		n += s.order.Len()
		s.mu.Unlock()
	}
	return n
}

func cacheKey(l Language, env *Env, text string) string {
	return string(l) + "\x00" + env.id + "\x00" + text
}

func checkText(text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("the expression is empty")
	}
	if len(text) > MaxLength {
		return fmt.Errorf("the expression is longer than %d characters", MaxLength)
	}
	return nil
}
