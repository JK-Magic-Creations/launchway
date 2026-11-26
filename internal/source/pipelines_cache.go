package source

import (
	"container/list"
	"maps"
	"sync"
	"sync/atomic"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// The most a server keeps of parsed pipelines: how many, and how many bytes
// of file text they were parsed from (a parsed pipeline is about as large as
// its text). The same file text is parsed again at every commit that leaves
// the file alone.
const (
	parseCacheEntries = 10000
	parseCacheBytes   = 64 << 20
)

// parseCache remembers what pipeline.Parse made of a file's text, by Git's
// ID of the file: the same ID is always the same bytes, so the result never
// goes stale. It forgets the least recently used entries when it holds too
// many, or too much text. It
// is safe for use by many goroutines and is shared by all the projects of a
// Manager. A nil cache parses every time.
type parseCache struct {
	mu      sync.Mutex
	max     int        // most entries
	maxSize int64      // most bytes of text
	size    int64      // bytes of text now kept
	order   *list.List // most recently used first; holds *parseEntry
	byBlob  map[string]*list.Element
	hits    atomic.Int64
	misses  atomic.Int64
}

type parseEntry struct {
	blob string
	size int64
	pl   *pipeline.Pipeline
	err  error
}

func newParseCache(max int, maxSize int64) *parseCache {
	return &parseCache{max: max, maxSize: maxSize, order: list.New(), byBlob: map[string]*list.Element{}}
}

// parse returns the parse of text, whose Git ID is blob. The pipeline is
// a copy that the caller may change (set its Origin, edit its steps)
// without changing what the next call returns. A parse error is remembered
// as well.
func (c *parseCache) parse(blob, text string) (*pipeline.Pipeline, error) {
	if c == nil {
		return pipeline.Parse([]byte(text))
	}
	if pl, err, ok := c.get(blob); ok {
		c.hits.Add(1)
		return pl, err
	}
	c.misses.Add(1)
	pl, err := pipeline.Parse([]byte(text))
	c.put(blob, int64(len(text)), pl, err)
	if pl != nil {
		pl = copyOf(pl) // the cache keeps the original
	}
	return pl, err
}

// get returns a copy of what is kept for blob, if anything.
func (c *parseCache) get(blob string) (*pipeline.Pipeline, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byBlob[blob]
	if !ok {
		return nil, nil, false
	}
	c.order.MoveToFront(el)
	e := el.Value.(*parseEntry)
	if e.pl == nil {
		return nil, e.err, true
	}
	return copyOf(e.pl), e.err, true
}

// put keeps pl, which the caller must not change.
func (c *parseCache) put(blob string, size int64, pl *pipeline.Pipeline, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byBlob[blob]; ok {
		c.order.MoveToFront(el)
		return
	}
	c.byBlob[blob] = c.order.PushFront(&parseEntry{blob: blob, size: size, pl: pl, err: err})
	c.size += size
	for c.order.Len() > 1 && (c.order.Len() > c.max || c.size > c.maxSize) {
		last := c.order.Back()
		c.order.Remove(last)
		e := last.Value.(*parseEntry)
		delete(c.byBlob, e.blob)
		c.size -= e.size
	}
}

// copyOf returns a copy of a pipeline that a caller may change. Clone copies
// the steps but shares their maps, which a caller could write to, so those
// are copied here too.
func copyOf(pl *pipeline.Pipeline) *pipeline.Pipeline {
	c := pl.Clone()
	for _, s := range c.Steps {
		s.Env = maps.Clone(s.Env)
		s.Secrets = maps.Clone(s.Secrets)
		s.With = maps.Clone(s.With)
		s.Each = maps.Clone(s.Each)
	}
	return c
}

// lookup returns a copy of the parse kept for blob, without needing its text;
// ok is false when there is none.
func (c *parseCache) lookup(blob string) (*pipeline.Pipeline, error, bool) {
	if c == nil {
		return nil, nil, false
	}
	pl, err, ok := c.get(blob)
	if ok {
		c.hits.Add(1)
	}
	return pl, err, ok
}
