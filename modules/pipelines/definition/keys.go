package definition

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// The grammar of the file is a closed list of keys for each kind of mapping (PIPE-20). A key is supported, or
// it is recognized and refused ("not yet supported", with what to do today), or it is unknown. The same lists
// make the error messages, the published JSON Schema and the reference page, so a key cannot be in one and
// not in the others (PIPE-21); the tests hold them to the parser.
//
// Some refused keys are written ahead of what runs them: their values are read and checked, so that a mistake
// in one is reported now, and the key is then refused all the same. A file is never accepted with a setting
// that nothing carries out. The slice that makes the platform run such a key clears its refusal here and gives
// the definitions that use it a version of their own (see SchemaVersion).

const (
	pipelineNamePattern = `^[a-z0-9][a-z0-9-]{0,62}$`
	stepNamePattern     = `^[a-z0-9][a-z0-9_-]{0,62}$`
	artifactNamePattern = `^[a-z0-9][a-z0-9._-]{0,62}$`
	envNamePattern      = `^[A-Za-z_][A-Za-z0-9_]*$`
	storeNamePattern    = `^[a-z][a-z0-9_-]{0,62}$`
)

var (
	pipelineNameRe = regexp.MustCompile(pipelineNamePattern)
	stepNameRe     = regexp.MustCompile(stepNamePattern)
	artifactNameRe = regexp.MustCompile(artifactNamePattern)
	envNameRe      = regexp.MustCompile(envNamePattern)
	storeNameRe    = regexp.MustCompile(storeNamePattern)
)

// keySpec describes one key of a mapping.
type keySpec struct {
	name string
	// doc is one line, shown by the schema and the reference.
	doc string
	// later is set for a key that is recognized and refused: it says what is not supported yet and, where there
	// is one, what to do today.
	later string
	// checked is set for a refused key whose value is still read and checked.
	checked bool
	// shape is the key's value as a JSON Schema fragment.
	shape func(Limits) map[string]any
	// example is a YAML value that is valid for the key in its place, for the tests and the reference.
	example string
	// read reads the value of a key of a step body (see body.go); keys of the other mappings are read by the parser.
	read readFn
	// required is true for a key a body must have.
	required bool
	// def is the value that is the same as the key left out; a body does not keep it.
	def any
}

// object is one kind of mapping in the file.
type object struct {
	// id is its name in the schema.
	id string
	// title says what it is in a sentence: "a step".
	title string
	keys  []keySpec
	// later is set for the table of a kind of step that is checked and refused: it says so.
	later string
	// ahead is true for a table that is reached only through refused keys.
	ahead bool
	// check judges what the keys of a body mean together once each is read: which of them go together. It reports
	// false after saying why.
	check func(p *parser, n *yaml.Node, at string, v map[string]any) bool
}

func (o object) find(name string) (keySpec, bool) {
	for _, k := range o.keys {
		if k.name == name {
			return k, true
		}
	}
	return keySpec{}, false
}

// supported lists the keys the parser reads, in the order the reference shows them.
func (o object) supported() []string {
	var out []string
	for _, k := range o.keys {
		if k.later == "" {
			out = append(out, k.name)
		}
	}
	return out
}

// grammar is every kind of mapping of the file.
type grammar struct {
	top, on, push, pullRequest, checkout, supersede, defaults, step, when, secret, artifact, output      object
	container, ready, readyHTTP, workspace, retry, resources, station, split                             object
	input                                                                                                object
	cache, cacheKey, cacheVersion, reports, reportsTests, reportsCoverage, reportsFailUnder, reportsHTML object
	kinds                                                                                                []object // the objects of the kinds of step other than a script, and the objects their keys hold
}

func (g grammar) objects() []object {
	return append([]object{g.top, g.on, g.push, g.pullRequest, g.checkout, g.supersede, g.defaults, g.step, g.when, g.secret, g.artifact, g.output,
		g.container, g.ready, g.readyHTTP, g.workspace, g.retry, g.resources, g.station, g.split, g.input,
		g.cache, g.cacheKey, g.cacheVersion, g.reports, g.reportsTests, g.reportsCoverage, g.reportsFailUnder, g.reportsHTML}, g.kinds...)
}

