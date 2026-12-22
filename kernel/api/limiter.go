package api

import (
	"context"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Bucket says how fast one kind of key may make requests.
type Bucket struct {
	// PerSecond is how many requests a second the key earns.
	PerSecond float64
	// Burst is how many it may make at once, and the most it can save up.
	Burst int
}

// BucketConfig configures the default rate limiter.
type BucketConfig struct {
	// Caller limits one caller; Organization limits all the callers of one Organization together.
	Caller, Organization Bucket
	// Ending limits the requests of one caller that end a session, apart from their other requests.
	Ending Bucket
	// Token limits the requests made with one API token, apart from the limit of its holder (Caller).
	Token Bucket
	// Address limits the requests of one network address that are not from a known caller: a request to a route that needs no
	// credential, one with no credential or one whose credential was refused. A request with a credential that was accepted is
	// never counted against its address: the callers of one customer often share one.
	Address Bucket
	// Start limits the ceremonies one address starts; OperatorSignIn the steps of an operator's ceremonies from one address.
	// Both are asked beside Address.
	Start, OperatorSignIn Bucket
	// StartSite limits the ceremonies one IPv6 /48 starts, and StartAll all of them: a started ceremony is a row that lives for
	// minutes, so their rate is what bounds how many are open.
	StartSite, StartAll Bucket
	// AuthFailure limits the refused credentials of one address and one credential (a client that keeps sending a bad one),
	// so a bad client does not lock out the others behind the same address. AuthFailureAddress is the ceiling for all the
	// refused credentials of one address together, a backstop against guessing with a different credential each time; it is
	// much higher.
	AuthFailure, AuthFailureAddress Bucket
	// StreamsPerCaller and StreamsPerOrganization cap the streams open at once for a caller and for all the callers of an
	// Organization; zero is no cap.
	StreamsPerCaller, StreamsPerOrganization int
	// MaxKeys bounds the memory: each kind of key (address, refused credential, refused address, caller, Organization, token, end of a session, start of a ceremony, operator's ceremony) has its
	// own table of at most MaxKeys keys, so one kind can never take room or time from another. Only a key that owes nothing
	// (one a request of which would be treated as the first) is ever forgotten; when a table is full of keys that still owe
	// time, a key it does not know yet is refused for as long as it takes one of them to be free, never longer than its own
	// window (see docs/api.md).
	MaxKeys int
}

// DefaultBuckets is a generous limit that stops a runaway client and nothing else.
func DefaultBuckets() BucketConfig {
	return BucketConfig{
		Caller: Bucket{PerSecond: 50, Burst: 100}, Organization: Bucket{PerSecond: 200, Burst: 400},
		Token:   Bucket{PerSecond: 2, Burst: 120},
		Ending:  Bucket{PerSecond: 1, Burst: 30},
		Address: Bucket{PerSecond: 100, Burst: 200},
		// A whole company may sign in from one address in the morning; an operator is one person.
		Start: Bucket{PerSecond: 2, Burst: 60}, OperatorSignIn: Bucket{PerSecond: 0.1, Burst: 20},
		AuthFailure: Bucket{PerSecond: 0.5, Burst: 10}, AuthFailureAddress: Bucket{PerSecond: 20, Burst: 500},
		StartSite: Bucket{PerSecond: 5, Burst: 200}, StartAll: Bucket{PerSecond: 20, Burst: 1000},
		MaxKeys: 100000, StreamsPerCaller: 8, StreamsPerOrganization: 64,
	}
}

// shardCount is how many independent tables the limiter keeps for each kind of key; a key belongs to one of them by its hash,
// so requests of different keys rarely meet on a lock.
const shardCount = 64

// evictLooks is how many of the least recently used keys a full shard looks at to find one that owes nothing. A key that is
// looked at and still owes time goes to the back, so the next look starts with others: the work is bounded and no key stays
// hidden at the front.
const evictLooks = 8

// kind is a kind of key, with a table of its own.
type kind int

const (
	kindAddress kind = iota
	kindRefused
	kindRefusedAddress
	kindCaller
	kindOrganization
	kindToken
	kindEnding
	kindStart
	kindOperator
	kindStartSite
	kindStartAll
	kinds
)

// slot is the state of one key: its theoretical arrival time (GCRA). A key whose time has passed is as good as absent. The
// entries of a shard are in a list in order of use, so the least recently used one is at the head.
type slot struct {
	name       string
	tat        time.Time
	prev, next *slot
}

// shard is one table: a map for lookup and the list in order of use, both O(1) for every step.
type shard struct {
	mu         sync.Mutex
	m          map[string]*slot
	head, tail *slot
	// steps counts the map and list operations of every call, so a test can show that a call costs a bounded number of them.
	steps uint64
}

func (sh *shard) unlink(e *slot) {
	if e.prev != nil {
		e.prev.next = e.next
	} else {
		sh.head = e.next
	}
	if e.next != nil {
		e.next.prev = e.prev
	} else {
		sh.tail = e.prev
	}
	e.prev, e.next = nil, nil
}

func (sh *shard) pushBack(e *slot) {
	e.prev, e.next = sh.tail, nil
	if sh.tail != nil {
		sh.tail.next = e
	} else {
		sh.head = e
	}
	sh.tail = e
}

// makeRoom forgets one key that owes nothing, looking at no more than evictLooks of the least recently used. It says how long a
// key that is new has to wait when there is none: the time until the soonest of the keys it looked at owes nothing.
func (sh *shard) makeRoom(now time.Time) (ok bool, wait time.Duration) {
	wait = -1
	for i := 0; i < evictLooks && sh.head != nil; i++ {
		e := sh.head
		sh.steps++
		if !e.tat.After(now) {
			sh.unlink(e)
			delete(sh.m, e.name)
			sh.steps += 3
			return true, 0
		}
		if left := e.tat.Sub(now); wait < 0 || left < wait {
			wait = left
		}
		sh.unlink(e)
		sh.pushBack(e)
		sh.steps += 2
	}
	return false, wait
}

type tokenBucket struct {
	clk    clock.Clock
	cfg    BucketConfig
	perMax int
	tables [kinds]*[shardCount]shard
	mu     sync.Mutex
	// open counts the streams that are open, by key.
	open map[string]int
}

// NewTokenBucket makes the default RateLimiter: a limit for each caller, each Organization and each network address, kept in
// the memory of this server (GCRA, the same limit as a token bucket in one number per key). It is per server: behind a load
// balancer a caller may make as many requests as the limit times the number of servers. A clock is passed in so a test can move
// time without waiting. The memory is bounded: each of the eleven kinds of key has a table of at most MaxKeys keys (rounded up
// to the 64 shards), and only a key that owes nothing is forgotten, in constant time, so forgetting never gives a burst back.
func NewTokenBucket(clk clock.Clock, cfg BucketConfig) RateLimiter {
	if cfg.MaxKeys <= 0 {
		cfg.MaxKeys = DefaultBuckets().MaxKeys
	}
	b := &tokenBucket{clk: clk, cfg: cfg, perMax: max(1, (cfg.MaxKeys+shardCount-1)/shardCount), open: map[string]int{}}
	for k := range b.tables {
		var t [shardCount]shard
		for i := range t {
			t[i].m = map[string]*slot{}
		}
		b.tables[k] = &t
	}
	return b
}

// shardOf picks the shard of a name by FNV-1a.
func shardOf(t *[shardCount]shard, name string) *shard {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return &t[h%shardCount]
}

// bucketOf names the key, the table it belongs to and the limit that applies to it.
func (b *tokenBucket) bucketOf(key RateKey) (kind, string, Bucket) {
	switch {
	case key.Address != "" && key.Failed && key.Credential != "":
		return kindRefused, key.Address + "|" + key.Credential, b.cfg.AuthFailure
	case key.Address != "" && key.Failed:
		return kindRefusedAddress, key.Address, b.cfg.AuthFailureAddress
	case key.Every:
		return kindStartAll, "", b.cfg.StartAll
	case key.Address != "":
		return b.bucketOfAddress(key)
	case key.Token != "":
		return kindToken, key.Token, b.cfg.Token
	case key.Organization != "":
		return kindOrganization, key.Organization, b.cfg.Organization
	case key.Ending:
		return kindEnding, key.Caller, b.cfg.Ending
	}
	return kindCaller, key.Caller, b.cfg.Caller
}

// bucketOfAddress is bucketOf for a key of an address whose requests are not refused credentials.
func (b *tokenBucket) bucketOfAddress(key RateKey) (kind, string, Bucket) {
	switch {
	case key.Operator:
		return kindOperator, key.Address, b.cfg.OperatorSignIn
	case key.Site:
		return kindStartSite, key.Address, b.cfg.StartSite
	case key.Start:
		return kindStart, key.Address, b.cfg.Start
	}
	return kindAddress, key.Address, b.cfg.Address
}

func (b *tokenBucket) Allow(_ context.Context, key RateKey) RateDecision {
	k, name, spec := b.bucketOf(key)
	if spec.PerSecond <= 0 || spec.Burst <= 0 {
		return RateDecision{Allowed: true}
	}
	interval := time.Duration(float64(time.Second) / spec.PerSecond)
	window := interval * time.Duration(spec.Burst)
	now := b.clk.Now()
	sh := shardOf(b.tables[k], name)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	e, known := sh.m[name]
	sh.steps++
	tat := now
	if known && e.tat.After(now) {
		tat = e.tat
	}
	next := tat.Add(interval)
	if over := next.Sub(now) - window; over > 0 {
		return RateDecision{Allowed: false, RetryAfter: over, Limit: spec.Burst, Reset: tat.Sub(now)}
	}
	granted := RateDecision{Allowed: true, Limit: spec.Burst, Remaining: int((window - next.Sub(now)) / interval), Reset: next.Sub(now)}
	if key.Peek {
		return granted
	}
	if known {
		sh.unlink(e)
		sh.pushBack(e)
		sh.steps += 2
		e.tat = next
		return granted
	}
	if len(sh.m) >= b.perMax {
		if ok, wait := sh.makeRoom(now); !ok {
			// Full of keys that owe time: this one is refused, and told to come back when one of them is free, but never after
			// more than its own window.
			retry := min(max(wait, interval), window)
			return RateDecision{Allowed: false, RetryAfter: retry, Limit: spec.Burst, Reset: retry}
		}
	}
	e = &slot{name: name, tat: next}
	sh.m[name] = e
	sh.pushBack(e)
	sh.steps += 2
	return granted
}

// Work says how many steps the calls made so far took in all: a test shows that a call costs a bounded number of them.
func (b *tokenBucket) Work() (steps uint64) {
	for _, t := range b.tables {
		for i := range t {
			t[i].mu.Lock()
			steps += t[i].steps
			t[i].mu.Unlock()
		}
	}
	return steps
}

// Size says how many keys are held in all the tables: a test shows that it never passes the bound.
func (b *tokenBucket) Size() (n int) {
	for _, t := range b.tables {
		for i := range t {
			t[i].mu.Lock()
			n += len(t[i].m)
			t[i].mu.Unlock()
		}
	}
	return n
}

// AcquireStream counts a stream against the caller's cap or the Organization's, and refuses it when the cap is reached.
func (b *tokenBucket) AcquireStream(_ context.Context, key RateKey) (func(), RateDecision) {
	name, limit := "c:"+key.Caller, b.cfg.StreamsPerCaller
	if key.Organization != "" {
		name, limit = "o:"+key.Organization, b.cfg.StreamsPerOrganization
	}
	if limit <= 0 {
		return func() {}, RateDecision{Allowed: true}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open[name] >= limit {
		return func() {}, RateDecision{Allowed: false, RetryAfter: time.Second}
	}
	b.open[name]++
	var once sync.Once
	release := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.open[name]--; b.open[name] <= 0 {
				delete(b.open, name)
			}
		})
	}
	return release, RateDecision{Allowed: true}
}
