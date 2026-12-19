package mask

import (
	"math"
	"slices"
	"sort"
)

// automaton is an Aho-Corasick matcher over bytes, stored compactly: nodes are numbered in breadth-first order, so a node's depth is
// found from where its level starts, and the edges of a node are a sorted run of two parallel arrays. Each node costs 17 bytes: a
// failure link (4), the length of the longest pattern that ends there (4), where its edges start (4) and, for the edge into it, a byte
// and a target (5). It is built once and never changed, so many streams share it.
type automaton struct {
	fail       []int32
	out        []uint32
	edgeStart  []int32
	ebyte      []byte
	eto        []int32
	root       [256]int32
	levelStart []uint32
	longest    int
}

// builder is the trie while it is made: first child and next sibling, so a node with few children costs little.
type builder struct {
	first, next []int32
	ch          []byte
	term        []uint32
}

func (b *builder) add(pattern []byte) {
	node := int32(0)
	for _, c := range pattern {
		child := b.first[node]
		for child != 0 && b.ch[child] != c {
			child = b.next[child]
		}
		if child == 0 {
			child = i32(len(b.ch))
			b.ch = append(b.ch, c)
			b.first = append(b.first, 0)
			b.next = append(b.next, b.first[node])
			b.term = append(b.term, 0)
			b.first[node] = child
		}
		node = child
	}
	b.term[node] = u32(len(pattern))
}

// child returns the child of node on c, or 0 when there is none (the root is never a child).
func (b *builder) child(node int32, c byte) int32 {
	for ch := b.first[node]; ch != 0; ch = b.next[ch] {
		if b.ch[ch] == c {
			return ch
		}
	}
	return 0
}

// i32 and u32 narrow a count of nodes or bytes. A matcher holds at most the 1 MiB of patterns that New allows, so a count never comes
// near the limit; a larger one is held at the limit rather than wrapped.
func i32(n int) int32 {
	if n < 0 || n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

func u32(n int) uint32 {
	if n < 0 || n > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(n)
}

// breadthFirst numbers the trie's nodes in breadth-first order and finds each node's depth and its failure link (in the builder's own
// numbering).
func (b *builder) breadthFirst() (order []int32, depth []uint32, failOld []int32) {
	n := len(b.ch)
	order = make([]int32, 0, n)
	depth = make([]uint32, n)
	failOld = make([]int32, n)
	order = append(order, 0)
	for i := 0; i < len(order); i++ {
		u := order[i]
		for c := b.first[u]; c != 0; c = b.next[c] {
			depth[c] = depth[u] + 1
			if u != 0 {
				failOld[c] = b.failure(failOld, failOld[u], b.ch[c])
			}
			order = append(order, c)
		}
	}
	return order, depth, failOld
}

// failure follows failure links from f until a node has a child on c, and returns that child, or the root.
func (b *builder) failure(links []int32, f int32, c byte) int32 {
	for {
		if t := b.child(f, c); t != 0 {
			return t
		}
		if f == 0 {
			return 0
		}
		f = links[f]
	}
}

// newAutomaton builds the matcher for the patterns, which are not empty.
func newAutomaton(patterns [][]byte) *automaton {
	b := &builder{first: []int32{0}, next: []int32{0}, ch: []byte{0}, term: []uint32{0}}
	longest := 0
	for _, p := range patterns {
		b.add(p)
		longest = max(longest, len(p))
	}
	n := len(b.ch)
	order, depth, failOld := b.breadthFirst()
	newID := make([]int32, n)
	for i, u := range order {
		newID[u] = i32(i)
	}
	a := &automaton{
		fail:       make([]int32, n),
		out:        make([]uint32, n),
		edgeStart:  make([]int32, n+1),
		ebyte:      make([]byte, 0, n-1),
		eto:        make([]int32, 0, n-1),
		levelStart: make([]uint32, 0, longest+2),
		longest:    longest,
	}
	for i, u := range order {
		a.fail[i] = newID[failOld[u]]
		a.out[i] = b.term[u]
		if i > 0 {
			a.out[i] = max(a.out[i], a.out[a.fail[i]])
		}
		for u32(len(a.levelStart)) <= depth[u] {
			a.levelStart = append(a.levelStart, u32(i))
		}
		a.edgeStart[i] = i32(len(a.ebyte))
		var kids []int32
		for c := b.first[u]; c != 0; c = b.next[c] {
			kids = append(kids, c)
		}
		slices.SortFunc(kids, func(x, y int32) int { return int(b.ch[x]) - int(b.ch[y]) })
		for _, k := range kids {
			a.ebyte = append(a.ebyte, b.ch[k])
			a.eto = append(a.eto, newID[k])
		}
	}
	a.edgeStart[n] = i32(len(a.ebyte))
	a.levelStart = append(a.levelStart, u32(n))
	for k := a.edgeStart[0]; k < a.edgeStart[1]; k++ {
		a.root[a.ebyte[k]] = a.eto[k]
	}
	return a
}

// child returns the node reached from node on c, or 0 when no pattern continues that way.
func (a *automaton) child(node int32, c byte) int32 {
	if node == 0 {
		return a.root[c]
	}
	lo, hi := a.edgeStart[node], a.edgeStart[node+1]
	for hi-lo > 8 {
		mid := (lo + hi) / 2
		if a.ebyte[mid] < c {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for ; lo < hi; lo++ {
		if a.ebyte[lo] == c {
			return a.eto[lo]
		}
	}
	return 0
}

// step returns the state after reading c in state st. The work over a whole stream is linear in its length.
func (a *automaton) step(st int32, c byte) int32 {
	for {
		if t := a.child(st, c); t != 0 {
			return t
		}
		if st == 0 {
			return 0
		}
		st = a.fail[st]
	}
}

// depth is the length of the longest suffix of the text read so far that is the start of some pattern, which is how many bytes must be
// kept back because they might begin a match.
func (a *automaton) depth(st int32) int {
	d := sort.Search(len(a.levelStart)-1, func(i int) bool { return a.levelStart[i+1] > u32(int(st)) })
	return d
}