// running lists the mappings a file the platform accepts can hold.
func (g grammar) running() []object {
	var out []object
	for _, o := range g.objects() {
		if !o.ahead {
			out = append(out, o)
		}
	}
	return out
}

// theGrammar builds the grammar once.
var theGrammar = sync.OnceValue(func() grammar { return buildGrammar() })

func buildGrammar() grammar {
	return grammar{
		top: topObject(), on: onObject(), push: pushObject(), pullRequest: pullRequestObject(), checkout: checkoutObject(), supersede: supersedeObject(),
		defaults: defaultsObject(), step: stepObject(), when: whenObject(), secret: secretObject(), artifact: artifactObject(), output: outputObject(),
		container: containerObject(), ready: readyObject(), readyHTTP: readyHTTPObject(), workspace: ahead(workspaceObject()),
		retry: retryObject(), resources: resourcesObject(), station: stationObject(), split: splitObject(), input: inputObject(),
		cache: ahead(cacheObject()), cacheKey: ahead(cacheKeyObject()), cacheVersion: ahead(cacheVersionObject()), reports: reportsObject(),
		reportsTests: reportsTestsObject(), reportsCoverage: ahead(reportsCoverageObject()), reportsFailUnder: ahead(reportsFailUnderObject()),
		reportsHTML: ahead(reportsHTMLObject()), kinds: aheadKinds(attachChecks(kindObjects())),
	}
}

func ahead(o object) object {
	o.ahead = true
	return o
}

// aheadKinds marks the tables of the kinds of step and of what their keys hold, and gives each kind its refusal.
func aheadKinds(objs []object) []object {
	refusals := map[string]string{
		"step_approval": "approval steps are not supported yet",
		"step_image":    "image build steps are not supported yet",
		"step_deploy":   "delivery steps are not supported yet",
		"step_verify":   "verification steps are not supported yet",
		"step_rollback": "rollback steps are not supported yet",
	}
	for i := range objs {
		objs[i].ahead, objs[i].later = true, refusals[objs[i].id]
	}
	return objs
}

// held makes a key that is read and checked and then refused with the sentence.
func held(sentence string, k keySpec) keySpec {
	k.later, k.checked = sentence, true
	return k
}

// later makes the entries of keys that are recognized and refused with one sentence.
func later(sentence string, names ...string) []keySpec {
	out := make([]keySpec, len(names))
	for i, n := range names {
		out[i] = keySpec{name: n, later: sentence}
	}
	return out
}

// object joins supported keys and refused keys.
func withLater(supported []keySpec, refused ...[]keySpec) []keySpec {
	for _, r := range refused {
		supported = append(supported, r...)
	}
	return supported
}

