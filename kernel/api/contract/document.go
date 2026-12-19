package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Fragment is a piece of the contract: the core, or what one module contributes.
type Fragment struct {
	// Name says whose it is, for the messages of a refusal.
	Name string
	// Data is the YAML text.
	Data []byte
	// Identity marks the identity part's fragment, the only one that may declare a passkey ceremony, a cookie parameter or a
	// cookie to set. The server sets it on the fragment of the part it was given as its identity part and clears it on every
	// other.
	Identity bool
	// Unitless marks the fragment of the server's own tools endpoint, the only one that may declare x-launchway-unit. The server sets
	// it on that fragment and clears it on every other, so no module can declare an operation that runs without a unit of work and
	// is handed the means to run others.
	Unitless bool
}

// Document is the built contract: the core and the fragments of the modules, merged.
type Document struct {
	root    node
	ops     []Operation
	classes map[string]Class
	codes   map[string]ErrorSpec
	headers []Header
}

// Header is a header the server sets on every answer, with its fixed value.
type Header struct {
	Name, Value string
}

// ErrMerge means a fragment cannot be merged: it sets something only the core may, or it takes a name that is taken.
var ErrMerge = errors.New("contract: the fragments cannot be merged")

// ErrDocument means a document does not have the structure the server needs.
var ErrDocument = errors.New("contract: the document is malformed")

// fragmentKeys are the top-level keys a module's fragment may set.
func fragmentKeys() []string {
	return []string{"paths", "components", "x-launchway-errors", permissionsKey, "tags"}
}

// Parse reads one complete document.
func Parse(data []byte) (*Document, error) {
	root, err := readTree(data)
	if err != nil {
		return nil, err
	}
	return build(root)
}

