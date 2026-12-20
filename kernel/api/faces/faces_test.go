package faces_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// contractText is the committed contract of the repository, the one a server of this build serves.
func contractText(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func catalog(t *testing.T) *faces.Catalog {
	t.Helper()
	cat, err := faces.Build(contractText(t))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestEveryEligibleOperationHasExactlyOneCommand(t *testing.T) {
	cat := catalog(t)
	seen := map[string]int{}
	names := map[string]bool{}
	for _, c := range cat.Commands {
		seen[c.Operation.ID]++
		if names[c.Name()] {
			t.Errorf("two commands are named %q", c.Name())
		}
		names[c.Name()] = true
	}
	for _, s := range cat.Skipped {
		seen[s.OperationID]++
		if s.Reason == "" {
			t.Errorf("%s is skipped with no reason", s.OperationID)
		}
	}
	all := cat.Document().Operations()
	for _, op := range all {
		if got := seen[op.ID]; got != 1 {
			t.Errorf("%s has %d faces, want exactly one command or one reason", op.ID, got)
		}
		_, has := cat.Lookup(areaOf(cat, op.ID))
		if eligible := faces.Ineligible(op) == ""; eligible != has {
			t.Errorf("%s: eligible %v but has a command %v", op.ID, eligible, has)
		}
	}
	if len(cat.Commands) < 50 {
		t.Errorf("only %d commands: a token reaches 66 operations", len(cat.Commands))
	}
	if len(cat.Collisions) != 0 {
		t.Errorf("the committed contract has colliding names: %v", cat.Collisions)
	}
}

// areaOf finds the area and the verb of an operation in the catalog, "" when it has no command.
func areaOf(cat *faces.Catalog, id string) (string, string) {
	for _, c := range cat.Commands {
		if c.Operation.ID == id {
			return c.Area, c.Verb
		}
	}
	return "", ""
}

func TestCommandNamesAreStableForTheSameContract(t *testing.T) {
	text := contractText(t)
	first, err := faces.Build(text)
	if err != nil {
		t.Fatal(err)
	}
	second, err := faces.Build(text)
	if err != nil {
		t.Fatal(err)
	}
	asJSON, err := first.Document().JSON()
	if err != nil {
		t.Fatal(err)
	}
	third, err := faces.Build(asJSON)
	if err != nil {
		t.Fatal(err)
	}
	var a, b, c []string
	for _, cmd := range first.Commands {
		a = append(a, cmd.Name()+"="+cmd.Operation.ID)
	}
	for _, cmd := range second.Commands {
		b = append(b, cmd.Name()+"="+cmd.Operation.ID)
	}
	for _, cmd := range third.Commands {
		c = append(c, cmd.Name()+"="+cmd.Operation.ID)
	}
	if !slices.Equal(a, b) || !slices.Equal(a, c) {
		t.Errorf("the names differ between builds of one contract (yaml and json): %d, %d, %d", len(a), len(b), len(c))
	}
	if !slices.IsSortedFunc(first.Commands, func(x, y faces.Command) int { return strings.Compare(x.Name(), y.Name()) }) {
		// Names are "area verb" with one space, and areas and verbs hold no space, so sorting by area then verb is sorting by name.
		t.Errorf("the commands are not in name order")
	}
}

func TestNamesFollowTheOperationIDs(t *testing.T) {
	cat := catalog(t)
	for id, want := range map[string]string{
		"gitListRepositories":  "git list-repositories",
		"gitCreateRepository":  "git create-repository",
		"listAuditKinds":       "audit list-audit-kinds",
		"pipelinesGetPipeline": "pipelines get-pipeline",
		"whoami":               "ping whoami",
	} {
		area, verb := areaOf(cat, id)
		if got := area + " " + verb; got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
}

func TestKebab(t *testing.T) {
	for in, want := range map[string]string{
		"pipelinesStartFlight": "pipelines-start-flight",
		"default_branch":       "default-branch",
		"Idempotency-Key":      "idempotency-key",
		"getHTTPRoute":         "get-http-route",
		"x":                    "x",
		"__a__B":               "a-b",
	} {
		if got := faces.Kebab(in); got != want {
			t.Errorf("Kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

// A contract in which two operations would take one name gives it to neither, so a command never changes meaning when the contract grows.
func TestACollisionGivesTheNameToNeitherAndIsListed(t *testing.T) {
	text := strings.Replace(string(contractText(t)), "operationId: gitListTrash", "operationId: listRepositories", 1)
	cat, err := faces.Build([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Collisions) != 1 || !strings.Contains(cat.Collisions[0], "listRepositories") || !strings.Contains(cat.Collisions[0], "gitListRepositories") {
		t.Fatalf("collisions: %v", cat.Collisions)
	}
	for _, id := range []string{"gitListRepositories", "listRepositories"} {
		if area, _ := areaOf(cat, id); area != "" {
			t.Errorf("%s kept a name that two operations claim", id)
		}
		if !slices.ContainsFunc(cat.Skipped, func(s faces.Skipped) bool { return s.OperationID == id && strings.Contains(s.Reason, "ambiguous") }) {
			t.Errorf("%s is not skipped as ambiguous", id)
		}
	}
}

// A path that is not a plain /v1/ path could turn the server's address into another host's, so its operation gets no command.
func TestAnOperationWithAStrangePathGetsNoCommand(t *testing.T) {
	for _, path := range []string{"/v1/organizations/{organization}/who@ami", "/v1/organizations/{organization}/who\\ami", "/v1/organizations/{organization}/who?ami",
		"/v1/organizations/{organization}/who#ami", "/v1/organizations/{organization}//whoami", "/v1/organizations/{organization}/../whoami"} {
		text := strings.Replace(string(contractText(t)), "  /v1/organizations/{organization}/whoami:", "  "+path+":", 1)
		cat, err := faces.Build([]byte(text))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if area, _ := areaOf(cat, "whoami"); area != "" {
			t.Errorf("%s got a command", path)
		}
		if !slices.ContainsFunc(cat.Skipped, func(s faces.Skipped) bool {
			return s.OperationID == "whoami" && strings.Contains(s.Reason, "plain /v1/ path")
		}) {
			t.Errorf("%s: skipped for another reason: %v", path, cat.Skipped)
		}
	}
}

// An area that is one of the program's own words, or a tag with an escape sequence in it, gets no command.
func TestAnAreaOfTheProgramsOwnOrWithEscapesGetsNoCommand(t *testing.T) {
	for _, tag := range []string{"auth", "help", "version", `"\e[2Jx"`, `"a\u009bb"`} {
		text := strings.Replace(string(contractText(t)), "      tags:\n        - ping\n      operationId: whoami", "      tags:\n        - "+tag+"\n      operationId: whoami", 1)
		if !strings.Contains(text, "- "+tag+"\n      operationId: whoami") {
			t.Fatalf("the contract has no whoami with a tag to change")
		}
		cat, err := faces.Build([]byte(text))
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		if area, _ := areaOf(cat, "whoami"); area != "" {
			t.Errorf("tag %s got the area %q", tag, area)
		}
	}
}

func TestAMalformedContractStopsBuild(t *testing.T) {
	for name, text := range map[string]string{
		"not yaml":                        "{{{",
		"no paths":                        "openapi: 3.1.0\n",
		"an array":                        "- a\n- b\n",
		"a document of a different shape": "openapi: 3.1.0\npaths:\n  /v1/x:\n    get:\n      operationId: x\n",
	} {
		if _, err := faces.Build([]byte(text)); !errors.Is(err, faces.ErrContract) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A contract the lint refuses: a short description on an operation.
	text := strings.Replace(string(contractText(t)), "summary: Say who the caller is in an Organization", "summary: ", 1)
	if _, err := faces.Build([]byte(text)); !errors.Is(err, faces.ErrContract) {
		t.Errorf("a contract that fails the lint was accepted: %v", err)
	}
}

func command(t *testing.T, id string) faces.Command {
	t.Helper()
	cat := catalog(t)
	area, verb := areaOf(cat, id)
	c, ok := cat.Lookup(area, verb)
	if !ok {
		t.Fatalf("no command for %s", id)
	}
	return c
}

func TestARequestFillsThePathTheQueryTheHeadersAndTheBody(t *testing.T) {
	c := command(t, "gitUpdateRepository")
	req, err := c.Request(faces.Input{Organization: "acme", Args: []string{"pay ments"}, Flags: map[string]string{"archived": "true", "name": "billing"}, IfMatch: "*"})
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "PATCH" || req.Path != "/v1/organizations/acme/git/repositories/pay%20ments" {
		t.Errorf("request %s %s", req.Method, req.Path)
	}
	if req.Header.Get("If-Match") != "*" {
		t.Errorf("headers %v", req.Header)
	}
	if string(req.Body) != `{"archived":true,"name":"billing"}` {
		t.Errorf("body %s", req.Body)
	}
	list := command(t, "gitListRepositories")
	req, err = list.Request(faces.Input{Organization: "acme", Flags: map[string]string{"limit": "5", "prefix": "pa"}})
	if err != nil {
		t.Fatal(err)
	}
	if req.Query.Get("limit") != "5" || req.Query.Get("prefix") != "pa" || req.Body != nil {
		t.Errorf("query %v body %s", req.Query, req.Body)
	}
}

func TestARequestRefusesWhatDoesNotFit(t *testing.T) {
	update := command(t, "gitUpdateRepository")
	create := command(t, "gitCreateRepository")
	list := command(t, "gitListRepositories")
	for name, c := range map[string]struct {
		cmd faces.Command
		in  faces.Input
	}{
		"a missing argument":         {update, faces.Input{Organization: "acme", Flags: map[string]string{"if-match": "*"}}},
		"a slash in an argument":     {update, faces.Input{Organization: "acme", Args: []string{"a/b"}, Flags: map[string]string{"if-match": "*", "archived": "true"}}},
		"a backslash in an argument": {update, faces.Input{Organization: "acme", Args: []string{"a\\b"}, Flags: map[string]string{"if-match": "*", "archived": "true"}}},
		"a required header":          {update, faces.Input{Organization: "acme", Args: []string{"x"}, Flags: map[string]string{"archived": "true"}}},
		"no Organization":            {list, faces.Input{}},
		"a whole number that isn't":  {list, faces.Input{Organization: "acme", Flags: map[string]string{"limit": "five"}}},
		"a value outside the enum":   {create, faces.Input{Organization: "acme", Flags: map[string]string{"name": "x", "visibility": "secret"}}},
		"a required body flag":       {create, faces.Input{Organization: "acme", Flags: map[string]string{"visibility": "private"}}},
		"no body at all":             {create, faces.Input{Organization: "acme"}},
		"a body that is not JSON":    {create, faces.Input{Organization: "acme", Body: []byte("{")}},
		"a body on a read":           {list, faces.Input{Organization: "acme", Body: []byte("{}")}},
	} {
		_, err := c.cmd.Request(c.in)
		var u *faces.UsageError
		if !errors.As(err, &u) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAFileBodyHasTheFlagsLaidOverIt(t *testing.T) {
	c := command(t, "gitCreateRepository")
	req, err := c.Request(faces.Input{Organization: "acme", Body: []byte(`{"name":"a","visibility":"public"}`), Flags: map[string]string{"visibility": "private"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(req.Body) != `{"name":"a","visibility":"private"}` {
		t.Errorf("body %s", req.Body)
	}
}

func TestTableColumnsComeFromTheSchema(t *testing.T) {
	c := command(t, "gitListRepositories")
	want := []string{"id", "name", "visibility", "default_branch", "git_server", "archived"}
	if got := c.Columns(); !slices.Equal(got, want) {
		t.Fatalf("columns %v, want the first six required scalars %v", got, want)
	}
	body := `{"items":[{"id":"1","name":"payments","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x"},` +
		`{"id":"2","name":"billing","visibility":"public","default_branch":"main","git_server":"s","archived":true,"created_at":"x"}],"next_cursor":"abc"}`
	text, next, err := c.Table([]byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[0], "DEFAULT BRANCH") || next != "abc" {
		t.Errorf("table %q next %q", text, next)
	}
	if strings.Contains(text, "created") {
		t.Errorf("a column the schema does not make default: %q", text)
	}
	chosen, _, err := c.Table([]byte(body), []string{"name", "created_at"})
	if err != nil || !strings.HasPrefix(chosen, "NAME") || !strings.Contains(chosen, "CREATED AT") {
		t.Errorf("chosen columns: %q %v", chosen, err)
	}
	if _, _, err = c.Table([]byte(body), []string{"nothing"}); !errors.Is(err, faces.ErrColumn) {
		t.Errorf("an unknown column: %v", err)
	}
}

func TestAnObjectAnswerIsFieldsAndValues(t *testing.T) {
	c := command(t, "gitGetRepository")
	text, next, err := c.Table([]byte(`{"name":"payments","archived":false,"labels":["a","b"],"gone":null}`), nil)
	if err != nil || next != "" {
		t.Fatal(text, next, err)
	}
	for _, want := range []string{"FIELD", "archived  false", `labels    ["a","b"]`, "gone      -"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
}

func TestEveryCommandHasHelpFromTheContract(t *testing.T) {
	for _, c := range catalog(t).Commands {
		h := c.Help()
		if !strings.Contains(h, "launchway "+c.Name()) || !strings.Contains(h, c.Operation.Summary) {
			t.Errorf("help of %s lacks its usage or summary", c.Name())
		}
		for _, f := range c.Flags {
			if !strings.Contains(h, "--"+f.Name+" ") {
				t.Errorf("help of %s lacks --%s", c.Name(), f.Name)
			}
		}
	}
}

// A flag that would take the name of a global flag, or of another flag, is renamed by where it goes.
func TestAFlagThatWouldTakeAGlobalNameIsRenamed(t *testing.T) {
	text := strings.Replace(string(contractText(t)), "          name: prefix\n          in: query", "          name: output\n          in: query", 1)
	if !strings.Contains(text, "name: output\n") {
		t.Fatal("the contract has no parameter prefix to rename")
	}
	cat, err := faces.Build([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	area, verb := areaOf(cat, "gitListRepositories")
	c, _ := cat.Lookup(area, verb)
	var names []string
	for _, f := range c.Flags {
		names = append(names, f.Name)
	}
	if slices.Contains(names, "output") || !slices.Contains(names, "query-output") {
		t.Errorf("the flags are %v", names)
	}
}

func TestFlagNamesNeverTakeAGlobalOne(t *testing.T) {
	for _, c := range catalog(t).Commands {
		seen := map[string]bool{}
		for _, f := range c.Flags {
			if seen[f.Name] || slices.Contains([]string{"help", "org", "server", "profile", "output", "columns", "body", "debug"}, f.Name) {
				t.Errorf("%s: flag --%s is taken", c.Name(), f.Name)
			}
			seen[f.Name] = true
		}
	}
}

func TestYAMLWritesAnAnswer(t *testing.T) {
	out, err := faces.YAML([]byte(`{"b":1,"a":["x"]}`))
	if err != nil || string(out) != "a:\n    - x\nb: 1\n" {
		t.Errorf("%q %v", out, err)
	}
	if _, err = faces.YAML([]byte("{")); err == nil {
		t.Error("an answer that is not JSON was written")
	}
}

// A path with a percent sign is not eligible: an escape such as %2e%2e or %2f can be read as a dot segment or a slash by a proxy or the
// server and so change what the path means.
func TestAPathWithAnEscapeHasNoCommand(t *testing.T) {
	cat := catalog(t)
	var op contract.Operation
	for _, c := range cat.Commands {
		op = c.Operation
		break
	}
	if reason := faces.Ineligible(op); reason != "" {
		t.Fatalf("the sample operation is not eligible: %s", reason)
	}
	op.Path = strings.Replace(op.Path, "/v1/", "/v1/%2e%2e/", 1)
	if faces.Ineligible(op) == "" {
		t.Errorf("%s has a command", op.Path)
	}
}

// A value that equals a literal segment of another route would make the request that route's: pipelines/trash is the list of the trash,
// not the pipeline called trash. The command refuses the value, naming the argument, and takes any other.
func TestAValueThatIsALiteralSegmentOfAnotherRouteIsRefused(t *testing.T) {
	c := command(t, "pipelinesGetPipeline")
	_, err := c.Request(faces.Input{Organization: "acme", Args: []string{"trash"}})
	var u *faces.UsageError
	if !errors.As(err, &u) || u.Kind != faces.UsageArgument || u.Wire != "pipeline" {
		t.Fatalf("the pipeline called trash: %v", err)
	}
	req, err := c.Request(faces.Input{Organization: "acme", Args: []string{"build"}})
	if err != nil || req.Path != "/v1/organizations/acme/pipelines/build" {
		t.Errorf("another name: %v %v", req.Path, err)
	}
	// The same rule holds for the Organization, which is a parameter of every path inside one.
	if _, err = command(t, "pipelinesListTrash").Request(faces.Input{Organization: "acme"}); err != nil {
		t.Errorf("a route with no parameter but the Organization: %v", err)
	}
}

// A usage error says what is wrong in a form another face can word for itself.
func TestAUsageErrorSaysWhatIsWrongWithoutTheWordsOfTheCommandLine(t *testing.T) {
	_, err := command(t, "gitListRepositories").Request(faces.Input{Organization: "acme", Flags: map[string]string{"limit": "many"}})
	var u *faces.UsageError
	if !errors.As(err, &u) || u.Kind != faces.UsageValue || u.Wire != "limit" || u.Source != faces.FromQuery || u.Expect != "a whole number" {
		t.Errorf("a limit that is not a number: %+v", u)
	}
}

// An operation that gives a file is a command that writes it where it is told, with the flag of its Range header beside it, and one that
// gives it as text is a command like any other.
func TestAFileIsACommandWithItsFlagsForTheFileAndTheRange(t *testing.T) {
	cat := catalog(t)
	cmd, ok := cat.Lookup("pipelines", "download-artifact")
	if !ok || !cmd.FileOut || cmd.FileIn || cmd.TakesBody {
		t.Fatalf("the download of an artifact is %+v, %v", cmd, ok)
	}
	if !slices.ContainsFunc(cmd.Flags, func(f faces.Flag) bool { return f.Wire == "Range" && f.Source == faces.FromHeader }) {
		t.Errorf("the command has no flag for the range: %+v", cmd.Flags)
	}
	if text := cmd.Help(); !strings.Contains(text, "--out FILE") || strings.Contains(text, "--in FILE") {
		t.Errorf("the help of the command:\n%s", text)
	}
	if log, found := cat.Lookup("pipelines", "read-step-log"); !found || !log.FileOut {
		t.Errorf("the log as bytes is %+v, %v", log, found)
	}
	if text, found := cat.Lookup("pipelines", "read-step-log-text"); !found || text.FileOut {
		t.Errorf("the log as text is %+v, %v", text, found)
	}
}

// The catalog names the operations an agent has no tool for, and why, so none is missing without a word, and no operation that takes or
// gives a file is a tool; the routes of a Station that take bytes are no command at all.
func TestTheAgentFaceListsWhyAFileIsNoTool(t *testing.T) {
	cat := catalog(t)
	skipped := map[string]string{}
	for _, s := range cat.AgentSkipped {
		skipped[s.OperationID] = s.Reason
	}
	for _, id := range []string{"pipelinesReadStepLog", "pipelinesDownloadArtifact"} {
		if !strings.HasPrefix(skipped[id], "file:") {
			t.Errorf("%s is left out of the agent face with the reason %q", id, skipped[id])
		}
	}
	if _, listed := skipped["pipelinesReadStepLogText"]; listed {
		t.Error("the log as text is left out of the agent face")
	}
	for _, c := range cat.Commands {
		if c.Operation.ID == "appendStationObject" || c.Operation.ID == "uploadStationObjectPart" {
			t.Errorf("%s, a route of a Station, is a command", c.Operation.ID)
		}
	}
	for _, op := range cat.Document().Operations() {
		if (op.BytesAnswer || (op.Body != nil && op.Body.Raw)) && faces.AgentIneligible(op) == "" {
			t.Errorf("%s gives or takes a file and is a tool", op.ID)
		}
	}
}
