package graph

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// How says how a node or an edge was established, so an approximation is never taken for a fact.
type How string

const (
	// Observed means the platform saw it happen (a build made this image, a Launch put it in that environment).
	Observed How = "observed"
	// Declared means a person said so (a requirements file, a correction).
	Declared How = "declared"
	// Rule means a rule of the platform derived it from other facts; it is as good as the rule.
	Rule How = "rule"
	// AI means a model derived it. Reserved: the writer refuses it (ErrReserved) until the part that derives it, and the way its answers
	// are shown apart, exist.
	AI How = "ai"
)

func (h How) valid() bool { return h == Observed || h == Declared || h == Rule }

// PropType is the type of a property a kind declares.
type PropType string

// The types of a property: text, a whole number, a truth value, and an instant (kept as RFC 3339 text in UTC).
const (
	PropString PropType = "string"
	PropInt    PropType = "int"
	PropBool   PropType = "bool"
	PropTime   PropType = "time"
)

// Prop is a property a kind of node or edge declares: its name, its type, and for a string the most bytes it holds (zero is the
// setting MaxStringBytes).
type Prop struct {
	Name string
	Type PropType
	Max  int
}

// NodeKind is a kind of node a kernel part or a module declares: the owner's name, a dot and a name ("git.repository").
type NodeKind struct {
	Name    string
	Explain string
	Props   []Prop
	// Evidenced makes a node of the kind hold while any source says it (Units.SayIn), and only then: it is not written directly. Its
	// properties belong to each piece of evidence, not to the node, so two sources never fight.
	Evidenced bool
}

// EdgeKind is a kind of directed edge: the kinds of node it may go from and to (of any owner) and its properties.
type EdgeKind struct {
	Name     string
	Explain  string
	From, To []string
	Props    []Prop
	// MaxSpans, for a kernel part's kind only, is the most spans one edge of the kind may have in place of Settings.MaxEdgeSpans (zero
	// keeps the setting). The edge of a resource held in a Project is made and ended by the acts of people, each recorded, so it is
	// given a high cap, not the setting that holds a writer that makes an edge flap: no cap would let one grow without bound.
	MaxSpans int
	// Pins, for a kernel part's kind only, makes an edge of the kind hold its far end in place: while it holds, the node it points at
	// cannot be removed by its owner (ErrStillHeld). The part that holds a resource in a Project says so, so a module cannot remove
	// the node of a resource the register still places, and the graph and the register keep agreeing.
	Pins bool
	// KeepsEveryGap makes an edge of the kind never reopen, whatever Settings.ReopenGap says: each time it holds is a span of its
	// own, for an edge whose gaps matter (where a resource was, and when).
	KeepsEveryGap bool
	// Evidenced makes an edge of the kind hold while any source says it (Units.SayIn), and only then: it is not written directly and
	// has no properties.
	Evidenced bool
}

// Shared is a kind of node or of edge a kernel part lets modules read though they did not declare it and do not need its owner: a
// module opts in by name (Manifest.GraphReads). A module that reads it sees only the properties listed here, never the others; and
// it sees an edge of a shared kind only when the node at its other end is of a kind the module reads.
type Shared struct {
	Kind  string
	Props []string
}

// Decl is what an owner declares of the graph: in a module's manifest, or by a kernel part when the server is composed. Shared is for
// a kernel part: a module's declaration with any is refused.
type Decl struct {
	Nodes  []NodeKind
	Edges  []EdgeKind
	Shared []Shared
}

// AnyResource stands, as an end of an edge kind, for every kind of resource the declaring owner may name: the kinds of resource of the
// modules in the set that its needs reach (a kernel part's, every module's). It is resolved when the server is composed (ResolveDecl),
// so the catalog the writer checks against holds the kinds, never the word.
const AnyResource = "*resource"

// Limits of a declaration. They bound what one kind costs to check and to store, and are not settings of a running server: a
// declaration is code, reviewed with the code.
const (
	// MaxPropsPerKind is the most properties one kind declares.
	MaxPropsPerKind = 32
	// MaxEndKinds is the most kinds of node one end of an edge kind names.
	MaxEndKinds = 64
	// maxKindBytes is the longest kind, as the tables hold it.
	maxKindBytes = 80
)