func topObject() object {
	return object{id: "pipeline", title: "the top level of the file", keys: withLater([]keySpec{
		{name: "pipeline", doc: "The pipeline's name: lower-case letters, digits and hyphens. A file in .launchway/pipelines/ takes its file name, and the default file is named default.",
			shape: func(Limits) map[string]any { return stringShape(pipelineNamePattern, 63) }, example: "build"},
		{name: "on", doc: "What starts a Flight. Absent means manual start only.",
			shape: ref("on"), example: "{ push: { branches: [main] } }"},
		{name: "checkout", doc: "false, or the options of the clone step. The clone is shallow unless depth says otherwise.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{map[string]any{"const": false}, ref("checkout")(l)}}
			}, example: "{ depth: 1 }"},
		{name: "defaults", doc: "What every step takes unless it sets its own: image, env, timeout and retry.",
			shape: ref("defaults"), example: "{ timeout: 30m }"},
		{name: "steps", doc: "The steps: a list that runs top to bottom, each step waiting for the one above, with { parallel: [ ... ] } to run steps together and needs: to wait only for named steps above; or a mapping of step names to steps, where steps without needs start together. At least one.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{
					map[string]any{"type": "object", "minProperties": 1, "maxProperties": l.Steps,
						"propertyNames": map[string]any{"pattern": stepNamePattern}, "additionalProperties": stepShape(l)},
					ref("step_list")(l)}}
			}, example: "[{ name: build, image: \"registry.example/tool:1\", run: make }]"},
		{name: "supersede", doc: "true: the Flight of a newer push to a branch cancels the Flights that older pushes to the branch started and that have not ended. The default branch is left alone unless { default_branch: true } says so too, and tags always are. Without it no push cancels anything. A newer change to a pull request replaces the one before unless false is written.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{map[string]any{"type": "boolean"}, ref("supersede")(l)}}
			}, example: "true"},
		held("choosing what travels between steps is not supported yet",
			keySpec{name: "workspace", doc: "What travels between steps: exclude lists paths left out of the workspace that is carried from step to step.",
				shape: ref("workspace"), example: "{ exclude: [node_modules] }"}),
		{name: "inputs", doc: "The typed values a run is started with, by name. A step reads each as LAUNCHWAY_INPUT_<NAME>. A value comes from the start, else from the variable from: names, else from default.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "object", "maxProperties": MaxInputs,
					"propertyNames": map[string]any{"pattern": runInputNamePattern}, "additionalProperties": ref("input")(l)}
			}, example: "{ region: { type: string, from: region, default: eu } }"},
		{name: "containers", doc: "Containers named once: images steps run in, which they pick with container: name, and with service: true those that run beside the steps, such as a database for the tests.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "object", "maxProperties": l.Containers,
					"propertyNames":        map[string]any{"pattern": containerNamePattern},
					"additionalProperties": ref("container")(l)}
			}, example: "{ db: { image: \"registry.example/postgres:17\", service: true } }"},
		{name: "sandbox", doc: "strict: no step of the file is root in its container, so none installs packages. Absent: a step may, where its Station and pool allow it.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{"strict"}} }, example: "strict"},
		{name: "station", doc: "Which Stations run the steps: a pool, labels a Station must all have, or both. A step's own station replaces it. Absent: the pipeline's own pool.",
			shape: ref("station"), example: "{ labels: [arm64] }"},
	},
		later("shared libraries are not supported yet; write the steps in this file", "libraries"),
		later("a limit for the whole Flight is not supported yet; set timeout on each step", "timeout"),
		later("lanes are not supported yet", "lane"),
		later("using a pipeline template is not supported yet; write the steps in this file", "uses"),
		later("using a pipeline template is not supported yet", "with"),
		later("changing the steps of a template, with change: and add:, is not supported yet", "change", "add"),
	)}
}

func onObject() object {
	return object{id: "on", title: "on", keys: withLater([]keySpec{
		{name: "push", doc: "Start a Flight when a branch or tag is pushed. Written push: {} it starts for every branch and no tag; branches and tags narrow it.",
			shape: ref("push"), example: "{ branches: [main] }"},
		{name: "pull_request", doc: "Start a Flight for a pull request. Its steps run on the change merged with the target branch, by the pipeline file the target branch has, with no secret. Written pull_request: {} it matches every pull request.",
			shape: ref("pull_request"), example: "{}"},
	}, later("schedules are not supported yet", "schedule"), later("named webhooks are not supported yet", "webhook"))}
}

func pushObject() object {
	return object{id: "push", title: "on.push", keys: []keySpec{
		{name: "branches", doc: "Patterns of the branches that start a Flight: * stays within one part of the name, ** goes across slashes.", shape: patternList(), example: "[main, \"release/**\"]"},
		{name: "tags", doc: "Patterns of the tags that start a Flight.", shape: patternList(), example: "[\"v*\"]"},
		{name: "paths", doc: "Start only if a changed file matches. Not with paths_ignore.", shape: patternList(), example: "[\"src/**\"]"},
		{name: "paths_ignore", doc: "Do not start if every changed file matches. Not with paths.", shape: patternList(), example: "[\"docs/**\"]"},
	}}
}

