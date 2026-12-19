package cli_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// commandOf is the area and verb the contract gives an operation.
func commandOf(t *testing.T, id string) (area, verb string) {
	t.Helper()
	cat, err := faces.Build(committed(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cat.Commands {
		if c.Operation.ID == id {
			return c.Area, c.Verb
		}
	}
	t.Fatalf("no command for %s", id)
	return "", ""
}

// operations are the requests the program made that were not for the contract.
func (f *fake) operations() []seen {
	var out []seen
	for _, s := range f.requests() {
		if s.path != "/v1/openapi.json" {
			out = append(out, s)
		}
	}
	return out
}

const repos = "/v1/organizations/acme/git/repositories"

// pages answers the list of repositories in three pages of one, by cursor; with forever it never ends. The bodies are fixed ahead, so
// what is written is never made from the request.
func pages(forever bool) func(w http.ResponseWriter, r *http.Request) {
	item := func(id string) string {
		return `{"id":"` + id + `","name":"repo-` + id + `","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}`
	}
	bodies := map[string]string{
		"":   `{"items":[` + item("one") + `],"next_cursor":"c2"}`,
		"c2": `{"items":[` + item("two") + `],"next_cursor":"c3"}`,
		"c3": `{"items":[` + item("three") + `]}`,
	}
	// without an end, each page names a next cursor of its own: a server that repeats one is the fault the client must stop at
	if forever {
		for i, c := range []string{"", "c2", "c3", "c4", "c5"} {
			bodies[c] = `{"items":[` + item("more"+strconv.Itoa(i)) + `],"next_cursor":"c` + strconv.Itoa(i+2) + `"}`
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		body, known := bodies[r.URL.Query().Get("cursor")]
		if !known {
			http.Error(w, "unknown cursor", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(body)); err != nil {
			panic(err)
		}
	}
}

func listed(f *fake) (cursors []string) {
	for _, s := range f.operations() {
		if s.path == repos {
			cursors = append(cursors, s.query)
		}
	}
	return cursors
}

func TestAllFollowsCursorsAndStops(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = pages(false)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--all", "--limit", "1", "--output", "json")
	var got struct{ Items []map[string]any }
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || len(got.Items) != 3 || strings.Contains(out, "next_cursor") {
		t.Fatalf("exit %d, out %q, err %q (%v)", code, out, errOut, err)
	}
	if c := listed(f); len(c) != 3 || c[0] != "limit=1" || c[1] != "cursor=c2&limit=1" || c[2] != "cursor=c3&limit=1" {
		t.Errorf("the requests: %v", c)
	}
}

func TestAllStopsAtTheBoundAndSaysSo(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = pages(true)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--all", "--max-pages", "3", "--output", "json")
	if code != 0 || len(listed(f)) != 3 || !strings.Contains(errOut, "stopped at --max-pages") || !strings.Contains(errOut, "--cursor") || strings.Count(out, `"id"`) != 3 {
		t.Errorf("exit %d, %d requests, out %q, err %q", code, len(listed(f)), out, errOut)
	}
	if code, _, errOut = w.run("", "git", "list-repositories", "--all", "--max-pages", "0"); code != 2 || !strings.Contains(errOut, "--max-pages takes a number") {
		t.Errorf("a bound of none: %d %q", code, errOut)
	}
}

func TestJSONLinesWritesOneItemOnALine(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = pages(false)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--all", "--output", "jsonl")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 3 {
		t.Fatalf("exit %d, lines %q, err %q", code, lines, errOut)
	}
	for _, l := range lines {
		var one map[string]any
		if err := json.Unmarshal([]byte(l), &one); err != nil || one["visibility"] != "private" {
			t.Errorf("a line: %q (%v)", l, err)
		}
	}
	f.answer = pages(false)
	if code, out, _ = w.run("", "git", "list-repositories", "--output", "jsonl"); code != 0 || strings.Count(out, "\n") != 1 {
		t.Errorf("one page: %d %q", code, out)
	}
	if code, _, errOut = w.run("", "ping", "echo", "--message", "hi", "--output", "jsonl"); code != 2 || !strings.Contains(errOut, "jsonl is for a list") {
		t.Errorf("jsonl on what is not a list: %d %q", code, errOut)
	}
}

func TestAllOnACommandThatIsNotAListIsAUsageError(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	before := len(f.operations())
	code, _, errOut := w.run("", "ping", "echo", "--message", "hi", "--all")
	if code != 2 || !strings.Contains(errOut, "--all is for a list") || len(f.operations()) != before {
		t.Errorf("exit %d, err %q, %d requests", code, errOut, len(f.operations())-before)
	}
}

// at is the object under a key of a decoded document.
func at(t *testing.T, from map[string]any, key string) map[string]any {
	t.Helper()
	got, ok := from[key].(map[string]any)
	if !ok {
		t.Fatalf("the contract has no object at %s", key)
	}
	return got
}

// requiring makes the key of the echo operation required, as the contract of a server can say.
func requiring(t *testing.T, contract []byte) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(contract, &doc); err != nil {
		t.Fatal(err)
	}
	post := at(t, at(t, at(t, doc, "paths"), "/v1/organizations/{organization}/echo"), "post")
	post["x-launchway-idempotency"] = "required"
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func echoKeys(f *fake) (keys []string) {
	for _, s := range f.operations() {
		if strings.HasSuffix(s.path, "/echo") {
			keys = append(keys, s.key)
		}
	}
	return keys
}

func TestARetryWithTheSameKeyIsReplayed(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.contract = requiring(t, f.contract)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) {
		f.reply(rw, 200, `{"id":"1","message":"hi","organization":"acme","principal":"p"}`)
	}
	w.login(f)
	args := []string{"ping", "echo", "--message", "hi"}
	code, _, errOut := w.run("", args...)
	if code != 0 || !strings.Contains(errOut, "--idempotency-key") {
		t.Fatalf("the first call: %d %q", code, errOut)
	}
	made := echoKeys(f)[0]
	if len(made) < 16 || !strings.Contains(errOut, made) {
		t.Fatalf("the key %q was not printed: %q", made, errOut)
	}
	if code, _, _ := w.run("", append(args, "--idempotency-key", made)...); code != 0 {
		t.Fatal("the retry failed")
	}
	if code, _, _ := w.run("", args...); code != 0 {
		t.Fatal("a new call failed")
	}
	got := echoKeys(f)
	if len(got) != 3 || got[1] != made || got[2] == made || got[2] == "" {
		t.Errorf("the keys sent: %v", got)
	}
}

func TestAnOptionalKeyIsSentOnlyWhenGiven(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) {
		f.reply(rw, 200, `{"id":"1","message":"hi","organization":"acme","principal":"p"}`)
	}
	w.login(f)
	w.run("", "ping", "echo", "--message", "hi")
	w.run("", "ping", "echo", "--message", "hi", "--idempotency-key", "my-own-key-0001")
	if got := echoKeys(f); len(got) != 2 || got[0] != "" || got[1] != "my-own-key-0001" {
		t.Errorf("the keys sent: %q", got)
	}
}

func TestAKeyForAnOperationThatTakesNoneIsRefused(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	before := len(f.operations())
	code, _, errOut := w.run("", "git", "list-repositories", "--idempotency-key", "a-key-0001")
	if code != 2 || !strings.Contains(errOut, "takes no idempotency key") || len(f.operations()) != before {
		t.Errorf("exit %d, err %q", code, errOut)
	}
}

func TestAnETagOperationWithoutIfMatchIsAUsageError(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	area, verb := commandOf(t, "gitDeleteRepository")
	before := len(f.operations())
	code, _, errOut := w.run("", area, verb, "r1", "--yes")
	if code != 2 || !strings.Contains(errOut, "--if-match") || !strings.Contains(errOut, "--fetch-etag") || len(f.operations()) != before {
		t.Errorf("exit %d, err %q, %d requests", code, errOut, len(f.operations())-before)
	}
	if code, _, errOut = w.run("", "git", "list-repositories", "--if-match", `"v1"`); code != 2 || !strings.Contains(errOut, "takes no --if-match") {
		t.Errorf("an ETag for what has none: %d %q", code, errOut)
	}
}

func TestIfMatchIsSentAsGiven(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	var matched string
	f.answer = func(rw http.ResponseWriter, r *http.Request) {
		matched = r.Header.Get("If-Match")
		f.reply(rw, 200, `{}`)
	}
	w.login(f)
	area, verb := commandOf(t, "gitDeleteRepository")
	if code, _, errOut := w.run("", area, verb, "r1", "--yes", "--if-match", `"abc"`); code != 0 || matched != `"abc"` {
		t.Errorf("exit %d, If-Match %q, err %q", code, matched, errOut)
	}
}

func TestFetchETagReadsFirstAndSaysSo(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	var order []string
	var matched string
	f.answer = func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/openapi.json" && !strings.HasSuffix(r.URL.Path, "/whoami") {
			order = append(order, r.Method+" "+r.URL.Path)
		}
		if r.Method == http.MethodGet {
			rw.Header().Set("ETag", `"read-1"`)
			f.reply(rw, 200, `{"id":"r1","name":"x","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}`)
			return
		}
		matched = r.Header.Get("If-Match")
		f.reply(rw, 200, `{}`)
	}
	w.login(f)
	area, verb := commandOf(t, "gitDeleteRepository")
	code, _, errOut := w.run("", area, verb, "r1", "--yes", "--fetch-etag")
	if code != 0 || strings.Join(order, ",") != "GET "+repos+"/r1,DELETE "+repos+"/r1" || matched != `"read-1"` || !strings.Contains(errOut, "read the ETag first") {
		t.Errorf("exit %d, order %v, If-Match %q, err %q", code, order, matched, errOut)
	}
	if code, _, errOut = w.run("", area, verb, "r1", "--yes", "--fetch-etag", "--if-match", `"a"`); code != 2 || !strings.Contains(errOut, "cannot go together") {
		t.Errorf("both: %d %q", code, errOut)
	}
	if code, _, errOut = w.run("", "git", "list-repositories", "--fetch-etag"); code != 2 || !strings.Contains(errOut, "--fetch-etag is for an update") {
		t.Errorf("a read: %d %q", code, errOut)
	}
}

