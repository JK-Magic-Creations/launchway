package faces

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// ErrContract means the text given to Build is not a contract the faces can be made from: it does not parse, or the lint of the
// contract package finds something in it. A program stops on it, since it would otherwise run commands from a document it does not
// understand.
var ErrContract = errors.New("faces: the contract cannot be used")

// Source says where a flag's value goes in the request.
type Source string

// The places a flag's value goes.
const (
	FromQuery  Source = "query"
	FromHeader Source = "header"
	FromBody   Source = "body"
)

// Flag is an input of a command given by name: a query parameter, a header parameter or a scalar property of the body.
type Flag struct {
	// Name is the flag's name without the dashes, in kebab case.
	Name string
	// Wire is the name in the request: the query or header name, or the body property.
	Wire   string
	Source Source
	// Type is string, integer, number or boolean.
	Type string
	// List says a query flag is a list: its value is separated by commas and sent as one parameter each.
	List        bool
	Required    bool
	Description string
	Enum        []string
}

// Positional is an argument of a command in the path, in path order.
type Positional struct {
	Name, Description string
}

// Command is the face of one operation.
type Command struct {
	Area, Verb string
	Operation  contract.Operation
	// Positionals are the path parameters other than the Organization, in the order they appear in the path.
	Positionals []Positional
	// Flags are in name order.
	Flags []Flag
	// InOrganization says the path holds {organization}, which the program fills from the profile or --org.
	InOrganization bool
	// TakesBody says the operation takes a JSON body; BodyRequired says it must have one.
	TakesBody, BodyRequired bool
	// BodyExample is the first example of the body, for the help text; nil when there is none.
	BodyExample any
	// IdempotencyRequired says the operation refuses a request with no Idempotency-Key.
	IdempotencyRequired bool

	cols columns
}

// Name is "area verb".
func (c Command) Name() string { return c.Area + " " + c.Verb }

// Skipped is an operation that has no command, and why.
type Skipped struct {
	OperationID, Reason string
}

// Catalog is the faces of one contract.
type Catalog struct {
	// Commands are sorted by area and verb.
	Commands []Command
	// Skipped are the operations with no command, sorted by operation id.
	Skipped []Skipped
	// Collisions name the operations that lost a name to another: "<operation id> collides with <operation id> on <name>".
	Collisions []string

	doc *contract.Document
	by  map[string]int
}

// Lookup returns the command named by an area and a verb.
func (c *Catalog) Lookup(area, verb string) (Command, bool) {
	i, ok := c.by[area+" "+verb]
	if !ok {
		return Command{}, false
	}
	return c.Commands[i], true
}

// Areas returns the areas that have a command, sorted.
func (c *Catalog) Areas() []string {
	var out []string
	for _, cmd := range c.Commands {
		if len(out) == 0 || out[len(out)-1] != cmd.Area {
			out = append(out, cmd.Area)
		}
	}
	return out
}

// Document returns the contract the catalog was built from.
func (c *Catalog) Document() *contract.Document { return c.doc }

// Build reads a contract (JSON or YAML), parses it with the contract package, holds it to the contract package's lint and makes the
// commands of the operations a token can reach.
func Build(data []byte) (*Catalog, error) {
	doc, err := contract.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrContract, err)
	}
	if findings := doc.Lint(); len(findings) > 0 {
		return nil, fmt.Errorf("%w: %d findings in the lint, the first is %s", ErrContract, len(findings), findings[0])
	}
	tags, err := tagsOf(doc)
	if err != nil {
		return nil, err
	}
	cat := &Catalog{doc: doc, by: map[string]int{}}
	ops := doc.Operations()
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].ID < ops[j].ID })
	owner := map[string]string{}
	for _, op := range ops {
		if reason := Ineligible(op); reason != "" {
			cat.Skipped = append(cat.Skipped, Skipped{op.ID, reason})
			continue
		}
		area := "other"
		if t := tags[op.ID]; len(t) > 0 {
			area = Kebab(t[0])
		}
		cmd := makeCommand(doc, op, area)
		if first, taken := owner[cmd.Name()]; taken {
			cat.Collisions = append(cat.Collisions, fmt.Sprintf("%s collides with %s on %q", op.ID, first, cmd.Name()))
			cat.Skipped = append(cat.Skipped, Skipped{op.ID, "its name " + cmd.Name() + " belongs to " + first})
			continue
		}
		owner[cmd.Name()] = op.ID
		cat.Commands = append(cat.Commands, cmd)
	}
	sort.SliceStable(cat.Commands, func(i, j int) bool {
		a, b := cat.Commands[i], cat.Commands[j]
		if a.Area != b.Area {
			return a.Area < b.Area
		}
		return a.Verb < b.Verb
	})
	for i, c := range cat.Commands {
		cat.by[c.Name()] = i
	}
	return cat, nil
}