func pullRequestObject() object {
	return object{id: "pull_request", title: "on.pull_request", keys: []keySpec{
		{name: "into", doc: "Patterns of the branches a pull request must target.", shape: patternList(), example: "[main]"},
		{name: "paths", doc: "Start only if a changed file matches. Not with paths_ignore.", shape: patternList(), example: "[\"src/**\"]"},
		{name: "paths_ignore", doc: "Do not start if every changed file matches. Not with paths.", shape: patternList(), example: "[\"docs/**\"]"},
	}}
}

func inputObject() object {
	scalar := func(Limits) map[string]any { return map[string]any{"type": []any{"string", "number", "boolean"}} }
	return object{id: "input", title: "an input", keys: []keySpec{
		{name: "type", doc: "string (default, or choice when options are given), number, boolean or choice.",
			shape: func(Limits) map[string]any {
				return map[string]any{"enum": []any{"string", "number", "boolean", "choice"}}
			}, example: "number"},
		{name: "description", doc: "What the value is for.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string"} }, example: "where to build"},
		{name: "default", doc: "The value when the start gives none and no variable does.", shape: scalar, example: "eu"},
		{name: "required", doc: "true: a run with no value for it fails.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "boolean"} }, example: "true"},
		{name: "from", doc: "The variable whose value the input takes when the start gives none.",
			shape: func(Limits) map[string]any { return stringShape(variableNamePattern, 64) }, example: "region"},
		{name: "options", doc: "The values a choice may take.",
			shape: func(Limits) map[string]any {
				return map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "items": map[string]any{"type": "string"}}
			}, example: "[dev, prod]"},
	}}
}

