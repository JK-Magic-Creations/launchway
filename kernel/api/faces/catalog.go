package faces

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	// Wait is set for a command whose answer may say the thing is not there yet; the command line waits for it unless --no-wait is given.
	Wait *contract.WaitSpec
	// Idempotency is "none", "optional" or "required": what the operation says of an Idempotency-Key.
	Idempotency string
	// NeedsIfMatch says the operation is an update that needs the ETag of what it changes (If-Match).
	NeedsIfMatch bool
	// HasReader says the same address answers a GET, so the ETag can be read first (ReadRequest).
	HasReader bool
	// Safety is the operation's safety mark: read, change, destructive or decision.
	Safety string
	// List says the answer is a page of items with a cursor for the next one.
	List bool
	// FileIn says the operation takes a file as its body (raw bytes, x-launchway-body: bytes), which the command line gives with --in;
	// FileOut says it gives a file (x-launchway-answer: bytes), which the command line writes where --out says, and a range of which
	// the flag of its Range header asks for.
	FileIn, FileOut bool

	cols columns
	// rivals are the routes of the same method that a path of this command could be taken for: their segments, with the parameters of
	// theirs as "{...}". A value that makes this command's path equal to one of them would reach another operation.
	rivals [][]string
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
	// AgentSkipped are the operations that have a command and no tool of an agent's face, with the reason: the parity of the two faces,
	// listed, so that an operation an agent cannot use is never missing without a word. Sorted by operation id.
	AgentSkipped []Skipped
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
	tags, texts, err := rawOf(doc)
	if err != nil {
		return nil, err
	}
	cat := &Catalog{doc: doc, by: map[string]int{}}
	ops := doc.Operations()
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].ID < ops[j].ID })
	var made []Command
	for _, op := range ops {
		if reason := Ineligible(op); reason != "" {
			cat.Skipped = append(cat.Skipped, Skipped{op.ID, reason})
			continue
		}
		area := "other"
		if t := tags[op.ID]; len(t) > 0 {
			area = Kebab(t[0])
		}
		cmd := makeCommand(doc, op, area, texts)
		if reason := badName(cmd); reason != "" {
			cat.Skipped = append(cat.Skipped, Skipped{op.ID, reason})
			continue
		}
		if reason := AgentIneligible(op); reason != "" {
			cat.AgentSkipped = append(cat.AgentSkipped, Skipped{op.ID, reason})
		}
		made = append(made, cmd)
	}
	cat.assign(made)
	sort.SliceStable(cat.Skipped, func(i, j int) bool { return cat.Skipped[i].OperationID < cat.Skipped[j].OperationID })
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

// assign gives the commands their names. A name that two operations claim goes to neither: a command that kept it would change meaning
// when the contract grows. The losers are in Skipped as ambiguous, and the claims are in Collisions.
func (c *Catalog) assign(made []Command) {
	claimants := map[string][]string{}
	for _, cmd := range made {
		claimants[cmd.Name()] = append(claimants[cmd.Name()], cmd.Operation.ID)
	}
	for _, cmd := range made {
		if ids := claimants[cmd.Name()]; len(ids) > 1 {
			// Nobody gets a name two operations claim: a command that kept it would change meaning when the contract grows.
			c.Skipped = append(c.Skipped, Skipped{cmd.Operation.ID, "ambiguous: the name " + cmd.Name() + " is claimed by " + strings.Join(ids, ", ")})
			continue
		}
		c.Commands = append(c.Commands, cmd)
	}
	names := make([]string, 0, len(claimants))
	for name, ids := range claimants {
		if len(ids) > 1 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		c.Collisions = append(c.Collisions, fmt.Sprintf("%s collide on %q", strings.Join(claimants[name], " and "), name))
	}
}

// badName says why a command may not have its name: its area is one of the program's own words, or its area or verb is not made of
// lower-case letters, digits and dashes (a tag or an operation id with an escape sequence in it, say).
func badName(c Command) string {
	switch c.Area {
	case "auth", "help", "version":
		return "its area " + c.Area + " is a word of the program's own"
	}
	for _, word := range []string{c.Area, c.Verb} {
		if word == "" || strings.ContainsFunc(word, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' }) {
			return "its area or verb has a character other than a lower-case letter, a digit or a dash"
		}
	}
	return ""
}

// paramKey names a parameter of an operation in the texts that rawOf reads.
func paramKey(operationID, in, name string) string { return operationID + "|" + in + "|" + name }