func sent(f *fake, method string) int {
	n := 0
	for _, s := range f.operations() {
		if s.method == method {
			n++
		}
	}
	return n
}

func TestADestructiveCommandOffATerminalNeedsYes(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{}`) }
	w.login(f)
	area, verb := commandOf(t, "gitDeleteRepository")
	code, _, errOut := w.run("", area, verb, "r1", "--if-match", `"a"`)
	if code != 2 || !strings.Contains(errOut, "give --yes") || sent(f, "DELETE") != 0 {
		t.Fatalf("without --yes: %d %q", code, errOut)
	}
	if code, _, _ = w.run("", area, verb, "r1", "--if-match", `"a"`, "--yes"); code != 0 || sent(f, "DELETE") != 1 {
		t.Errorf("with --yes: %d, %d deletions", code, sent(f, "DELETE"))
	}
}

func TestOnATerminalOnlyTheNameOfTheCommandConfirms(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{}`) }
	w.login(f)
	w.terminal, w.person = true, true
	area, verb := commandOf(t, "gitDeleteRepository")
	args := []string{area, verb, "r1", "--if-match", `"a"`}
	for _, answer := range []string{"yes\n", "\n", "", area + " " + verb + "x\n"} {
		if code, _, errOut := w.run(answer, args...); code != 2 || !strings.Contains(errOut, "not confirmed") || sent(f, "DELETE") != 0 {
			t.Fatalf("the answer %q: %d %q, %d deletions", answer, code, errOut, sent(f, "DELETE"))
		}
	}
	if code, _, errOut := w.run(area+" "+verb+"\n", args...); code != 0 || sent(f, "DELETE") != 1 || !strings.Contains(errOut, "Type") {
		t.Errorf("the name: %d %q, %d deletions", code, errOut, sent(f, "DELETE"))
	}
	if code, _, _ := w.run("", append(args, "--yes")...); code != 0 || sent(f, "DELETE") != 2 {
		t.Errorf("--yes on a terminal: %d, %d deletions", code, sent(f, "DELETE"))
	}
}

