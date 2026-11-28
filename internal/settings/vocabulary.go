package settings

import (
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// The vocabulary is the ONE table of Launchway's own words. Everything that
// shows a word to a person reads it: the web app (served in the configuration
// overview, mirrored in web/src/vocabulary.json), the command line, the
// sentences the API and the notifications build, the MCP descriptions and the
// documentation tools (docs/vocabulary.json, scripts/vocabulary). The mirrors
// are generated from this table and a test keeps them equal:
//
//	UPDATE_VOCABULARY=1 go test ./internal/settings -run TestVocabularyMirrors
//
// To add a word: add a Word below (key neutral and permanent, the word, its plain
// meaning), run the command above, then `scripts/vocabulary-fix --docs` and
// `make vocabulary`. A key is never renamed or reused: it is how a word is found
// by code. Words are display labels only; flags, API fields, enum values, URLs and
// file names never change with a rename.

// Forms are the shapes of one word. One and Many are capitalized as a
// name ("Flight", "Flights"); the verb forms are lower case ("launch", "launched",
// "launching") and exist only for a word used as a verb.
type Forms struct {
	One   string `json:"one"`
	Many  string `json:"many,omitempty"`
	Do    string `json:"do,omitempty"`
	Did   string `json:"did,omitempty"`
	Doing string `json:"doing,omitempty"`
}

// Word is one concept: its stable key, the word Launchway shows, and the plain
// meaning of that word (the same word, except for the three theme words Flight,
// Launch and Clearance, whose plain meaning is run, deploy and approval).
type Word struct {
	Key        string   `json:"key"`
	Group      string   `json:"group"`
	Word       Forms    `json:"word"`
	Plain      Forms    `json:"plain"`
	Meaning    string   `json:"meaning"`
	Renameable bool     `json:"renameable"`
	Identifier string   `json:"identifier,omitempty"`
	MustNotBe  []string `json:"mustNotBeCalled,omitempty"`
}

// VocabGroups are the groups, in the order the Words page shows them, with a title.
var VocabGroups = []struct{ ID, Title string }{
	{"levels", "Levels"}, {"work", "Work"}, {"delivery", "Delivery"}, {"platform", "Platform"}, {"roles", "Roles"}, {"statuses", "Statuses"},
}

func f(one string) Forms { return Forms{One: one} }
func fv(one, many, do, did, doing string) Forms {
	return Forms{One: one, Many: many, Do: do, Did: did, Doing: doing}
}

// vocabulary is the table. Order is the order of the Words page.
var vocabulary = []Word{
	// levels
	{Key: "installation", Group: "levels", Word: fv("Organization", "Organizations", "", "", ""), Plain: fv("Organization", "Organizations", "", "", ""),
		Meaning: "The whole installation, and every customer's own walled-off space on the hosted service: the top level.", Renameable: true,
		MustNotBe: []string{"tenant", "workspace", "account", "instance", "Base (word retired)"}},
	{Key: "organization", Group: "levels", Word: fv("Group", "Groups", "", "", ""), Plain: fv("Group", "Groups", "", "", ""),
		Meaning: "A set of Projects that share people and settings: the second level.", Renameable: true, Identifier: "organization (kind name today: organisation)",
		MustNotBe: []string{"org", "organisation", "company (in product text)", "tenant", "Wing (word retired)"}},
	{Key: "unit", Group: "levels", Word: fv("Project", "Projects", "", "", ""), Plain: fv("Project", "Projects", "", "", ""),
		Meaning: "A named folder of Repositories and pipelines with its own people, settings, measures and cards: the third level.", Renameable: true,
		MustNotBe: []string{"Squadron (word retired)", "folder", "namespace", "workspace", "team"}},
	{Key: "project", Group: "levels", Word: fv("Repository", "Repositories", "", "", ""), Plain: fv("Repository", "Repositories", "", "", ""),
		Meaning: "One repository and its pipelines: the fourth level. Its pipelines can be assigned to a Project.", Renameable: true,
		MustNotBe: []string{"Flight (that word now means a pipeline run)", "repo (as the level)", "app (that is an application, a deployed thing)", "codebase"}},

	// work
	{Key: "runner", Group: "work", Word: f("Runner"), Plain: f("Runner"),
		Meaning: "A machine or service that does the work of a pipeline's steps.", Renameable: true, MustNotBe: []string{"Station (word retired)", "agent (for a runner)", "worker", "node"}},
	{Key: "runner_group", Group: "work", Word: f("Runner pool"), Plain: f("Runner pool"),
		Meaning: "A group of runners that share a purpose, such as every runner that can build images.", Renameable: true, MustNotBe: []string{"Ramp (word retired)", "runner group", "fleet"}},
	{Key: "run", Group: "work", Word: fv("Flight", "Flights", "", "", ""), Plain: f("Run"),
		Meaning: "One execution of a pipeline, from the first step to the last. Written Flight #42, a pipeline run.", Renameable: true, MustNotBe: []string{"Sortie (word retired)", "build (for any run)", "job (for a whole run)", "execution"}},
	{Key: "queue", Group: "work", Word: f("Queue"), Plain: f("Queue"),
		Meaning: "Where flights wait until a runner or a slot is free, and the reason each one is waiting.", Renameable: true, MustNotBe: []string{"Holding pattern (word retired)", "backlog"}},
	{Key: "run_log", Group: "work", Word: fv("Logs", "Logs", "", "", ""), Plain: fv("Logs", "Logs", "", "", ""),
		Meaning: "The recorded output of every step of a flight, kept so you can read what happened.", Renameable: true, MustNotBe: []string{"Flight recorder (word retired)", "console output"}},
	{Key: "debrief", Group: "work", Word: f("Test report"), Plain: f("Test report"),
		Meaning: "The report of a flight's tests: what passed, what failed and why, which are flaky, and its exports.", Renameable: true, MustNotBe: []string{"Debrief (word retired)", "post-mortem (for every run)"}},
	{Key: "schedule", Group: "work", Word: f("Schedule"), Plain: f("Schedule"),
		Meaning: "A flight that starts by itself at set times, such as every night.", Renameable: true, MustNotBe: []string{"Patrol (word retired)", "cron job (in text a person reads)"}},

	// delivery
	{Key: "deploy", Group: "delivery", Word: fv("Launch", "Launches", "launch", "launched", "launching"), Plain: fv("Deploy", "Deploys", "deploy", "deployed", "deploying"),
		Meaning: "Put a version of your software into an environment, such as testing or production. A launch is a deployment.", Renameable: true, MustNotBe: []string{"release (for the act of putting live)", "push to production"}},
	{Key: "environment", Group: "delivery", Word: f("Environment"), Plain: f("Environment"),
		Meaning: "A place your software runs, such as development, testing or production.", Renameable: true, MustNotBe: []string{"Airfield (word retired)", "stage (for a place)", "target"}},
	{Key: "rollback", Group: "delivery", Word: fv("Rollback", "Rollbacks", "roll back", "rolled back", "rolling back"), Plain: fv("Rollback", "Rollbacks", "roll back", "rolled back", "rolling back"),
		Meaning: "Go back to the previous working version after a launch.", Renameable: true, MustNotBe: []string{"Return to base (word retired)", "revert (for a deployment)", "undo"}},
	{Key: "emergency_rollback", Group: "delivery", Word: fv("Emergency rollback", "Emergency rollbacks", "roll back immediately", "rolled back immediately", "rolling back immediately"), Plain: fv("Emergency rollback", "Emergency rollbacks", "roll back immediately", "rolled back immediately", "rolling back immediately"),
		Meaning: "Go back at once, skipping the checks and waits, when production is hurt.", Renameable: true, MustNotBe: []string{"Abort (word retired)", "panic button", "kill (for a deployment)"}},
	{Key: "canary", Group: "delivery", Word: f("Canary"), Plain: f("Canary"),
		Meaning: "A small first share of traffic or machines that gets the new version before everyone, to catch problems early.", Renameable: true, MustNotBe: []string{"Pathfinder (word retired)", "test group"}},
	{Key: "post_deploy_watch", Group: "delivery", Word: f("Post-launch watch"), Plain: f("Post-launch watch"),
		Meaning: "The time after a launch when Launchway keeps watching health signals and can go back by itself.", Renameable: true, MustNotBe: []string{"Overwatch (word retired)", "soak (for the watch)"}},
	{Key: "toggle", Group: "delivery", Word: f("Feature toggle"), Plain: f("Feature toggle"),
		Meaning: "A setting that turns a feature on or off without a new launch.", Renameable: true, MustNotBe: []string{"feature flag (in text a person reads)"}},
	{Key: "kill_switch", Group: "delivery", Word: f("Kill switch"), Plain: f("Kill switch"),
		Meaning: "A switch that turns a feature off for everyone at once.", Renameable: true, MustNotBe: []string{"Master switch (word retired)", "kill (for the act)"}},
	{Key: "release_unit", Group: "delivery", Word: f("Release group"), Plain: f("Release group"),
		Meaning: "Several things that are released together and move as one.", Renameable: true, MustNotBe: []string{"Formation (word retired)", "bundle"}},
	{Key: "preflight", Group: "delivery", Word: f("Checks"), Plain: f("Checks"),
		Meaning: "The checks made before a flight, a merge or a launch.", Renameable: true, MustNotBe: []string{"Preflight (word retired)", "pre-checks", "gate checks"}},
	{Key: "checklist", Group: "delivery", Word: f("Checklist"), Plain: f("Checklist"),
		Meaning: "The list of things that must be true before a change goes on.", Renameable: true, MustNotBe: []string{"gate list"}},
	{Key: "clearance", Group: "delivery", Word: f("Clearance"), Plain: f("Approval"),
		Meaning: "A person decides whether a change may go on, by approving or rejecting it. A clearance is an approval.", Renameable: true, MustNotBe: []string{"sign-off", "gate (for the thing a person gives)"}},
	{Key: "go", Group: "delivery", Word: f("Approve"), Plain: f("Approve"),
		Meaning: "The recorded answer that lets the flight continue.", Renameable: true, MustNotBe: []string{"Go (word retired)"}},
	{Key: "no_go", Group: "delivery", Word: f("Reject"), Plain: f("Reject"),
		Meaning: "The recorded answer that fails the step.", Renameable: true, MustNotBe: []string{"No-go (word retired)", "nogo", "no go", "NoGo"}},
	{Key: "hold", Group: "delivery", Word: f("Freeze"), Plain: f("Freeze"),
		Meaning: "A time when changes may not go out.", Renameable: true, MustNotBe: []string{"Hold (word retired)", "blackout", "code freeze"}},
	{Key: "flight_plan", Group: "delivery", Word: f("Pipeline template"), Plain: f("Pipeline template"),
		Meaning: "A complete, ready-made pipeline for a kind of repository, with a few things to fill in.", Renameable: true,
		MustNotBe: []string{"Flight plan (word retired)", "blueprint", "boilerplate"}},
	{Key: "maneuver", Group: "delivery", Word: f("Step template"), Plain: f("Step template"),
		Meaning: "A reusable step, or a few steps, that a pipeline uses by name: build an image, deliver to an environment.", Renameable: true,
		MustNotBe: []string{"Maneuver (word retired)", "macro", "action (that is another product's word)", "module"}},
	{Key: "hangar", Group: "delivery", Word: f("Library"), Plain: f("Library"),
		Meaning: "The library of pipeline templates and step templates that ships with Launchway, and the page that shows it.", Renameable: true,
		MustNotBe: []string{"Hangar (word retired)", "marketplace", "store"}},
	{Key: "payload", Group: "delivery", Word: f("Contents"), Plain: f("Contents"),
		Meaning: "What a change delivers.", Renameable: true, MustNotBe: []string{"delivery contents", "manifest (that is a file)"}},
	{Key: "in_flight", Group: "delivery", Word: f("In progress"), Plain: f("In progress"),
		Meaning: "A change on its way to production.", Renameable: true, MustNotBe: []string{"In flight (word retired)"}},
	{Key: "launch_line", Group: "delivery", Word: f("Delivery path"), Plain: f("Delivery path"),
		Meaning: "The path a change travels, from commit to production.", Renameable: true,
		MustNotBe: []string{"Launch line (word retired)", "pipeline view (a pipeline is the definition; the delivery path is the path of one change)"}},

	// platform
	{Key: "home", Group: "platform", Word: f("Home"), Plain: f("Home"),
		Meaning: "The first page: what needs you now, and a map of everything Launchway holds.", Renameable: true, MustNotBe: []string{"Tower (word retired)", "dashboard (for the first page)"}},
	{Key: "monitoring", Group: "platform", Word: fv("Monitoring", "Monitoring", "", "", ""), Plain: fv("Monitoring", "Monitoring", "", "", ""),
		Meaning: "Health, metrics and the map of how services talk to each other.", Renameable: true, MustNotBe: []string{"Radar (word retired)", "observability (in screens)"}},
	{Key: "notifications", Group: "platform", Word: fv("Notifications", "Notifications", "", "", ""), Plain: fv("Notifications", "Notifications", "", "", ""),
		Meaning: "Messages Launchway sends when something needs attention, and where they go.", Renameable: true, MustNotBe: []string{"Comms (word retired)"}},
	{Key: "registry", Group: "platform", Word: fv("Artifacts", "Artifacts", "", "", ""), Plain: fv("Artifacts", "Artifacts", "", "", ""),
		Meaning: "Launchway's built-in store for container images, packages and charts.", Renameable: true, MustNotBe: []string{"Depot (word retired)", "registry (in screens)", "repository (for the store)"}},
	{Key: "artifact", Group: "platform", Word: f("Artifact"), Plain: f("Artifact"),
		Meaning: "A file or image a pipeline builds and keeps, such as a package or container image.", Renameable: true, MustNotBe: []string{"Cargo (word retired)", "build output"}},
	{Key: "standards", Group: "platform", Word: fv("Policies", "Policies", "", "", ""), Plain: fv("Policies", "Policies", "", "", ""),
		Meaning: "The checks every repository gets without asking, and the gates that block a change that introduces a serious problem.", Renameable: true, MustNotBe: []string{"Standing orders (word retired)", "compliance rules", "default policy"}},
	{Key: "scan", Group: "platform", Word: f("Security scan"), Plain: f("Security scan"),
		Meaning: "The stage the policies add to every flight: the security checks, then one verdict on what the change introduces.", Renameable: true, MustNotBe: []string{"Inspection (word retired)", "scan job"}},
	{Key: "dependency_updates", Group: "platform", Word: fv("Dependency updates", "Dependency updates", "", "", ""), Plain: fv("Dependency updates", "Dependency updates", "", "", ""),
		Meaning: "Proposed updates to the libraries a repository uses, opened as pull requests.", Renameable: true, MustNotBe: []string{"Maintenance (word retired)"}},
	{Key: "chaos_test", Group: "platform", Word: f("Chaos test"), Plain: f("Chaos test"),
		Meaning: "A planned failure, such as stopping a service, to prove the system recovers.", Renameable: true, MustNotBe: []string{"Drill (word retired)"}},
	{Key: "learn", Group: "platform", Word: f("Learn"), Plain: f("Learn"),
		Meaning: "Short lessons that teach Launchway by doing.", Renameable: true, MustNotBe: []string{"Flight school (word retired)"}},
	{Key: "first_run", Group: "platform", Word: f("Setup"), Plain: f("Setup"),
		Meaning: "The guided setup the first time Launchway starts.", Renameable: true, MustNotBe: []string{"In-processing (word retired)"}},
	{Key: "guide", Group: "platform", Word: f("Assistant"), Plain: f("Assistant"),
		Meaning: "The helper panel beside every page: where you are and what you can do next.", Renameable: true, MustNotBe: []string{"Wingman (word retired)", "guide", "copilot", "chatbot", "bot"}},
	{Key: "logbook", Group: "platform", Word: f("Audit log"), Plain: f("Audit log"),
		Meaning: "The append-only record of who did what, and when.", Renameable: true, MustNotBe: []string{"Logbook (word retired)", "audit trail"}},
	{Key: "site_agent", Group: "platform", Word: f("Site agent"), Plain: f("Site agent"),
		Meaning: "The small program Launchway runs inside a customer's own network, so the customer's systems never open a port to it.", Renameable: true, MustNotBe: []string{"Detachment (word retired)", "delegate", "remote agent", "connector"}},

	// roles
	{Key: "owner", Group: "roles", Word: f("Owner"), Plain: f("Owner"),
		Meaning: "Can do everything, including who may do what. Today the stored role is admin; there is no owner role.", Renameable: true, MustNotBe: []string{"Commander (word retired)"}},
	{Key: "approver", Group: "roles", Word: f("Approver"), Plain: f("Approver"),
		Meaning: "Decides whether a change may go on. Today the stored role is operator; there is no approver role yet.", Renameable: true, MustNotBe: []string{"Controller (word retired)"}},
	{Key: "developer", Group: "roles", Word: f("Developer"), Plain: f("Developer"),
		Meaning: "Writes code and starts flights. Today the stored role is operator; there is no developer role.", Renameable: true, MustNotBe: []string{"Pilot (word retired)"}},
	{Key: "viewer", Group: "roles", Word: f("Viewer"), Plain: f("Viewer"),
		Meaning: "Can read everything and change nothing. The stored role is viewer, as the word says.", Renameable: true, MustNotBe: []string{"Observer (word retired)"}},

	// statuses: not renameable
	{Key: "queued", Group: "statuses", Word: f("Queued"), Plain: f("Queued"), Meaning: "Waiting for a runner or a free slot.", MustNotBe: []string{"Holding (word retired)"}},
	{Key: "running", Group: "statuses", Word: f("Running"), Plain: f("Running"), Meaning: "Working right now.", MustNotBe: []string{"Airborne (word retired)"}},
	{Key: "succeeded", Group: "statuses", Word: f("Succeeded"), Plain: f("Succeeded"), Meaning: "Finished, and everything passed.", MustNotBe: []string{"Mission complete (word retired)"}},
	{Key: "failed", Group: "statuses", Word: f("Failed"), Plain: f("Failed"), Meaning: "Finished, and something did not pass."},
	{Key: "canceled", Group: "statuses", Word: f("Canceled"), Plain: f("Canceled"), Meaning: "Stopped on purpose before it finished.", MustNotBe: []string{"Scrubbed (word retired)"}},
	{Key: "rolled_back", Group: "statuses", Word: f("Rolled back"), Plain: f("Rolled back"), Meaning: "Went back to the previous version.", MustNotBe: []string{"Returned to base (word retired)"}},
	{Key: "waiting", Group: "statuses", Word: f("Waiting"), Plain: f("Waiting"), Meaning: "Paused until a person decides or a condition is met."},
}

// Vocabulary returns the table (a copy).
func Vocabulary() []Word { return slices.Clone(vocabulary) }

// VocabularyWord finds a word by key.
func VocabularyWord(key string) (Word, bool) {
	for _, w := range vocabulary {
		if w.Key == key {
			return w, true
		}
	}
	return Word{}, false
}

// TermKeys are the words an installation may rename.
var TermKeys = func() []string {
	var out []string
	for _, w := range vocabulary {
		if w.Renameable {
			out = append(out, w.Key)
		}
	}
	return out
}()

// theme reports whether the word is one of the theme words (Flight, Launch, Clearance): the ones that read as
// names and are always shown with their plain meaning where they are first introduced.
func (w Word) theme() bool { return w.Word.One != w.Plain.One }

func (f Forms) plural() string {
	if f.Many != "" {
		return f.Many
	}
	return pluralOf(f.One)
}

// Words resolves words with the installation's renames: the Go equivalent of the
// web helper. The zero value is the default words.
type Words struct{ t Terms }

// Words is the helper for these terms.
func (t Terms) Words() Words { return Words{t: t} }

// DefaultWords is the helper for the default words.
func DefaultWords() Words { return Words{} }

// One is the word as a name, singular: "Flight". An unknown key is returned readably.
func (w Words) One(key string) string {
	if v := w.t.Overrides[key]; v != "" {
		return v
	}
	if d, ok := VocabularyWord(key); ok {
		return d.Word.One
	}
	k := strings.ReplaceAll(key, "_", " ")
	if k == "" {
		return k
	}
	return strings.ToUpper(k[:1]) + k[1:]
}

// Many is the plural: "Flights".
func (w Words) Many(key string) string {
	if v := w.t.Overrides[key+"_plural"]; v != "" {
		return v
	}
	if v := w.t.Overrides[key]; v != "" {
		return pluralOf(v)
	}
	if d, ok := VocabularyWord(key); ok {
		return d.Word.plural()
	}
	return pluralOf(w.One(key))
}

// Plain is the plain word of the key  ("Run"), for a tooltip or a confirmation.
func (w Words) Plain(key string) string {
	if d, ok := VocabularyWord(key); ok {
		return d.Plain.One
	}
	return w.One(key)
}

// Verb is a verb form: form is "do" (launch), "did" (launched) or "doing" (launching).
// A word with no verb form gives its name, lower-cased.
func (w Words) Verb(key, form string) string {
	if d, ok := VocabularyWord(key); ok {
		fm := d.Word
		var v string
		switch form {
		case "does":
			b := w.Verb(key, "do")
			if strings.HasSuffix(b, "s") || strings.HasSuffix(b, "x") || strings.HasSuffix(b, "ch") || strings.HasSuffix(b, "sh") {
				return b + "es"
			}
			return b + "s"
		case "did":
			v = fm.Did
		case "doing":
			v = fm.Doing
		default:
			v = fm.Do
		}
		if v != "" && w.t.Overrides[key] == "" {
			return v
		}
	}
	return strings.ToLower(w.One(key))
}

// mid is a word in the middle of a sentence. The level words and the theme words
// (Flight, Launch, Clearance) stay capitalized as names; every other word reads as
// ordinary English.
func (w Words) mid(key, s string) string {
	d, ok := VocabularyWord(key)
	if (ok && (d.Group == "levels" || d.theme())) || s == "" {
		return s
	}
	if strings.ContainsAny(s[1:], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

var articleHole = regexp.MustCompile(`\b([Aa])n? (\{[A-Za-z_]+(?::\w+)?\})`)

// Say fills a sentence: {run} {runs} {Run} {deploy:do} {deploy:did} {deploy:doing} {run:plain}.
// An unknown name is left as written, so a sentence with braces for another reason survives.
func (w Words) Say(text string) string {
	// "a {environment}" becomes "an Environment" or "a Runner": the article follows the word that is shown.
	text = articleHole.ReplaceAllStringFunc(text, func(all string) string {
		m := articleHole.FindStringSubmatch(all)
		out, ok := w.fill(m[2][1 : len(m[2])-1])
		if !ok || out == "" {
			return all
		}
		n := ""
		if strings.ContainsRune("aeiouAEIOU", rune(out[0])) {
			n = "n"
		}
		return m[1] + n + " " + out
	})
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] != '{' {
			b.WriteByte(text[i])
			i++
			continue
		}
		j := strings.IndexByte(text[i:], '}')
		if j < 0 {
			b.WriteString(text[i:])
			break
		}
		raw := text[i+1 : i+j]
		if out, ok := w.fill(raw); ok {
			b.WriteString(out)
		} else {
			b.WriteString(text[i : i+j+1])
		}
		i += j + 1
	}
	return b.String()
}

func (w Words) fill(raw string) (string, bool) {
	name, mod, _ := strings.Cut(raw, ":")
	if name == "" {
		return "", false
	}
	upper := name[0] >= 'A' && name[0] <= 'Z'
	key := strings.ToLower(name[:1]) + name[1:]
	known := func(k string) bool { _, ok := VocabularyWord(k); return ok }
	plural := false
	if !known(key) && strings.HasSuffix(key, "s") && known(strings.TrimSuffix(key, "s")) {
		key, plural = strings.TrimSuffix(key, "s"), true
	} else if !known(key) {
		return "", false
	}
	switch mod {
	case "do", "does", "did", "doing":
		v := w.Verb(key, mod)
		if upper {
			v = strings.ToUpper(v[:1]) + v[1:]
		}
		return v, true
	case "plain":
		return strings.ToLower(w.Plain(key)), true
	case "":
	default:
		return "", false
	}
	s := w.One(key)
	if plural {
		s = w.Many(key)
	}
	if upper {
		return s, true
	}
	return w.mid(key, s), true
}

// WebVocabulary is the table as the web app and the overview carry it: without the
// notes only the documentation tools read.
func WebVocabulary() []Word {
	out := Vocabulary()
	for i := range out {
		out[i].MustNotBe, out[i].Identifier = nil, ""
	}
	return out
}

// current holds the words of the installation this process serves, recorded whenever its configuration is composed,
// so a sentence built far from the settings (an API error, a notification) can say its words the way the
// installation chose them. Before any configuration is read it is the default words.
var current atomic.Pointer[Words]

// SetCurrentTerms records the installation's renames.
func SetCurrentTerms(t Terms) { w := t.Words(); current.Store(&w) }

// CurrentWords is the helper for the installation's words.
func CurrentWords() Words {
	if w := current.Load(); w != nil {
		return *w
	}
	return DefaultWords()
}