func checkoutObject() object {
	return object{id: "checkout", title: "checkout", keys: withLater([]keySpec{
		{name: "depth", doc: "Commits to fetch: 1 by default, 0 for the whole history.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "integer", "minimum": 0} }, example: "1"},
		{name: "sparse", doc: "Paths to check out; the rest of the tree is left out.", shape: patternList(), example: "[\"src/\"]"},
		{name: "submodules", doc: "false (default), true, or recursive.",
			shape: func(Limits) map[string]any {
				return map[string]any{"enum": []any{false, true, "recursive"}}
			}, example: "recursive"},
		{name: "large_files", doc: "true to fetch large files too.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "boolean"} }, example: "true"},
	}, later("cloning a ref other than the Flight's commit is not supported yet; the clone is always the Flight's commit", "ref"))}
}

func defaultsObject() object {
	return object{id: "defaults", title: "defaults", keys: withLater([]keySpec{
		{name: "image", doc: "The image of a step that names none.", shape: imageShape(), example: "registry.example/tool:1"},
		{name: "container", doc: "The container of a step that names neither one nor an image. Not with image.", shape: containerNameShape(), example: "go"},
		{name: "env", doc: "Variables every step gets; a step's own value wins.", shape: envShape(), example: "{ TZ: UTC }"},
		{name: "timeout", doc: "The timeout of a step that sets none.", shape: durationShape(), example: "30m"},
		{name: "retry", doc: "The retry of a step that sets none, written as for a step.", shape: retryShape(), example: "2"},
		held("caches are not supported yet",
			keySpec{name: "cache", doc: "The caches of a step that sets none, written as for a step.", shape: cachesShape(), example: "[{ name: go, paths: [.cache/go], key: { files: [go.sum] } }]"}),
	})}
}

func stepObject() object {
	return object{id: "step", title: "a step", keys: withLater(supportedStepKeys(),
		later("choosing the interpreter of the commands, as interpreter: python3, is not supported yet; the commands run with sh -e, and another language is started from run, for example python3 script.py", "interpreter"),
		later("using a template or a custom step is not supported yet; write run: and image: here", "uses"),
		later("using a template or a custom step is not supported yet", "with"),
		later("repeating a step over lists is not supported yet", "for_each", "include", "exclude", "max_parallel", "fail_fast", "continue_for", "serial"),
		later("changing the steps of a template, with change:, is not supported yet", "change"),
		later("adding steps to a template, with add:, is not supported yet", "add"),
		later("approval steps are not supported yet", "approvers", "message"),
		later("delivery steps are not supported yet", "deployment"),
		later("lookup steps are not supported yet", "reads"),
	)}
}

func supportedStepKeys() []keySpec {
	return append([]keySpec{
		{name: "description", doc: "One line saying what the step is for.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "string", "maxLength": l.DescriptionRunes}
			}, example: "Run the tests"},
		{name: "image", doc: "The image the commands run in: a registry address with a tag or a digest. Defaults to defaults.image.",
			shape: imageShape(), example: "registry.example/tool:1"},
		{name: "container", doc: "The container the commands run in, by its name under the top-level containers: its image, variables and size. Not with image.",
			shape: containerNameShape(), example: "go"},
		{name: "run", doc: "The commands, run with sh -e. Nothing is ever placed into this text.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "minLength": 1} }, example: "make test"},
		{name: "needs", doc: "The step or steps that must finish first.",
			shape: func(Limits) map[string]any {
				item := map[string]any{"type": "string", "pattern": stepNamePattern}
				return map[string]any{"oneOf": []any{item, map[string]any{"type": "array", "items": item, "uniqueItems": true}}}
			}, example: "[]"},
		{name: "when", doc: "When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: \"flight.branch == 'main'\" }.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{map[string]any{"enum": []any{AfterFailed, AfterAlways}}, ref("when")(l)}}
			}, example: "{ if: \"flight.branch == 'main'\" }"},
		kindKey("step"),
		{name: "timeout", doc: "The longest one attempt may run: a duration such as 10m, from 1s to 24h.",
			shape: durationShape(), example: "10m"},
		{name: "env", doc: "Variables of the step. Names starting LAUNCHWAY_ are reserved.", shape: envShape(), example: "{ GOFLAGS: -mod=readonly }"},
		{name: "secrets", doc: "Variable name to a reference (store, key, field) resolved on the Station. Never a value.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "object", "maxProperties": l.Secrets,
					"propertyNames":        map[string]any{"pattern": envNamePattern},
					"additionalProperties": ref("secret")(l)}
			}, example: "{ TOKEN: { store: kube, key: registry-token } }"},
		{name: "artifacts", doc: "Files to keep from the workspace, by name.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "array", "maxItems": l.Artifacts, "items": ref("artifact")(l)}
			}, example: "[{ name: report, paths: [out/] }]"},
		{name: "outputs", doc: "Files and directories handed to the steps that need this one, by name: each finds them at the same path, on whichever Station it runs. A step that did not write one has failed.",
			shape: outputsShape(), example: "{ dist: { type: directory, path: dist } }"},
		{name: "retry", doc: "Extra attempts after a failure, 0 to 10, or { times, wait, backoff, on } to pause between them and say which causes are retried.",
			shape: retryShape(), example: "{ times: 2, wait: 10s, on: [timeout] }"},
		held("caches are not supported yet",
			keySpec{name: "cache", doc: "Directories kept between Flights: restored before the commands and saved after them. At most 10.", shape: cachesShape(),
				example: "[{ name: go, paths: [.cache/go], key: { files: [go.sum] } }]"}),
		{name: "reports", doc: "Files the step writes that the platform reads once it ends, passed or failed: tests, findings, sbom, coverage, html.",
			shape: ref("reports"), example: "{ tests: reports/junit.xml }"},
		{name: "on_failure", doc: "stop (default): a failure that is not retried fails the Flight. continue: the step ends failed (allowed), what needs it runs, and the Flight can still succeed.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{"stop", "continue"}} }, example: "continue"},
		{name: "if_disconnected", doc: "continue (default): the step runs on when its Station cannot reach the server, and its result is taken when it can again. stop: the Station ends the step.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{"stop", "continue"}} }, example: "stop"},
		{name: "resources", doc: "CPU and memory the step is promised (cpu, memory) and the most it may use (cpu_limit, memory_limit).",
			shape: ref("resources"), example: "{ cpu: 500m, memory: 1Gi }"},
		{name: "services", doc: "The services this step starts, by their names under the top-level containers. Absent: every service. []: none.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{map[string]any{"const": "all"},
					map[string]any{"type": "array", "uniqueItems": true, "maxItems": l.Services, "items": stringShape(containerNamePattern, 40)}}}
			}, example: "[db]"},
		{name: "sandbox", doc: "strict: this step is not root in its container, so it cannot install packages. A file can only take this away, never give it.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{"strict"}} }, example: "strict"},
		{name: "station", doc: "Which Stations run this step: a pool, labels a Station must all have, or both. It replaces the file's station; with no pool written it keeps the file's pool, else the pipeline's own.",
			shape: ref("station"), example: "{ pool: build, labels: [arm64] }"},
	}, splitKeys()...)
}

