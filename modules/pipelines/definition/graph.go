package definition

import (
	"fmt"
	"slices"
	"strings"
)

// checkNeeds validates the graph the steps' needs make: every need names a step, a step does not need itself or
// name a need twice, no loop exists, and no chain is longer than the limit. It sets each step's Needs, sorted,
// so that the same graph always gives the same definition.
func (p *parser) checkNeeds(steps []*stepRead) {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.step.Name
	}
	valid := validNames(names)
	p.needWhatIsBefore(steps)
	edges, clean := p.needEdges(steps, names, valid)
	for i, s := range steps {
		needs := make([]string, 0, len(edges[i]))
		for _, j := range edges[i] {
			needs = append(needs, names[j])
		}
		slices.Sort(needs)
		s.step.Needs = needs
	}
	if !p.checkCycles(steps, edges) || !clean {
		return
	}
	p.checkChains(steps, edges)
}

// needWhatIsBefore gives a step that runs after a failure, or always, and that writes no needs of its own, the needs it means: every step
// above it in a list, every step of a mapping that is not such a step itself. Only those that no other of them waits for are written, because
// such a step runs once everything before those has ended too.
func (p *parser) needWhatIsBefore(steps []*stepRead) {
	for _, r := range steps {
		if r.step.After == "" || r.hasNeeds {
			continue
		}
		before, waited := []*stepRead{}, map[string]bool{}
		for _, s := range steps {
			if s != r && (r.group > s.group || r.group == 0 && s.step.After == "") {
				before = append(before, s)
				for _, n := range s.needs {
					waited[n.value] = true
				}
			}
		}
		if len(before) == 0 {
			p.fail(r.key, r.path+".when", CodeValue, fmt.Sprintf("no step comes before %q, so there is nothing whose end it could wait for", r.step.Name), "write it below the steps it is for, or name them in needs")
		}
		r.needs = nil
		for _, s := range before {
			if !waited[s.step.Name] {
				r.needs = append(r.needs, listItem{value: s.step.Name, node: r.key, path: r.path + ".needs"})
			}
		}
	}
}

// needEdges reports the needs that name no step, the step itself or a step twice, and returns the valid
// needs of each step, in the order written, as indexes of steps. clean is false when it reported any.
func (p *parser) needEdges(steps []*stepRead, names, valid []string) (edges [][]int, clean bool) {
	byName := map[string]int{}
	for i, name := range names {
		byName[name] = i
	}
	edges = make([][]int, len(steps))
	clean = true
	for i, s := range steps {
		seen := map[string]bool{}
		for _, it := range s.needs {
			j, known := byName[it.value]
			switch {
			case it.value == s.step.Name:
				p.fail(it.node, it.path, CodeNeedsSelf, fmt.Sprintf("the step %q needs itself", it.value), "remove it")
			case !known:
				p.fail(it.node, it.path, CodeNeedsUnknown, fmt.Sprintf("needs %q, but no step has that name", it.value), p.nearStep(it.value, valid))
			case seen[it.value]:
				p.fail(it.node, it.path, CodeNeedsDuplicate, fmt.Sprintf("%q is listed twice", it.value), "remove one")
			default:
				edges[i] = append(edges[i], j)
				seen[it.value] = true
				continue
			}
			clean = false
			seen[it.value] = true
		}
	}
	return edges, clean
}

// nearStep suggests the step a misspelt need meant, or lists the steps.
func (p *parser) nearStep(need string, names []string) string {
	if near := p.nearest(need, names); near != "" {
		return fmt.Sprintf("did you mean %q?", near)
	}
	return "the steps are " + strings.Join(limitList(names, 8), ", ")
}

// validNames keeps the names a step may have: the others are errors already, and are not worth suggesting.
func validNames(names []string) []string {
	var out []string
	for _, n := range names {
		if stepNameRe.MatchString(n) {
			out = append(out, n)
		}
	}
	return out
}

func limitList(names []string, n int) []string {
	if len(names) <= n {
		return names
	}
	return append(slices.Clone(names[:n]), fmt.Sprintf("and %d more", len(names)-n))
}