var (
	ownerName = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
	kindName  = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	propName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

type nodeDecl struct {
	owner string
	kind  NodeKind
}

type edgeDecl struct {
	owner string
	kind  EdgeKind
}

// Registry is the catalog of kinds of the graph: every kind is declared once, by its owner, before the graph is used, and the
// catalog is sealed before any write (Seal).
type Registry struct {
	mu     sync.RWMutex
	owners map[string]bool
	nodes  map[string]nodeDecl
	edges  map[string]edgeDecl
	shared map[string][]string
	sealed bool
}

// NewRegistry makes an empty catalog.
func NewRegistry() *Registry {
	return &Registry{owners: map[string]bool{}, nodes: map[string]nodeDecl{}, edges: map[string]edgeDecl{}, shared: map[string][]string{}}
}

// Declare adds what an owner declares. Every kind starts with the owner's name and a dot; a kind is declared once; an owner
// declares once; the catalog must not be sealed. Nothing is added when anything is refused (ErrDeclaration).
func (r *Registry) Declare(owner string, d Decl) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.sealed:
		return fmt.Errorf("%w: the catalog is sealed", ErrDeclaration)
	case !ownerName.MatchString(owner):
		return fmt.Errorf("%w: owner %q is not a name of a kernel part or a module", ErrDeclaration, owner)
	case r.owners[owner]:
		return fmt.Errorf("%w: owner %s declares twice", ErrDeclaration, owner)
	}
	seen := map[string]bool{}
	for _, k := range d.Nodes {
		if err := r.checkKind(owner, k.Name, k.Props, seen); err != nil {
			return err
		}
	}
	for _, k := range d.Edges {
		if err := r.checkKind(owner, k.Name, k.Props, seen); err != nil {
			return err
		}
		if err := checkEnds(k); err != nil {
			return err
		}
		if k.Evidenced && len(k.Props) > 0 {
			return fmt.Errorf("%w: edge kind %s holds by evidence and so has no properties", ErrDeclaration, k.Name)
		}
	}
	if err := checkShared(owner, d); err != nil {
		return err
	}
	r.owners[owner] = true
	for _, sh := range d.Shared {
		r.shared[sh.Kind] = slices.Clone(sh.Props)
	}
	for _, k := range d.Nodes {
		r.nodes[k.Name] = nodeDecl{owner: owner, kind: k}
	}
	for _, k := range d.Edges {
		r.edges[k.Name] = edgeDecl{owner: owner, kind: k}
	}
	return nil
}

// checkShared says whether what an owner shares is its own kinds, each once, with properties the kind declares.
func checkShared(owner string, d Decl) error {
	seen := map[string]bool{}
	for _, sh := range d.Shared {
		var props []Prop
		switch i, j := slices.IndexFunc(d.Nodes, func(k NodeKind) bool { return k.Name == sh.Kind }), slices.IndexFunc(d.Edges, func(k EdgeKind) bool { return k.Name == sh.Kind }); {
		case seen[sh.Kind]:
			return fmt.Errorf("%w: kind %s is shared twice", ErrDeclaration, sh.Kind)
		case i >= 0:
			props = d.Nodes[i].Props
		case j >= 0:
			props = d.Edges[j].Props
		default:
			return fmt.Errorf("%w: %s shares kind %s, which it does not declare", ErrDeclaration, owner, sh.Kind)
		}
		seen[sh.Kind] = true
		for _, name := range sh.Props {
			if !slices.ContainsFunc(props, func(p Prop) bool { return p.Name == name }) {
				return fmt.Errorf("%w: %s shares property %s of %s, which the kind does not declare", ErrDeclaration, owner, name, sh.Kind)
			}
		}
	}
	return nil
}

// checkKind says whether a kind of the owner may be declared: its name, that no kind of that name is declared, its properties.
// seen holds the names this declaration has taken so far, so a name given twice in one declaration is refused.
func (r *Registry) checkKind(owner, name string, props []Prop, seen map[string]bool) error {
	switch {
	case len(name) > maxKindBytes || !kindName.MatchString(name) || !strings.HasPrefix(name, owner+"."):
		return fmt.Errorf("%w: kind %q is not the owner %s's name, a dot and a name", ErrDeclaration, name, owner)
	case seen[name] || r.nodes[name].owner != "" || r.edges[name].owner != "":
		return fmt.Errorf("%w: kind %s is declared twice", ErrDeclaration, name)
	case len(props) > MaxPropsPerKind:
		return fmt.Errorf("%w: kind %s declares more than %d properties", ErrDeclaration, name, MaxPropsPerKind)
	}
	seen[name] = true
	return checkProps(name, props)
}

// checkProps says whether the properties of a kind are named and typed as the catalog allows, each name given once.
func checkProps(name string, props []Prop) error {
	names := map[string]bool{}
	for _, p := range props {
		switch {
		case !propName.MatchString(p.Name) || names[p.Name]:
			return fmt.Errorf("%w: kind %s: property %q is not a name or is declared twice", ErrDeclaration, name, p.Name)
		case p.Type != PropString && p.Type != PropInt && p.Type != PropBool && p.Type != PropTime:
			return fmt.Errorf("%w: kind %s: property %s has no type", ErrDeclaration, name, p.Name)
		case p.Max < 0 || (p.Max > 0 && p.Type != PropString):
			return fmt.Errorf("%w: kind %s: property %s: only a string has a most bytes, and it is not negative", ErrDeclaration, name, p.Name)
		}
		names[p.Name] = true
	}
	return nil
}

// checkEnds says whether each end of an edge kind names one to MaxEndKinds kinds of node, each a valid kind name.
func checkEnds(k EdgeKind) error {
	for _, end := range [][]string{k.From, k.To} {
		if len(end) == 0 || len(end) > MaxEndKinds || slices.ContainsFunc(end, func(s string) bool { return s != AnyResource && !kindName.MatchString(s) }) {
			return fmt.Errorf("%w: edge kind %s: each end names 1 to %d kinds of node", ErrDeclaration, k.Name, MaxEndKinds)
		}
	}
	return nil
}