func whenObject() object {
	return object{id: "when", title: "when", keys: withLater([]keySpec{
		{name: "if", doc: "A CEL expression over flight.* that must be true for the step to run.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "minLength": 1} }, example: "\"flight.branch == 'main'\""},
		{name: "after", doc: "failed: the step runs when a step before it failed. always: it runs however those ended, also when the Flight was canceled. Without it, it runs when all of them succeeded.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{AfterFailed, AfterAlways}} }, example: "always"},
	},
		later("testing the branch with a list is not supported yet; write when: { if: \"flight.branch == 'main'\" }", "branch"),
		later("testing the tag with a list is not supported yet; write when: { if: \"flight.tag != ''\" }", "tag"),
		later("testing the event with a list is not supported yet; write when: { if: \"flight.event == 'push'\" }", "event"),
		later("inputs are not supported yet", "input"),
		later("outputs are not supported yet", "output"),
		later("inputs and outputs are not supported yet", "equals"),
		later("how the steps before it ended is written when: failed, when: always, or after in a mapping", "upstream"),
		later("testing the changed files is not supported yet", "changed"),
	)}
}

func secretObject() object {
	text := func(l Limits) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": l.ReferenceBytes}
	}
	return object{id: "secret", title: "a secret reference", keys: []keySpec{
		{name: "store", doc: "The secret store configured on the Station.",
			shape: func(Limits) map[string]any { return stringShape(storeNamePattern, 63) }, example: "kube"},
		{name: "key", doc: "The secret's name in the store.", shape: text, example: "registry-token"},
		{name: "field", doc: "A field of the secret, when it holds several.", shape: text, example: "password"},
	}}
}

func artifactObject() object {
	return object{id: "artifact", title: "an artifact", keys: withLater([]keySpec{
		{name: "name", doc: "The name people fetch the files by. Unique in the step. What a later step needs is written under outputs.",
			shape: func(Limits) map[string]any { return stringShape(artifactNamePattern, 63) }, example: "report"},
		{name: "paths", doc: "Files and directories of the workspace, relative to its root. At least one.", shape: pathList(), example: "[out/]"},
	}, later("choosing when files are kept (on success, on failure or always) is not supported yet", "when"),
		later("choosing how long files are kept is not supported yet", "retain"))}
}

// foreignHint is what to write instead of a key other tools use, or an old spelling of one.
type foreignHint struct {
	names []string
	hint  string
	// suggest is the key to write, when there is one.
	suggest string
}