// rawOf reads from the canonical JSON of the document what the contract package's model leaves out: the tags of every operation, and
// the description of every parameter (which the model keeps only inside the parameter's schema).
func rawOf(doc *contract.Document) (tags map[string][]string, texts map[string]string, err error) {
	text, err := doc.JSON()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrContract, err)
	}
	var raw struct {
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Parameters map[string]any `json:"parameters"`
		} `json:"components"`
	}
	if err = json.Unmarshal(text, &raw); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrContract, err)
	}
	tags, texts = map[string][]string{}, map[string]string{}
	for _, item := range raw.Paths {
		for _, v := range item {
			op := asMap(v)
			if op == nil {
				continue
			}
			id := asText(op["operationId"])
			for _, t := range asList(op["tags"]) {
				if s := asText(t); s != "" {
					tags[id] = append(tags[id], s)
				}
			}
			for _, e := range append(asList(item["parameters"]), asList(op["parameters"])...) {
				p := asMap(e)
				if ref := strings.TrimPrefix(asText(p["$ref"]), "#/components/parameters/"); ref != asText(p["$ref"]) {
					p = asMap(raw.Components.Parameters[ref])
				}
				if d := asText(p["description"]); d != "" {
					texts[paramKey(id, asText(p["in"]), asText(p["name"]))] = d
				}
			}
		}
	}
	return tags, texts, nil
}

// Ineligible says why an operation has no command and no tool, or "" when it has one: the command line and the tools endpoint use this
// one rule, so they cannot drift. A command is made for an operation inside an Organization
// that a person's bearer token may call, that does not hand out a credential and that is not a stream (streams are followed by the
// stream commands, not made into one-shot ones).
func Ineligible(op contract.Operation) string {
	switch {
	case op.MCPHidden:
		return "marked as no tool of an agent's face: " + op.MCPReason
	case !plainPath(op.Path):
		return "the path is not a plain /v1/ path: it holds a character or a segment that could send a request to another host"
	case op.Auth != "required":
		return "open route: it needs no credential and is not an operation of a signed-in caller"
	case op.Ceremony != "":
		return "step of a passkey ceremony: it runs in a browser"
	case op.Credential == contract.CredentialStation:
		return "route of a Station, which signs its own requests"
	case op.Scope != "organization" && op.Credential == contract.CredentialOperator:
		return OperatorNotBuilt
	case op.Scope != "organization":
		return "a signed-in person's route outside every Organization: it takes the session cookie, not a token"
	case op.Credential != contract.CredentialPerson:
		return "route that takes no credential of a person"
	case op.IssuesCredential:
		return credentialIssued(op)
	case !op.Bearer:
		return sessionOnly(op)
	case op.Stream != nil || op.Success() == 0 || successIsEvents(op):
		return "stream: it has no one-shot command"
	}
	return ""
}

// OperatorNotBuilt is the reason of an operator's route outside every Organization. It is a gap, not a rule: a test counts them.
const OperatorNotBuilt = "an operator's route outside every Organization: the command line makes no commands for these yet"

// credentialIssued says why an operation that hands out a credential has no command.
func credentialIssued(op contract.Operation) string {
	const reason = "the operation issues a credential, and a credential never makes another"
	if op.Delegable() {
		return reason + ": a signed-in person may call it, " + delegatedToo
	}
	return reason
}

// delegatedToo follows "a signed-in person may call it" for an operation whose delegation names an area.
const delegatedToo = "or a token a person gave a delegation for it"

// Unexplained is the reason of an operation that takes no token and of which nothing says why. No operation of the product may have
// it: it is how a command and a tool go missing by oversight.
const Unexplained = "the route does not take a bearer token, and nothing says why"

// sessionOnly says why a route that takes no bearer token has no command: what the contract declares (x-launchway-session), or the
// passkey the route asks for, which the contract's lint already keeps from a token. A delegated token reaches an operation whose
// delegation names an area (the lint keeps x-launchway-session from such a one).
func sessionOnly(op contract.Operation) string {
	switch {
	case op.StepUp != 0 && op.Delegable():
		return "a signed-in person may call it, " + delegatedToo + ": it asks for a recent passkey, which a token does not otherwise carry"
	case op.SessionReason != "":
		return "only a signed-in person may call it: " + op.SessionReason
	case op.StepUp != 0:
		return "only a signed-in person may call it: it asks for a recent passkey, which a token does not carry"
	}
	return Unexplained
}

// AgentIneligible says why an operation that has a command has no tool for an agent, or "": a tool carries JSON, so an operation that takes
// or gives a file has none, and an agent is given the log as text by the operation that gives it so (the one the contract lists
// beside it); a decision is never a tool, for any caller, since a tool does not settle what a person decides. The tools
// endpoint uses this one rule and the parity list of the catalog names what it leaves out.
func AgentIneligible(op contract.Operation) string {
	if reason := Ineligible(op); reason != "" {
		return reason
	}
	if op.Safety == contract.SafetyDecision {
		return "decision: a tool never settles what a person decides"
	}
	if op.BytesAnswer || (op.Body != nil && op.Body.Raw) {
		return "file: the operation takes or gives raw bytes, which a tool cannot carry; an agent reads a log as text through the operation that gives it as JSON, and downloads nothing"
	}
	return ""
}