// Seal ends the declarations: every end of every edge kind must name a declared kind of node. After it the catalog only reads.
func (r *Registry) Seal() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, e := range r.edges {
		for _, n := range slices.Concat(e.kind.From, e.kind.To) {
			if r.nodes[n].owner == "" {
				return fmt.Errorf("%w: edge kind %s names kind of node %s, which nobody declares", ErrDeclaration, name, n)
			}
		}
	}
	r.sealed = true
	return nil
}

func (r *Registry) isSealed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sealed
}

func (r *Registry) node(kind string) (nodeDecl, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.nodes[kind]
	return d, ok
}

// pinning are the kinds of edge that hold their far end in place (EdgeKind.Pins).
func (r *Registry) pinning() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for k, d := range r.edges {
		if d.kind.Pins {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func (r *Registry) edge(kind string) (edgeDecl, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.edges[kind]
	return d, ok
}

// touching are the kinds of edge of one owner that may go out of and into a kind of node: the kinds a removal of such a node by that
// owner ends. The edges other owners drew to or from the node are theirs: they stay, pointing at a node that has ended.
func (r *Registry) touching(node, owner string) (out, in []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, e := range r.edges {
		if e.owner != owner {
			continue
		}
		if slices.Contains(e.kind.From, node) {
			out = append(out, name)
		}
		if slices.Contains(e.kind.To, node) {
			in = append(in, name)
		}
	}
	slices.Sort(out)
	slices.Sort(in)
	return out, in
}

// touchingAny are the kinds of edge, of any owner, that may go out of and into a kind of node.
func (r *Registry) touchingAny(node string) (out, in []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, e := range r.edges {
		if slices.Contains(e.kind.From, node) {
			out = append(out, name)
		}
		if slices.Contains(e.kind.To, node) {
			in = append(in, name)
		}
	}
	slices.Sort(out)
	slices.Sort(in)
	return out, in
}

// sharedKind says whether a kind is shared and which of its properties a module that reads it sees.
func (r *Registry) sharedKind(kind string) ([]string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.shared[kind]
	return p, ok
}

// nodeKindsOf are the kinds of node of the owners given, in the order of their names.
func (r *Registry) nodeKindsOf(owners []string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for name, d := range r.nodes {
		if slices.Contains(owners, d.owner) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// ResolveDecl is the declaration with each end that names AnyResource given the kinds of resource instead, in the order of their names
// and without a kind twice. An edge kind whose end has no kind to stand for is left out: nothing could be written on it. The
// declaration given is not changed. What it shares of a kind that is left out is left out with it.
func ResolveDecl(d Decl, resources []string) Decl {
	names := slices.Clone(resources)
	slices.Sort(names)
	names = slices.Compact(names)
	out := Decl{Nodes: slices.Clone(d.Nodes)}
	for _, e := range d.Edges {
		from, to := resolveEnd(e.From, names), resolveEnd(e.To, names)
		if len(from) == 0 || len(to) == 0 {
			continue
		}
		e.From, e.To = from, to
		out.Edges = append(out.Edges, e)
	}
	for _, sh := range d.Shared {
		if slices.ContainsFunc(out.Nodes, func(k NodeKind) bool { return k.Name == sh.Kind }) || slices.ContainsFunc(out.Edges, func(k EdgeKind) bool { return k.Name == sh.Kind }) {
			out.Shared = append(out.Shared, sh)
		}
	}
	return out
}

// resolveEnd is one end of an edge kind with AnyResource replaced by the kinds of resource.
func resolveEnd(end, resources []string) []string {
	if !slices.Contains(end, AnyResource) {
		return slices.Clone(end)
	}
	out := slices.DeleteFunc(slices.Clone(end), func(s string) bool { return s == AnyResource })
	out = append(out, resources...)
	slices.Sort(out)
	return slices.Compact(out)
}

// CheckDecl says whether the owner may declare this: the names, the properties and the ends, with AnyResource allowed as an end. It
// declares nothing. A module's manifest is held to it when the modules are loaded.
func CheckDecl(owner string, d Decl) error {
	if len(d.Shared) > 0 {
		return fmt.Errorf("%w: only a kernel part shares kinds", ErrDeclaration)
	}
	for _, e := range d.Edges {
		if e.MaxSpans != 0 || e.Pins {
			return fmt.Errorf("%w: only a kernel part sets the cap on the spans of a kind of edge or lets it hold a node in place", ErrDeclaration)
		}
		if err := checkEnds(e); err != nil {
			return err
		}
	}
	return NewRegistry().Declare(owner, ResolveDecl(d, []string{owner + ".resource"}))
}

// NodeKind is the declaration of a kind of node, and whether it is declared.
func (g *Graph) NodeKind(name string) (NodeKind, bool) {
	d, ok := g.reg.node(name)
	return d.kind, ok
}

// EdgeKind is the declaration of a kind of edge, with its ends as the catalog holds them (AnyResource resolved), and whether it is
// declared.
func (g *Graph) EdgeKind(name string) (EdgeKind, bool) {
	d, ok := g.reg.edge(name)
	return d.kind, ok
}