func topForeign() []foreignHint {
	return []foreignHint{
		{[]string{"jobs", "job", "tasks", "stage_list"}, "the work is written as steps: a list of steps, or a mapping of step names to what each runs", ""},
		{[]string{"name"}, "the pipeline's name is written pipeline:", ""},
		{[]string{"services"}, "a service is written under containers, with service: true", "containers"},
		{[]string{"variables", "env", "environment", "vars"}, "variables for every step go under defaults, as defaults: { env: { TZ: UTC } }", ""},
		{[]string{"runner"}, "the Stations that run a pipeline are chosen with station, for example station: { pool: build }", "station"},
		{[]string{"runs_on", "agent", "tags", "labels", "pool"}, "where the pipeline runs is chosen with station, for example station: { pool: build, labels: [arm64] }", "station"},
		{[]string{"params", "parameters"}, "what a template or a pipeline takes is called inputs, and inputs are not supported yet", "inputs"},
		{[]string{"skip", "extend", "replace", "stages"}, "the steps of a template are changed with change: (leave out, replace or tune a step) and added to with add:; templates are not supported yet", "change"},
		{[]string{"trigger", "triggers", "when", "only", "branches"}, "what starts a Flight is written under on:, for example on: { push: { branches: [main] } }", ""},
		{[]string{"include", "includes", "import", "extends", "anchors", "templates"}, "a file cannot include another or use anchors: repeat the value, or put it under defaults", ""},
		{[]string{"version", "schema", "format"}, "a file has no version: the version of the format is worked out from the keys it uses", ""},
		{[]string{"matrix", "strategy", "parallel"}, "repeating steps over lists is not supported yet", ""},
		{[]string{"concurrency"}, "concurrency groups are not supported yet", ""},
	}
}

func stepForeign() []foreignHint {
	return []foreignHint{
		{[]string{"script", "scripts", "commands", "command", "cmd", "exec", "sh", "bash", "entrypoint"}, "the commands a step runs are written as run:", ""},
		{[]string{"requires", "depends_on", "dependson", "depends", "after", "dependencies"}, "the steps that must finish first are written as needs: [other-step]", ""},
		{[]string{"if", "condition", "only", "rules", "unless", "except"}, "a step runs only when its condition holds: write when: { if: \"<expression>\" }", ""},
		{[]string{"variables", "vars", "envs", "environment"}, "variables of a step are written as env: { NAME: value }", ""},
		{[]string{"secret"}, "secret references are written under secrets:, one entry for each variable", ""},
		{[]string{"docker", "container_image", "base_image", "from"}, "the image a step runs in is written as image:", ""},
		{[]string{"name", "id", "title", "label"}, "a step is named by its key under steps; write a sentence under description:", ""},
		{[]string{"timeout_minutes", "timeout_seconds", "time_limit"}, "write timeout: with a unit, for example timeout: 10m", ""},
		{[]string{"allow_failure", "continue_on_error", "ignore_failure"}, "a step whose failure does not fail the Flight is written as on_failure: continue", ""},
		{[]string{"retries", "attempts", "max_attempts"}, "extra attempts after a failure are written as retry: 2", ""},
		{[]string{"runner"}, "the Stations that run a step are chosen with station, for example station: { pool: build }", "station"},
		{[]string{"runs_on", "tags", "labels", "agent"}, "where a step runs is chosen with station, for example station: { pool: build, labels: [arm64] }", "station"},
		{[]string{"params", "parameters"}, "what a template takes is called inputs, and inputs are not supported yet", "inputs"},
		{[]string{"fetch"}, "the step that makes the files hands them over with outputs: { dist: { type: directory, path: dist } }, and each step that needs it finds them at that path; artifacts: keeps files for people to download", "outputs"},
		{[]string{"skip", "extend", "replace", "stages"}, "the steps of a template are changed with change: and added to with add:; templates are not supported yet", "change"},
		{[]string{"shell", "language"}, "the interpreter of the commands is chosen with interpreter: python3, which is not supported yet; the commands run with sh -e, and another language is started from run, for example python3 script.py", "interpreter"},
		{[]string{"working_directory", "workdir", "working_dir", "cwd"}, "there is no working directory key: start run with cd <directory>", ""},
		{[]string{"artifact", "outputs_files", "upload"}, "files to keep are written under artifacts:", ""},
		{[]string{"matrix", "strategy", "parallel", "parallelism"}, "repeating a step over lists is not supported yet", ""},
		{[]string{"before_script", "after_script", "pre", "post"}, "write every command in run:, and use a separate step for work that must happen after another", ""},
	}
}