// checkChains refuses a chain of steps that each need the one before when it is longer than the limit.
func (p *parser) checkChains(steps []*stepRead, edges [][]int) {
	depth := make([]int, len(steps))
	var visit func(i int) int
	visit = func(i int) int {
		if depth[i] != 0 {
			return depth[i]
		}
		best := 0
		for _, j := range edges[i] {
			best = max(best, visit(j))
		}
		depth[i] = best + 1
		return depth[i]
	}
	for i, s := range steps {
		if visit(i) == p.limits.NeedsDepth+1 {
			p.failLimit(s.key, s.path+".needs", "needs_depth", fmt.Sprintf("the step %q is at the end of a chain of %d steps that each need the one before, and the longest allowed is %d", s.step.Name, p.limits.NeedsDepth+1, p.limits.NeedsDepth),
				"let steps that do not depend on each other run side by side")
		}
	}
}

// checkCycles reports each loop once, at the first step of the loop in file order, naming the steps in the
// order they need each other. It returns false when it found one.
func (p *parser) checkCycles(steps []*stepRead, edges [][]int) bool {
	components := loops(edges)
	for _, comp := range components {
		first := slices.Min(comp)
		in := map[int]bool{}
		for _, v := range comp {
			in[v] = true
		}
		loop := shortestLoop(first, edges, in)
		parts := make([]string, len(loop))
		for i, v := range loop {
			parts[i] = steps[v].step.Name + " needs " + steps[loop[(i+1)%len(loop)]].step.Name
		}
		s := steps[first]
		at, node := s.path+".needs", s.key
		next := steps[loop[1%len(loop)]].step.Name
		for _, it := range s.needs {
			if it.value == next {
				at, node = it.path, it.node
				break
			}
		}
		p.fail(node, at, CodeNeedsCycle, "steps need each other in a loop: "+strings.Join(parts, ", "), "remove one of these needs")
	}
	return len(components) == 0
}

// tarjan finds the strongly connected sets of a graph.
type tarjan struct {
	edges      [][]int
	index, low []int
	onStack    []bool
	stack      []int
	counter    int
	components [][]int
}

func (t *tarjan) visit(v int) {
	t.index[v], t.low[v] = t.counter, t.counter
	t.counter++
	t.stack = append(t.stack, v)
	t.onStack[v] = true
	for _, w := range t.edges[v] {
		switch {
		case t.index[w] < 0:
			t.visit(w)
			t.low[v] = min(t.low[v], t.low[w])
		case t.onStack[w]:
			t.low[v] = min(t.low[v], t.index[w])
		}
	}
	if t.low[v] != t.index[v] {
		return
	}
	var comp []int
	for {
		w := t.stack[len(t.stack)-1]
		t.stack = t.stack[:len(t.stack)-1]
		t.onStack[w] = false
		comp = append(comp, w)
		if w == v {
			break
		}
	}
	if len(comp) > 1 {
		t.components = append(t.components, comp)
	}
}

// loops returns the sets of steps that need each other, one for each loop.
func loops(edges [][]int) [][]int {
	t := &tarjan{edges: edges, index: make([]int, len(edges)), low: make([]int, len(edges)), onStack: make([]bool, len(edges))}
	for i := range t.index {
		t.index[i] = -1
	}
	for v := range edges {
		if t.index[v] < 0 {
			t.visit(v)
		}
	}
	return t.components
}

// shortestLoop finds the shortest way from start back to start inside a strongly connected set.
func shortestLoop(start int, edges [][]int, in map[int]bool) []int {
	prev := map[int]int{}
	var queue []int
	push := func(w, from int) {
		if _, seen := prev[w]; !seen {
			prev[w] = from
			queue = append(queue, w)
		}
	}
	for _, w := range edges[start] {
		if in[w] {
			push(w, start)
		}
	}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, w := range edges[v] {
			switch {
			case !in[w]:
			case w == start:
				return pathBack(v, start, prev)
			default:
				push(w, v)
			}
		}
	}
	return []int{start}
}

// pathBack lists the steps from start to v, following prev backwards.
func pathBack(v, start int, prev map[int]int) []int {
	path := []int{start}
	var back []int
	for x := v; x != start; x = prev[x] {
		back = append(back, x)
	}
	slices.Reverse(back)
	return append(path, back...)
}