func TestADecisionAsksToo(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{}`) }
	w.login(f)
	area, verb := commandOf(t, "gitUpdateRepository")
	code, _, errOut := w.run("{}", area, verb, "r1", "--if-match", `"a"`, "--body", "-")
	if code != 2 || !strings.Contains(errOut, "settles a decision") || sent(f, "PATCH") != 0 {
		t.Errorf("a decision with no --yes: %d %q, %d changes", code, errOut, sent(f, "PATCH"))
	}
}

func TestAReadAndAChangeNeverAsk(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{"items":[]}`) }
	w.login(f)
	w.terminal = true
	if code, _, errOut := w.run("", "git", "list-repositories"); code != 0 || strings.Contains(errOut, "Type") {
		t.Errorf("a read on a terminal: %d %q", code, errOut)
	}
}

// An answer that comes down a pipe is not a person's: with output on a terminal but input from a pipe, the command is refused until
// --yes, whatever the pipe says, and nothing is sent.
func TestAPipedAnswerCannotConfirmARemoval(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{}`) }
	w.login(f)
	w.terminal = true // standard output is a terminal; standard input and error are not
	area, verb := commandOf(t, "gitDeleteRepository")
	code, _, errOut := w.run(area+" "+verb+"\n", area, verb, "r1", "--if-match", `"a"`)
	if code != 2 || !strings.Contains(errOut, "give --yes") || sent(f, "DELETE") != 0 {
		t.Errorf("a piped answer: %d %q, %d deletions", code, errOut, sent(f, "DELETE"))
	}
}

// Usage errors come before any question, with --fetch-etag as without it: a command that cannot be made is not asked about, and
// nothing is read.
// Either terminal missing is enough: the question is written to error and answered on input.
func TestOneMissingTerminalIsEnoughToRefuse(t *testing.T) {
	for name, lose := range map[string]func(w *world){"input": func(w *world) { w.lostIn = true }, "error": func(w *world) { w.lostErr = true }} {
		t.Run(name, func(t *testing.T) {
			f, w := newFake(t), newWorld(t)
			f.answer = func(rw http.ResponseWriter, _ *http.Request) { f.reply(rw, 200, `{}`) }
			w.login(f)
			w.terminal, w.person = true, true
			lose(w)
			area, verb := commandOf(t, "gitDeleteRepository")
			code, _, errOut := w.run(verb+"\n", area, verb, "r1", "--if-match", `"a"`)
			if code != 2 || !strings.Contains(errOut, "give --yes") || sent(f, "DELETE") != 0 {
				t.Errorf("%d %q, %d deletions", code, errOut, sent(f, "DELETE"))
			}
		})
	}
}

func TestAUsageErrorComesBeforeTheQuestionAndTheRead(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	w.terminal, w.person = true, true
	area, verb := commandOf(t, "gitDeleteRepository")
	before := len(f.operations())
	code, _, errOut := w.run("", area, verb, "--fetch-etag") // the repository argument is missing
	if code != 2 || strings.Contains(errOut, "Type") || len(f.operations()) != before {
		t.Errorf("a missing argument: %d %q, %d requests", code, errOut, len(f.operations())-before)
	}
}

// A list whose server gives the cursor it was just asked for would not end: it stops at once, with the warning, not at --max-pages.
func TestAllStopsWhenTheServerRepeatsTheCursor(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	item := `{"id":"x","name":"r","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}`
	f.answer = func(rw http.ResponseWriter, _ *http.Request) {
		f.reply(rw, 200, `{"items":[`+item+`],"next_cursor":"same"}`)
	}
	w.login(f)
	code, _, errOut := w.run("", "git", "list-repositories", "--all", "-o", "json")
	if code != 0 || len(listed(f)) != 2 || !strings.Contains(errOut, "the cursor it was just asked for") {
		t.Errorf("a repeated cursor: %d, %d requests, %q", code, len(listed(f)), errOut)
	}
}