func smallForeign(objectID string) []foreignHint {
	switch objectID {
	case "secret":
		return []foreignHint{{[]string{"value", "password", "token", "secret", "data", "content"},
			"a secret is never written in the file: name where the Station finds it, as { store: ..., key: ..., field: ... }", ""}}
	case "pull_request":
		return []foreignHint{{[]string{"branches", "tags"},
			"a pull request has no branch or tag of its own to filter: to match the branch it targets, write into: [main]", "into"}}
	case "push":
		return []foreignHint{{[]string{"into", "branches_ignore", "ignore", "exclude"},
			"to leave branches out, list the ones to start for; to leave files out, write paths_ignore", ""}}
	case "defaults":
		return []foreignHint{{[]string{"run", "script", "steps"}, "defaults holds only image, env and timeout; commands are written on each step", ""}}
	case "checkout":
		return []foreignHint{{[]string{"history", "fetch_depth", "shallow", "clone_depth"},
			"the number of commits fetched is depth: 1 (the default) is shallow and 0 is the whole history", "depth"}}
	}
	return nil
}

// foreign finds what to write here instead of a key other tools use. It is checked before the closest-key
// search, because a word that means something else in another tool is not a typo.
func foreign(objectID, key string) (hint, suggest string, ok bool) {
	k := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	var table []foreignHint
	switch objectID {
	case "pipeline":
		table = topForeign()
	case "step":
		table = stepForeign()
	default:
		table = smallForeign(objectID)
	}
	for _, e := range table {
		if slices.Contains(e.names, k) {
			return e.hint, e.suggest, true
		}
	}
	return "", "", false
}

// closest returns the candidate nearest to word when it is near enough to be a slip of the keys: a different
// case, a hyphen for an underscore, a missing, extra, wrong or swapped letter. It returns "" otherwise. The
// distance allowed is small and fixed, so words and candidates that differ in length by more than that are not
// compared, and a word longer than 64 characters is never a slip of the keys.
func closest(word string, candidates []string) string {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "-", "_")) }
	w := norm(word)
	if len(w) > maxCompared {
		return ""
	}
	limit := min(3, max(1, len(w)/3))
	best, bestDist := "", limit+1
	buf := newEditBuf()
	for _, c := range candidates {
		nc := norm(c)
		d := limit + 1
		switch {
		case len(w) >= 3 && strings.HasPrefix(nc, w):
			d = 1 // the start of a key is a slip of the keys, not a different word
		case len(nc) <= maxCompared && len(nc) <= len(w)+limit && len(w) <= len(nc)+limit:
			d = buf.distance(w, nc)
		}
		if d < bestDist || (d == bestDist && best != "" && c < best) {
			best, bestDist = c, d
		}
	}
	if best == word {
		return ""
	}
	return best
}

// maxCompared is the longest word, in bytes, that editDistance compares.
const maxCompared = 64

// editBuf holds the rows editDistance works in, so that a search over many candidates makes them once.
type editBuf struct {
	ra, rb           []rune
	prev2, prev, cur []int
}

func newEditBuf() *editBuf {
	return &editBuf{ra: make([]rune, maxCompared), rb: make([]rune, maxCompared),
		prev2: make([]int, maxCompared+1), prev: make([]int, maxCompared+1), cur: make([]int, maxCompared+1)}
}

// editDistance is the number of insertions, deletions, substitutions and swaps of neighbouring letters between
// a and b (the optimal string alignment distance). Both are at most maxCompared bytes long.
func (e *editBuf) distance(a, b string) int {
	ra, rb := fillRunes(e.ra, a), fillRunes(e.rb, b)
	prev2, prev, cur := e.prev2, e.prev, e.cur
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}

// fillRunes writes the characters of s into buf, up to its length, and returns those it wrote.
func fillRunes(buf []rune, s string) []rune {
	n := 0
	for _, r := range s {
		if n == len(buf) {
			break
		}
		buf[n] = r
		n++
	}
	return buf[:n]
}

// sortedCopy returns the names sorted, for stable messages.
func sortedCopy(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)
	return out
}