// tagsOf reads the tags of every operation from the canonical JSON of the document, since the contract package's model leaves them out.
func tagsOf(doc *contract.Document) (map[string][]string, error) {
	text, err := doc.JSON()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrContract, err)
	}
	var raw struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err = json.Unmarshal(text, &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrContract, err)
	}
	out := map[string][]string{}
	for _, item := range raw.Paths {
		for _, v := range item {
			op, ok := v.(map[string]any)
			if !ok {
				continue
			}
			id, _ := op["operationId"].(string)
			list, _ := op["tags"].([]any)
			for _, t := range list {
				if s, isText := t.(string); isText {
					out[id] = append(out[id], s)
				}
			}
		}
	}
	return out, nil
}

// Ineligible says why an operation has no command, or "" when it has one. A command is made for an operation inside an Organization
// that a person's bearer token may call, that does not hand out a credential and that is not a stream (streams are followed by the
// stream commands, not made into one-shot ones).
func Ineligible(op contract.Operation) string {
	switch {
	case op.Auth != "required":
		return "open route: it needs no credential and is not an operation of a signed-in caller"
	case op.Ceremony != "":
		return "step of a passkey ceremony: it runs in a browser"
	case op.Credential == contract.CredentialStation:
		return "route of a Station, which signs its own requests"
	case op.Scope != "organization" && op.Credential == contract.CredentialOperator:
		return "an operator's route outside every Organization: the command line makes no commands for these yet"
	case op.Scope != "organization":
		return "a signed-in person's route outside every Organization: it takes the session cookie, not a token"
	case op.Credential != contract.CredentialPerson:
		return "route that takes no credential of a person"
	case !op.Bearer:
		return "the route does not take a bearer token"
	case op.IssuesCredential:
		return "the operation issues a credential, and a credential never makes another"
	case op.Stream != nil || op.Success() == 0 || successIsEvents(op):
		return "stream: it has no one-shot command"
	}
	return ""
}

func successIsEvents(op contract.Operation) bool {
	r, ok := op.Responses[op.Success()]
	return ok && r.Events
}

func makeCommand(doc *contract.Document, op contract.Operation, area string) Command {
	c := Command{Area: area, Verb: verbOf(area, op.ID), Operation: op, IdempotencyRequired: op.Idempotency == "required"}
	for _, seg := range strings.Split(op.Path, "/") {
		name, ok := strings.CutSuffix(strings.TrimPrefix(seg, "{"), "}")
		if !ok || name == seg {
			continue
		}
		if name == "organization" {
			c.InOrganization = true
			continue
		}
		c.Positionals = append(c.Positionals, Positional{Name: name, Description: describeParam(op, name, "path")})
	}
	for _, p := range op.Params {
		if f, ok := paramFlag(doc, p); ok {
			c.Flags = append(c.Flags, f)
		}
	}
	if op.Body != nil {
		c.TakesBody, c.BodyRequired = true, op.Body.Required
		if len(op.Body.Examples) > 0 {
			c.BodyExample = op.Body.Examples[0]
		}
		c.Flags = append(c.Flags, bodyFlags(doc, op.Body.Schema)...)
	}
	c.Flags = nameFlags(c.Flags)
	c.cols = columnsOf(doc, op)
	return c
}

func describeParam(op contract.Operation, name, in string) string {
	for _, p := range op.Params {
		if p.Name == name && p.In == in {
			d, _ := p.Schema["description"].(string)
			return d
		}
	}
	return ""
}

// reserved are the names of the flags every command has, which an operation's own flag may not take.
func reserved() []string {
	return []string{"help", "org", "server", "profile", "token-file", "output", "columns", "body", "debug", "allow-http", "yes", "o"}
}

// nameFlags gives every flag a name no other flag and no global flag has: a flag that would take a taken name is prefixed by where it
// goes (query-, header-, body-), and then numbered if even that is taken.
func nameFlags(in []Flag) []Flag {
	taken := map[string]bool{}
	for _, r := range reserved() {
		taken[r] = true
	}
	var out []Flag
	for _, f := range in {
		name := f.Name
		if taken[name] {
			name = string(f.Source) + "-" + f.Name
		}
		for n := 2; taken[name]; n++ {
			name = fmt.Sprintf("%s-%s-%d", f.Source, f.Name, n)
		}
		taken[name] = true
		f.Name = name
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b Flag) int { return strings.Compare(a.Name, b.Name) })
	return out
}