// plainPath says whether a path template is one the program may put after the server's address: it starts with /v1/ and holds none of
// the characters that change what an address means (@ for a user, a backslash, ? and # for a query and a fragment, % for an escape), no empty segment and
// no ".." segment.
func plainPath(path string) bool {
	return strings.HasPrefix(path, "/v1/") && !strings.ContainsAny(path, "@\\?#%") && !strings.Contains(path, "//") && !strings.Contains(path, "..")
}

func successIsEvents(op contract.Operation) bool {
	r, ok := op.Responses[op.Success()]
	return ok && r.Events
}

func makeCommand(doc *contract.Document, op contract.Operation, area string, texts map[string]string) Command {
	c := Command{Area: area, Verb: verbOf(area, op.ID), Operation: op, IdempotencyRequired: op.Idempotency == "required",
		Idempotency: op.Idempotency, NeedsIfMatch: op.Concurrency == "etag", Safety: op.Safety, Wait: op.Wait}
	for _, other := range doc.Operations() {
		if other.Path == op.Path && other.Method == http.MethodGet && other.ID != op.ID {
			c.HasReader = true
		}
	}
	c.Positionals, c.InOrganization = positionalsOf(op, texts)
	for _, p := range op.Params {
		if f, ok := paramFlag(doc, p); ok {
			if d := texts[paramKey(op.ID, p.In, p.Name)]; d != "" {
				f.Description = d
			}
			c.Flags = append(c.Flags, f)
		}
	}
	c.takeBody(doc, op)
	c.Flags = nameFlags(c.Flags)
	c.cols = columnsOf(doc, op)
	c.rivals = rivalsOf(doc, op)
	c.List = c.cols.list && op.List != nil
	return c
}

// positionalsOf are the path parameters of an operation, in order, but the Organization's, which the command takes from the profile.
func positionalsOf(op contract.Operation, texts map[string]string) (out []Positional, inOrganization bool) {
	for _, seg := range strings.Split(op.Path, "/") {
		name, ok := strings.CutSuffix(strings.TrimPrefix(seg, "{"), "}")
		if !ok || name == seg {
			continue
		}
		if name == "organization" {
			inOrganization = true
			continue
		}
		out = append(out, Positional{Name: name, Description: texts[paramKey(op.ID, "path", name)]})
	}
	return out, inOrganization
}

// takeBody says what the command does with the operation's body and answer: a file in (--in) or out (--out), or a JSON body its flags make.
func (c *Command) takeBody(doc *contract.Document, op contract.Operation) {
	c.FileOut = op.BytesAnswer
	switch {
	case op.Body != nil && op.Body.Raw:
		c.FileIn = true
	case op.Body != nil:
		c.TakesBody, c.BodyRequired = true, op.Body.Required
		if len(op.Body.Examples) > 0 {
			c.BodyExample = op.Body.Examples[0]
		}
		c.Flags = append(c.Flags, bodyFlags(doc, op.Body.Schema)...)
	}
}

// reserved are the names of the flags every command has, which an operation's own flag may not take.
func reserved() []string {
	return []string{"help", "org", "server", "profile", "token-file", "output", "columns", "body", "debug", "allow-http", "yes", "o",
		"idempotency-key", "if-match", "fetch-etag", "all", "max-pages", "no-wait"}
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

func isParam(seg string) bool { return strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") }

// rivalsOf finds the other routes of the same method that could answer a path of the operation: the same number of segments, and a
// literal segment of the operation's own is a literal of theirs or a parameter of theirs. A path with the right values in the
// operation's parameters would be theirs.
func rivalsOf(doc *contract.Document, op contract.Operation) [][]string {
	mine := strings.Split(op.Path, "/")
	var out [][]string
	for _, other := range doc.Operations() {
		theirs := strings.Split(other.Path, "/")
		if other.ID == op.ID || other.Method != op.Method || len(theirs) != len(mine) {
			continue
		}
		fits, differs := true, false
		for i := range mine {
			switch {
			case isParam(mine[i]):
				differs = differs || !isParam(theirs[i])
			case mine[i] != theirs[i] && !isParam(theirs[i]):
				fits = false
			}
		}
		if fits && differs {
			out = append(out, theirs)
		}
	}
	return out
}

// reaches names the parameter whose value makes the path of the command the path of another operation, or "" when none does. segments
// are the values of the path's parameters by name (the Organization included), unescaped.
func (c Command) reaches(values map[string]string) string {
	mine := strings.Split(c.Operation.Path, "/")
	for _, theirs := range c.rivals {
		hit, ok := "", true
		for i, seg := range mine {
			actual := seg
			if isParam(seg) {
				actual = values[strings.Trim(seg, "{}")]
			}
			switch {
			case isParam(theirs[i]):
			case actual != theirs[i]:
				ok = false
			case isParam(seg) && hit == "":
				hit = strings.Trim(seg, "{}")
			}
		}
		if ok && hit != "" {
			return hit
		}
	}
	return ""
}
