package definition

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// The list form of steps: steps run top to bottom, each waiting for the one above; a parallel block groups steps
// that run together, and the step after it waits for all of them. needs: says "wait only for these" and may point
// back past earlier steps. Both forms compile to the same graph: after reading, every step has its needs written
// out, and nothing downstream knows which form the file used.

// listWalk is the state of reading one list of steps.
type listWalk struct {
	p     *parser
	def   defaultsRead
	reads []*stepRead
	// group is the position of each step's group: steps of a parallel block share one.
	group map[string]int
	seen  map[string]*yaml.Node
	// prev are the names the next group waits for.
	prev   []string
	groups int
	count  int
	// implicit counts the needs the walk has written for steps that wrote none.
	implicit int
	// stopped is set when a limit was passed: nothing more of the list is read.
	stopped bool
}

func (p *parser) parseStepList(n *yaml.Node, def defaultsRead) []*stepRead {
	w := &listWalk{p: p, def: def, group: map[string]int{}, seen: map[string]*yaml.Node{}}
	for i, item := range n.Content {
		if w.stopped {
			break
		}
		ip := index("steps", i)
		switch {
		case item.Kind != yaml.MappingNode:
			if item.Kind != yaml.AliasNode {
				p.fail(item, ip, CodeType, fmt.Sprintf("%s must be a step or a parallel block, but this is %s", ip, describe(item)),
					"write - name: build, with the step's keys beside it, or - parallel: [ ... ]")
			}
		case wroteKey(item, "parallel"):
			w.block(item, ip)
		default:
			// a step that was not read is not waited for: the file is refused already, and every later need of it
			// would be one more problem saying so
			if r := w.step(item, ip, w.prev); r != nil {
				w.prev = []string{r.step.Name}
			}
			w.groups++
		}
	}
	w.checkOrder()
	return w.reads
}

// block reads a parallel block: a list of at least two steps that start together.
func (w *listWalk) block(item *yaml.Node, ip string) {
	p := w.p
	if len(item.Content) != 2 {
		p.fail(item, ip, CodeValue, "a parallel block is written alone: - parallel: [ ... ]", "put the steps in the list, and write other keys on the steps")
		return
	}
	list := item.Content[1]
	at := join(ip, "parallel")
	if list.Kind != yaml.SequenceNode || len(list.Content) < 2 {
		if list.Kind != yaml.AliasNode {
			p.fail(atKeyIfEmpty(list, item.Content[0]), at, CodeValue, "a parallel block is a list of at least two steps", "a single step is written without the block")
		}
		return
	}
	before := w.prev
	var names []string
	for j, sub := range list.Content {
		if w.stopped {
			return
		}
		sp := index(at, j)
		switch {
		case sub.Kind != yaml.MappingNode:
			if sub.Kind != yaml.AliasNode {
				p.fail(sub, sp, CodeType, fmt.Sprintf("%s must be a step, but this is %s", sp, describe(sub)), "write - name: build, with the step's keys beside it")
			}
		case wroteKey(sub, "parallel"):
			p.fail(sub, sp, CodeValue, "a parallel block cannot hold another parallel block", "list all the steps that run together in one block")
		default:
			if r := w.step(sub, sp, before); r != nil {
				names = append(names, r.step.Name)
			}
		}
	}
	w.prev = names
	w.groups++
}

// step reads one step of the list. implicit are the steps it waits for when it writes no needs.
func (w *listWalk) step(item *yaml.Node, ip string, implicit []string) *stepRead {
	p := w.p
	var nameNode *yaml.Node
	filtered := *item
	filtered.Content = nil
	for i := 0; i+1 < len(item.Content); i += 2 {
		if item.Content[i].Value == "name" && item.Content[i].Tag != "!!merge" {
			if nameNode != nil {
				p.fail(item.Content[i], join(ip, "name"), CodeDuplicateKey, fmt.Sprintf("the key \"name\" is written twice in one step (the first is on line %d)", nameNode.Line), "keep one name")
				continue
			}
			nameNode = item.Content[i+1]
			continue
		}
		filtered.Content = append(filtered.Content, item.Content[i], item.Content[i+1])
	}
	if nameNode == nil || nameNode.Kind != yaml.ScalarNode || isNull(nameNode) {
		p.fail(item, join(ip, "name"), CodeRequired, "a step in a list needs a name", "write name: build, so that other steps can say needs: [build]")
		return nil
	}
	if w.count >= p.limits.Steps {
		w.stop(item, "steps", fmt.Sprintf("the file writes more than %d steps", p.limits.Steps), "split the pipeline into several files")
		return nil
	}
	w.count++
	if prev := w.seen[nameNode.Value]; prev != nil {
		p.fail(nameNode, join("steps", nameNode.Value), CodeDuplicateKey, fmt.Sprintf("the step name %q is used twice (the first is on line %d)", nameNode.Value, prev.Line), "give each step its own name, also inside parallel blocks")
		return nil
	}
	w.seen[nameNode.Value] = nameNode
	w.group[nameNode.Value] = w.groups
	r := p.parseStep(nameNode, &filtered, w.def)
	if r == nil {
		return nil
	}
	if !wroteKey(&filtered, "needs") {
		if w.implicit += len(implicit); w.implicit > p.limits.ImplicitNeeds {
			w.stop(item, "implicit_needs", fmt.Sprintf("the order of the list makes more than %d needs: every step after a parallel block waits for every step of it", p.limits.ImplicitNeeds),
				"write needs: on the steps after a large block, or put one step between two blocks")
			return nil
		}
		r.needs = nil
		for _, name := range implicit {
			r.needs = append(r.needs, listItem{value: name, node: nameNode, path: join(r.path, "needs")})
		}
	}
	r.group = w.groups + 1
	w.reads = append(w.reads, r)
	return r
}

// stop reports a limit and ends the walk.
func (w *listWalk) stop(item *yaml.Node, limit, msg, hint string) {
	w.p.failLimit(item, "steps", limit, msg, hint)
	w.stopped = true
}

// checkOrder refuses a needs that names a step of the same block or a later one: the list runs downward, and a
// step cannot wait for what comes after it.
func (w *listWalk) checkOrder() {
	for _, r := range w.reads {
		for _, need := range r.needs {
			g, known := w.group[need.value]
			if known && g >= w.group[r.step.Name] && need.value != r.step.Name {
				w.p.fail(need.node, need.path, CodeNeedsUnknown, fmt.Sprintf("%q is not above this step: a step waits only for steps that come before it, and steps of one parallel block do not wait for each other", need.value),
					"move the step above, or remove the need")
			}
		}
	}
}