// Merge builds the document from the core and the fragments of the modules. A fragment may add paths, schemas, parameters,
// tags and error codes; a name that is already taken is refused, so one module can neither replace nor change another's
// part, and the result does not depend on the order the modules are given in.
func Merge(core Fragment, fragments ...Fragment) (*Document, error) {
	root, err := readTree(core.Data)
	if err != nil {
		return nil, fmt.Errorf("fragment %s: %w", core.Name, err)
	}
	sorted := append([]Fragment(nil), fragments...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, f := range sorted {
		tree, terr := readTree(f.Data)
		if terr != nil {
			return nil, fmt.Errorf("fragment %s: %w", f.Name, terr)
		}
		if where := findKey(tree, openKey, "root"); where != "" {
			return nil, fmt.Errorf("%w: fragment %s says %s at %s: only the core's list of open responses may (see openResponseReason)", ErrMerge, f.Name, openKey, where)
		}
		if where := identityOnly(tree); !f.Identity && where != "" {
			return nil, fmt.Errorf("%w: fragment %s declares %s: only the identity part's fragment may", ErrMerge, f.Name, where)
		}
		if where := findKey(tree, unitKey, "root"); !f.Unitless && where != "" {
			return nil, fmt.Errorf("%w: fragment %s declares %s at %s: only the server's own tools endpoint may", ErrMerge, f.Name, unitKey, where)
		}
		if merr := mergeInto(root, tree, f.Name); merr != nil {
			return nil, merr
		}
	}
	return build(root)
}

func mergeInto(root, tree node, name string) error {
	for _, k := range sortedKeys(tree) {
		if !containsString(fragmentKeys(), k) {
			return fmt.Errorf("%w: fragment %s sets %q, which only the core may", ErrMerge, name, k)
		}
	}
	if err := mergeNamed(root, tree, "paths", name); err != nil {
		return err
	}
	if err := mergeNamed(root, tree, "x-launchway-errors", name); err != nil {
		return err
	}
	if err := mergeNamed(root, tree, permissionsKey, name); err != nil {
		return err
	}
	if err := mergeComponents(root, tree, name); err != nil {
		return err
	}
	mergeTags(root, tree)
	return nil
}

// mergeNamed copies the entries of one object of tree into the same object of root, refusing a name that is taken.
func mergeNamed(root, tree node, key, name string) error {
	from := getNode(tree, key)
	if len(from) == 0 {
		return nil
	}
	to := getNode(root, key)
	if to == nil {
		to = node{}
		root[key] = to
	}
	for _, k := range sortedKeys(from) {
		if _, taken := to[k]; taken {
			return fmt.Errorf("%w: fragment %s takes %s %q, which is already taken", ErrMerge, name, key, k)
		}
		to[k] = from[k]
	}
	return nil
}

func mergeComponents(root, tree node, name string) error {
	from := getNode(tree, "components")
	if len(from) == 0 {
		return nil
	}
	for _, k := range sortedKeys(from) {
		if k != "schemas" && k != "parameters" {
			return fmt.Errorf("%w: fragment %s sets components.%s, which only the core may", ErrMerge, name, k)
		}
	}
	to := getNode(root, "components")
	if to == nil {
		to = node{}
		root["components"] = to
	}
	for _, kind := range []string{"schemas", "parameters"} {
		if err := mergeNamed(to, from, kind, name); err != nil {
			return err
		}
	}
	return nil
}

func mergeTags(root, tree node) {
	have := map[string]bool{}
	for _, t := range getList(root, "tags") {
		if n, ok := t.(node); ok {
			have[getString(n, "name")] = true
		}
	}
	out := getList(root, "tags")
	for _, t := range getList(tree, "tags") {
		if n, ok := t.(node); ok && !have[getString(n, "name")] {
			have[getString(n, "name")] = true
			out = append(out, t)
		}
	}
	if len(out) > 0 {
		root["tags"] = out
	}
}

func containsString(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// YAML writes the document in a stable order: the same document is always the same bytes.
func (d *Document) YAML() ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(toYAMLNode(d.root)); err != nil {
		return nil, fmt.Errorf("contract: write YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("contract: write YAML: %w", err)
	}
	return buf.Bytes(), nil
}

// JSON writes the document as JSON, keys in alphabetical order.
func (d *Document) JSON() ([]byte, error) {
	out, err := json.MarshalIndent(d.root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("contract: write JSON: %w", err)
	}
	return append(out, '\n'), nil
}

// Operations lists the operations, by path and then method.
func (d *Document) Operations() []Operation { return append([]Operation(nil), d.ops...) }

// Operation finds an operation by its id.
func (d *Document) Operation(id string) (Operation, bool) {
	for _, o := range d.ops {
		if o.ID == id {
			return o, true
		}
	}
	return Operation{}, false
}

// Class finds a route class by name.
func (d *Document) Class(name string) (Class, bool) {
	c, ok := d.classes[name]
	return c, ok
}

// ErrorCode finds an error code of the catalogue.
func (d *Document) ErrorCode(code string) (ErrorSpec, bool) {
	e, ok := d.codes[code]
	return e, ok
}

// ErrorCodes lists the catalogue, by code.
func (d *Document) ErrorCodes() []ErrorSpec {
	out := make([]ErrorSpec, 0, len(d.codes))
	for _, k := range sortedErrorKeys(d.codes) {
		out = append(out, d.codes[k])
	}
	return out
}

func sortedErrorKeys(m map[string]ErrorSpec) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Class is a route class: the limits that hold for the operations of it.
type Class struct {
	// Name is the class's name.
	Name string
	// MaxBodyBytes is the most a request body may hold.
	MaxBodyBytes int64
	// TimeoutMS is how long a request of the class may take, from its arrival to its answer.
	TimeoutMS int64
}

// ErrorSpec is one error code of the catalogue.
type ErrorSpec struct {
	// Code is the stable string clients match.
	Code string
	// Status is the HTTP status the code is sent with.
	Status int
	// Title is the short, fixed summary.
	Title string
	// Description says when it happens.
	Description string
	// Universal says every operation may answer it without declaring it (a malformed request, a missing credential).
	Universal bool
}

func build(root node) (*Document, error) {
	d := &Document{root: root, classes: map[string]Class{}, codes: map[string]ErrorSpec{}}
	if err := d.readClasses(); err != nil {
		return nil, err
	}
	if err := d.readCodes(); err != nil {
		return nil, err
	}
	if err := d.readHeaders(); err != nil {
		return nil, err
	}
	ops, err := d.readOperations()
	if err != nil {
		return nil, err
	}
	d.ops = ops
	return d, nil
}

func (d *Document) readClasses() error {
	classes := getNode(d.root, "x-launchway-classes")
	for _, name := range sortedKeys(classes) {
		c, ok := classes[name].(node)
		if !ok {
			return fmt.Errorf("%w: class %s is not an object", ErrDocument, name)
		}
		body, okB := getNumber(c, "max-body-bytes")
		timeout, okT := getNumber(c, "timeout-ms")
		if !okB || !okT || body < 0 || timeout <= 0 {
			return fmt.Errorf("%w: class %s needs max-body-bytes (0 or more) and timeout-ms (more than 0)", ErrDocument, name)
		}
		d.classes[name] = Class{Name: name, MaxBodyBytes: int64(body), TimeoutMS: int64(timeout)}
	}
	return nil
}

func (d *Document) readCodes() error {
	codes := getNode(d.root, "x-launchway-errors")
	for _, code := range sortedKeys(codes) {
		e, ok := codes[code].(node)
		if !ok {
			return fmt.Errorf("%w: error code %s is not an object", ErrDocument, code)
		}
		status, okS := getNumber(e, "status")
		if !okS || status < 400 || status > 599 {
			return fmt.Errorf("%w: error code %s needs a status from 400 to 599", ErrDocument, code)
		}
		d.codes[code] = ErrorSpec{Code: code, Status: int(status), Title: getString(e, "title"), Description: getString(e, "description"), Universal: getBool(e, "universal")}
	}
	return nil
}

// readHeaders reads x-launchway-headers: the headers of every answer and their fixed values.
func (d *Document) readHeaders() error {
	hs := getNode(d.root, "x-launchway-headers")
	for _, name := range sortedKeys(hs) {
		v, ok := hs[name].(string)
		if !ok || v == "" || name == "" || !headerText(name) || !headerText(v) || strings.ContainsAny(name, " :") {
			return fmt.Errorf("%w: header %q needs a value that is visible ASCII", ErrDocument, name)
		}
		d.headers = append(d.headers, Header{Name: name, Value: v})
	}
	return nil
}

// headerText says whether s is visible ASCII and spaces only, so a declared header cannot add another or split an answer.
func headerText(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// ResponseHeaders lists the headers the server sets on every answer, by name.
func (d *Document) ResponseHeaders() []Header { return slices.Clone(d.headers) }

// resolve follows a "$ref" to a location of this document, up to a few steps; a node without one is returned as it is.
func (d *Document) resolve(n node) node {
	for range 8 {
		ref := getString(n, "$ref")
		if ref == "" {
			return n
		}
		target, ok := d.pointer(ref)
		if !ok {
			return nil
		}
		n = target
	}
	return nil
}

func (d *Document) pointer(ref string) (node, bool) {
	rest, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil, false
	}
	cur := d.root
	for _, part := range strings.Split(rest, "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		next, isNode := cur[part].(map[string]any)
		if !isNode {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

// Schema returns the schema a "$ref" such as "#/components/schemas/Problem" names.
func (d *Document) Schema(ref string) (map[string]any, bool) {
	return d.pointer(ref)
}

// openKey is the key that lets a response schema have members the contract does not name. The core uses it for the few
// responses whose shape is not the server's (see openResponseReason); a module's fragment may not use it at all.
const openKey = "x-launchway-open"

// findKey says where in a tree a key is used, or "" when it is not.
func findKey(v any, key, at string) string {
	switch t := v.(type) {
	case node:
		for _, k := range sortedKeys(t) {
			if k == key {
				return at + "." + k
			}
			if w := findKey(t[k], key, at+"."+k); w != "" {
				return w
			}
		}
	case []any:
		for i, e := range t {
			if w := findKey(e, key, fmt.Sprintf("%s[%d]", at, i)); w != "" {
				return w
			}
		}
	}
	return ""
}

// openResponseReason is the list of the responses that may be open, each with why: an operation of the core, and the reason its
// answer cannot be described closed. The lint refuses the key on any other operation.
func openResponseReason(operationID string) (string, bool) {
	switch operationID {
	case "getContract":
		return "the answer is the OpenAPI document the server was built from, whose members are that specification's", true
	}
	return "", false
}
