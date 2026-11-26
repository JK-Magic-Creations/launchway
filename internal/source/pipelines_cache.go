package source

import (
	"container/list"
	"sync"
	"sync/atomic"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// parseCacheSize is how many parsed pipelines a server keeps. A parsed
// pipeline is small, and the same file text is parsed again at every commit
// that leaves the file alone.
const parseCacheSize = 10000

// parseCache remembers what pipeline.Parse made of a file's text, by Git's
// ID of the file: the same ID is always the same bytes, so the result never
// goes stale. It forgets the least recently used entry when it is full. It
// is safe for use by many goroutines and is shared by all the projects of a
// Manager. A nil cache parses every time.
type parseCache struct {
	mu     sync.Mutex
	max    int
	order  *list.List // most recently used first; holds *parseEntry
	byBlob map[string]*list.Element
	hits   atomic.Int64
	misses atomic.Int64
}

type parseEntry struct {
	blob string
	pl   *pipeline.Pipeline
	err  error
}

func newParseCache(max int) *parseCache {
	return &parseCache{max: max, order: list.New(), byBlob: map[string]*list.Element{}}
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
	c.put(blob, pl, err)
	if pl != nil {
		pl = pl.Clone()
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
	return e.pl.Clone(), e.err, true
}

func (c *parseCache) put(blob string, pl *pipeline.Pipeline, err error) {
	if pl != nil {
		pl = pl.Clone() // the caller keeps the original
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byBlob[blob]; ok {
		c.order.MoveToFront(el)
		return
	}
	c.byBlob[blob] = c.order.PushFront(&parseEntry{blob: blob, pl: pl, err: err})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.byBlob, last.Value.(*parseEntry).blob)
	}
}
