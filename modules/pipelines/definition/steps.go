package definition

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

// stepRead is a step with the nodes the checks across steps need.
type stepRead struct {
	step Step
	key  *yaml.Node
	path string
	// needs are the needs as written, with where each is.
	needs []listItem
	// hasNeeds says the step wrote needs, if only to say that it waits for nothing. group is the place of the step in a list, from 1, where
	// the steps of a parallel block share one; 0 in a mapping.
	hasNeeds bool
	group    int
}

func stepPath(name string) string { return join("steps", name) }

func (p *parser) parseSteps(d *Definition, n *yaml.Node, def defaultsRead) {
	if isNull(n) || (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && len(n.Content) == 0 {
		p.fail(n, "steps", CodeRequired, "steps is empty: a pipeline needs at least one step", "write steps: [ { name: build, image: registry.example/tool:1, run: make } ]")
		return
	}
	var reads []*stepRead
	if n.Kind == yaml.SequenceNode {
		reads = p.parseStepList(n, def)
	} else {
		p.object2(n, "steps", "steps", func(k, v *yaml.Node) {
			if len(reads) >= p.limits.Steps {
				if len(reads) == p.limits.Steps {
					p.failLimit(k, "steps", "steps", fmt.Sprintf("the file writes more than %d steps", p.limits.Steps), "split the pipeline into several files")
					reads = append(reads, nil)
				}
				return
			}
			if r := p.parseStep(k, v, def); r != nil {
				reads = append(reads, r)
			}
		})
	}
	var ok []*stepRead
	for _, r := range reads {
		if r != nil {
			ok = append(ok, r)
		}
	}
	p.checkNeeds(ok)
	p.checkKinds(ok)
	p.checkOutputs(ok)
	p.checkParts(ok)
	for _, r := range ok {
		d.Steps = append(d.Steps, r.step)
	}
}

// stepFields are what reading the keys of a step found, before defaults are applied.
type stepFields struct {
	imageNode, containerNode, runNode, secretsNode, envNode, servicesNode *yaml.Node
	splitNode, listNode                                                   *yaml.Node
	split                                                                 *Split
	image                                                                 *Image
	runOK                                                                 bool
	timeout                                                               int
	hasTimeout                                                            bool
	env                                                                   map[string]string
	retry                                                                 *Retry
	cache                                                                 []Cache
	hasCache                                                              bool
}

func (p *parser) parseStep(k, v *yaml.Node, def defaultsRead) *stepRead {
	name := k.Value
	at := stepPath(name)
	switch {
	case !stepNameRe.MatchString(name):
		p.fail(k, at, CodeValue, fmt.Sprintf("%q is not a valid step name", name), "use lower-case letters, digits, hyphens and underscores, starting with a letter or digit, at most 63 characters")
	case reservedStepName(name):
		p.fail(k, at, CodeReserved, fmt.Sprintf("the step name %q is reserved: the platform adds that step itself", name), "choose another name")
	}
	r := &stepRead{key: k, path: at, step: Step{Name: name, Needs: []string{}, Env: map[string]string{}, Secrets: map[string]keys.SecretRef{}, Artifacts: []Artifact{}}}
	if isNull(v) {
		p.fail(k, at, CodeRequired, fmt.Sprintf("the step %q has no keys", name), "a step needs run: the commands to run, and an image unless defaults.image is set")
		return nil
	}
	obj, kind, ok := p.stepKind(v, at)
	if !ok {
		return nil
	}
	if kind != "" {
		return p.parseKindStep(r, v, obj, kind)
	}
	f := &stepFields{runOK: true, env: map[string]string{}}
	if !p.object(v, at, obj, func(key string, _, val *yaml.Node) { p.stepField(r, f, key, val) }) || hasMergeKey(v) {
		// a merge key was refused where it stands; what it would have given is not known
		return nil
	}
	p.finishStep(r, f, def)
	return r
}

// kindsNotYet are the kinds of the original product that are recognized and refused.
func kindsNotYet() map[string]string {
	return map[string]string{
		"input":    "steps that ask for typed answers are not supported yet",
		"lookup":   "lookup steps are not supported yet",
		"rollout":  "steps that promote or abort a rollout are not supported yet",
		"ai":       "model steps are not supported yet",
		"release":  "release steps are not supported yet",
		"promote":  "promote steps are not supported yet",
		"analysis": "analysis steps are not supported yet",
	}
}

// stepKind finds the kind of a step and the table of its keys. kind is empty for a step that runs commands.
func (p *parser) stepKind(v *yaml.Node, at string) (obj object, kind string, ok bool) {
	g := p.g
	if v.Kind != yaml.MappingNode {
		return g.step, "", true // p.object reports what is wrong
	}
	for i := 0; i+1 < len(v.Content); i += 2 {
		if v.Content[i].Value != "kind" {
			continue
		}
		kn := v.Content[i+1]
		if kn.Kind != yaml.ScalarNode || isNull(kn) {
			p.fail(atKeyIfEmpty(kn, v.Content[i]), join(at, "kind"), CodeType, "kind is the name of a kind of step", "the kinds are "+strings.Join(kindNames(), ", "))
			return g.step, "", false
		}
		if kn.Value == "step" {
			return g.step, "", true
		}
		if sentence, later := kindsNotYet()[kn.Value]; later {
			p.fail(v.Content[i], join(at, "kind"), CodeNotYet, sentence, "the kinds are "+strings.Join(kindNames(), ", "))
			return g.step, "", false
		}
		o, known := g.stepObjectFor(kn.Value)
		if !known {
			p.fail(kn, join(at, "kind"), CodeValue, fmt.Sprintf("%q is not a kind of step", kn.Value), "the kinds are "+strings.Join(kindNames(), ", "))
			return g.step, "", false
		}
		if o.later != "" {
			// the step is still read, so that its mistakes are reported with the refusal
			p.fail(v.Content[i], join(at, "kind"), CodeNotYet, o.later, "only steps that run commands are run today")
		}
		return o, kn.Value, true
	}
	return g.step, "", true
}

// parseKindStep reads a step that does not run commands: its common keys are read as for any step, and the keys of
// its kind by their readers.
func (p *parser) parseKindStep(r *stepRead, v *yaml.Node, obj object, kind string) *stepRead {
	f := &stepFields{runOK: true, env: map[string]string{}}
	body := map[string]any{}
	good := true
	if !p.object(v, r.path, obj, func(key string, _, val *yaml.Node) {
		good = p.kindField(r, f, obj, body, key, val) && good
	}) || hasMergeKey(v) {
		return nil
	}
	for _, spec := range obj.keys {
		if spec.required && spec.later == "" && !wroteKey(v, spec.name) {
			p.fail(r.key, join(r.path, spec.name), CodeRequired, fmt.Sprintf("the %s step %q needs %s", kind, r.step.Name, spec.name), "write "+spec.name+": "+spec.example)
			good = false
		}
	}
	if good && obj.check != nil {
		good = obj.check(p, v, r.path, body)
	}
	r.step.Kind = kind
	if len(body) > 0 {
		r.step.Body = body
	}
	if f.hasTimeout {
		r.step.TimeoutSeconds = f.timeout
	}
	if f.retry != nil {
		r.step.Retry = f.retry
	}
	if !good {
		return nil
	}
	return r
}

// kindField reads one key of a step that does not run commands: a key every step has as for any step, and a key of
// the kind by its reader into the body. It says whether the value was accepted.
func (p *parser) kindField(r *stepRead, f *stepFields, obj object, body map[string]any, key string, val *yaml.Node) bool {
	spec, _ := obj.find(key)
	if spec.read == nil {
		p.stepField(r, f, key, val)
		return true
	}
	x, ok := spec.read(p, val, join(r.path, key))
	if ok && (spec.def == nil || fmt.Sprint(x) != fmt.Sprint(spec.def)) {
		body[key] = x
	}
	return ok
}

// stepField reads one supported key of a step.
func (p *parser) stepField(r *stepRead, f *stepFields, key string, val *yaml.Node) {
	kp := r.path + "." + key
	switch key {
	case "description":
		p.description(r, val, kp)
	case "image":
		f.imageNode, f.image = val, p.image(val, kp)
	case "run":
		f.runNode = val
		if text, ok := p.text(val, kp); ok {
			r.step.Run = text
			p.checkText(val, kp, text)
			p.inlineLines(r.step.Name, val, kp, text)
		} else {
			f.runOK = false
		}
	case "container":
		f.containerNode = val
	case "needs":
		r.needs, _ = p.stringList(val, kp)
		r.hasNeeds = true
	case "when":
		r.step.When, r.step.After = p.parseWhen(val, kp)
	case "timeout":
		f.timeout, f.hasTimeout = p.duration(val, kp)
	case "env":
		f.envNode = val
		f.env, _ = p.parseEnv(val, kp)
	case "secrets":
		f.secretsNode = val
	case "artifacts":
		r.step.Artifacts = p.parseArtifacts(val, kp)
	case "outputs":
		r.step.Outputs = p.parseOutputs(val, kp)
	default:
		p.operationField(r, f, key, val)
	}
}

// operationField reads one key of a step that says how and where it runs, and what it keeps.
func (p *parser) operationField(r *stepRead, f *stepFields, key string, val *yaml.Node) {
	kp := r.path + "." + key
	switch key {
	case "retry":
		f.retry = p.parseRetry(val, kp)
	case "on_failure":
		r.step.OnFailure = p.parseOnFailure(val, kp)
	case "if_disconnected":
		r.step.IfDisconnected = p.parseIfDisconnected(val, kp)
	case "resources":
		r.step.Resources = p.parseResources(val, kp)
	case "station":
		r.step.Station = p.parseStation(val, kp)
	case "sandbox":
		r.step.Sandbox, _ = p.oneOf(val, kp, SandboxStrict)
	case "cache":
		f.cache, f.hasCache = p.parseCaches(val, kp), true
	case "reports":
		r.step.Reports = p.parseReports(val, kp)
	case "services":
		f.servicesNode = val
	case "split":
		f.splitNode, f.split = val, p.parseSplit(val, kp)
	case "list":
		f.listNode = val
	}
}

// finishStep applies defaults to a step and checks what a step must have.
func (p *parser) finishStep(r *stepRead, f *stepFields, def defaultsRead) {
	k, name, at := r.key, r.step.Name, r.path
	// environment: defaults first, then the container's, and the step's own value wins
	maps.Copy(r.step.Env, def.env)
	p.stepContainer(r, f, def)
	maps.Copy(r.step.Env, f.env)
	switch {
	case f.runNode == nil:
		p.fail(k, at+".run", CodeRequired, fmt.Sprintf("the step %q has no commands to run", name), "write run: with the commands, for example run: make test")
	case f.runOK && strings.TrimSpace(r.step.Run) == "":
		p.fail(f.runNode, at+".run", CodeRequired, "run is empty: a step needs commands to run", "write the commands, or call a script of the repository: run: ./scripts/test.sh")
	}
	switch {
	case f.hasTimeout:
		r.step.TimeoutSeconds = f.timeout
	case def.hasTimeout:
		r.step.TimeoutSeconds = def.timeout
	default:
		r.step.TimeoutSeconds = int(p.limits.DefaultTimeout.Seconds())
	}
	p.envLimits(r, f.envNode, k)
	p.stepSplit(r, f)
	if f.secretsNode != nil {
		r.step.Secrets = p.parseSecrets(f.secretsNode, at+".secrets", r.step.Env)
	}
	switch {
	case f.retry != nil:
		r.step.Retry = f.retry
	case def.retry != nil:
		retry := *def.retry
		r.step.Retry = &retry
	}
	switch {
	case f.hasCache:
		r.step.Cache = f.cache
	case def.hasCache:
		r.step.Cache = slices.Clone(def.cache)
	}
	switch {
	case f.servicesNode != nil:
		r.step.Services = p.stepServices(r, f.servicesNode, def.containers.services)
	default:
		r.step.Services = slices.Clone(def.containers.services)
	}
}

// envLimits checks the number and size of the variables a step ends up with.
func (p *parser) envLimits(r *stepRead, envNode, key *yaml.Node) {
	total := 0
	for name, v := range r.step.Env {
		total += len(name) + len(v)
	}
	where := envNode
	if where == nil {
		where = key
	}
	switch {
	case len(r.step.Env) > p.limits.EnvVars:
		p.failLimit(where, r.path+".env", "env_vars", fmt.Sprintf("the step ends up with %d variables (defaults included) and the most allowed is %d", len(r.step.Env), p.limits.EnvVars), "")
	case total > p.limits.EnvBytes:
		p.failLimit(where, r.path+".env", "env_bytes", fmt.Sprintf("the variables of the step (defaults included) hold %d bytes and the most allowed is %d", total, p.limits.EnvBytes),
			"keep large values in files of the repository")
	}
}

func (p *parser) description(r *stepRead, n *yaml.Node, at string) {
	text, ok := p.text(n, at)
	if !ok {
		return
	}
	text = strings.TrimSpace(text)
	switch {
	case strings.ContainsAny(text, "\r\n"):
		p.fail(n, at, CodeValue, "a description is one line", "put longer notes in a comment")
	case runeLen(text) > p.limits.DescriptionRunes:
		p.failLimit(n, at, "description_runes", fmt.Sprintf("the description is %d characters long and the longest allowed is %d", runeLen(text), p.limits.DescriptionRunes), "")
	default:
		r.step.Description = text
		p.checkText(n, at, text)
	}
}

// parseWhen reads when: the word failed or always, or a mapping with that word under after, a condition under if, or both.
func (p *parser) parseWhen(n *yaml.Node, at string) (cond *Condition, after string) {
	if n.Kind == yaml.ScalarNode && !isNull(n) {
		if n.Value != AfterFailed && n.Value != AfterAlways {
			p.fail(n, at, CodeValue, fmt.Sprintf("when is failed, always or a mapping, not %q", n.Value), `write an expression under if: when: { if: "flight.branch == 'main'" }`)
			return nil, ""
		}
		return nil, n.Value
	}
	if isNull(n) || n.Kind == yaml.MappingNode && len(n.Content) == 0 {
		p.fail(n, at, CodeRequired, "when has no condition", "write when: { if: \"<expression>\" }, or remove when for a step that runs after every success")
		return nil, ""
	}
	p.object(n, at, p.g.when, func(name string, _, v *yaml.Node) {
		if name == "if" {
			cond = p.parseIf(v, at+".if")
			return
		}
		text, ok := p.text(v, at+".after")
		if ok && text != AfterFailed && text != AfterAlways {
			p.fail(v, at+".after", CodeValue, fmt.Sprintf("%q is not a value of after", text), "write failed or always, or leave after out")
			return
		}
		after = text
	})
	return cond, after
}

// parseIf checks the expression of a condition through the kernel's expression package.
func (p *parser) parseIf(n *yaml.Node, at string) *Condition {
	text, ok := p.text(n, at)
	if !ok {
		return nil
	}
	checked, problems, err := checkCondition(text)
	if err != nil {
		p.internal = err
		p.fail(n, at, CodeExpression, "the expression language is not available in this build", "this is a fault in the server, not in the file")
		return nil
	}
	if len(problems) > 0 {
		for _, pr := range problems {
			line, col := n.Line, n.Column
			if pr.Line > 1 || pr.Column > 1 { // a problem about the whole text points at the text
				line, col = p.inScalar(n, pr.Line, pr.Column)
			}
			p.record(Problem{Severity: SeverityError, Code: CodeExpression, File: p.file, Line: line, Column: col, Path: at,
				Message: pr.Message, Suggestion: pr.Suggestion})
		}
		return nil
	}
	return &Condition{If: text, Language: checked.LibraryVersion()}
}

func (p *parser) parseSecrets(n *yaml.Node, at string, env map[string]string) map[string]keys.SecretRef {
	out := map[string]keys.SecretRef{}
	if isNull(n) {
		return out
	}
	count := 0
	p.object2(n, at, "secret references", func(k, v *yaml.Node) {
		kp := join(at, k.Value)
		if count++; count > p.limits.Secrets {
			if count == p.limits.Secrets+1 {
				p.failLimit(k, at, "secrets", fmt.Sprintf("the step names more than %d secrets", p.limits.Secrets), "")
			}
			return
		}
		if !p.envName(k, kp) {
			return
		}
		if _, clash := env[k.Value]; clash {
			p.fail(k, kp, CodeEnvConflict, fmt.Sprintf("%s is set under env and under secrets: a variable comes from one or the other", k.Value), "remove one of them")
			return
		}
		if v.Kind == yaml.ScalarNode {
			p.fail(v, kp, CodeInlineSecret, "a secret is a reference, never a value: this is text where a reference belongs",
				"write "+k.Value+": { store: <store>, key: <name of the secret>, field: <field, if any> }; the Station reads the value from its own store")
			return
		}
		if ref, ok := p.secretRef(k, v, kp); ok {
			out[k.Value] = ref
		}
	})
	return out
}

// secretRef reads the store, key and field of one reference.
func (p *parser) secretRef(k, v *yaml.Node, kp string) (keys.SecretRef, bool) {
	var ref keys.SecretRef
	wrote := map[string]bool{}
	ok := p.object(v, kp, p.g.secret, func(name string, _, val *yaml.Node) {
		wrote[name] = true
		if text, good := p.secretText(val, kp+"."+name); good {
			p.setSecretField(&ref, name, text, val, kp+"."+name)
		}
	})
	if !ok {
		return ref, false
	}
	if !wrote["store"] {
		p.fail(k, kp+".store", CodeRequired, "a secret reference needs a store", "write store: <name of a store on the Station>, for example kube")
	}
	if !wrote["key"] {
		p.fail(k, kp+".key", CodeRequired, "a secret reference needs a key", "write key: <the name of the secret in the store>")
	}
	return ref, ref.Store != "" && ref.Key != ""
}

// secretText reads the text of a part of a reference: not too long, no control character, and not the shape of a
// credential.
func (p *parser) secretText(val *yaml.Node, fp string) (string, bool) {
	text, good := p.text(val, fp)
	if !good {
		return "", false
	}
	if len(text) > p.limits.ReferenceBytes {
		p.failLimit(val, fp, "reference_bytes", fmt.Sprintf("%s is %d bytes long and the longest allowed is %d", fp, len(text), p.limits.ReferenceBytes), "")
		return "", false
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		p.fail(val, fp, CodeValue, fp+" holds a control character", "")
		return "", false
	}
	return text, true
}

func (p *parser) setSecretField(ref *keys.SecretRef, name, text string, val *yaml.Node, fp string) {
	switch name {
	case "store":
		if !storeNameRe.MatchString(text) {
			p.fail(val, fp, CodeValue, fmt.Sprintf("%q is not a store name", text), "name the store the Station has configured, in lower case, for example kube")
			return
		}
		ref.Store = text
	case "key":
		if strings.TrimSpace(text) == "" {
			p.fail(val, fp, CodeRequired, "key is empty", "name the secret in the store")
			return
		}
		for seg := range strings.SplitSeq(text, "/") {
			if seg == "" || seg == "." || seg == ".." {
				p.fail(val, fp, CodeValue, fmt.Sprintf("the key %q has an empty, . or .. segment", text), "write the key as plain segments between slashes, such as apps/payments/token: a Station resolves . and .. to another key")
				return
			}
		}
		ref.Key = text
	case "field":
		if strings.TrimSpace(text) == "" {
			p.fail(val, fp, CodeValue, "field is empty", "remove it, or name the field of the secret")
			return
		}
		ref.Field = text
	}
}

func (p *parser) parseArtifacts(n *yaml.Node, at string) []Artifact {
	out := []Artifact{}
	if isNull(n) {
		return out
	}
	if n.Kind != yaml.SequenceNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be a list of artifacts, but this is %s", at, describe(n)), "write artifacts: [{ name: report, paths: [out/] }]")
		}
		return out
	}
	if len(n.Content) > p.limits.Artifacts {
		p.failLimit(n, at, "artifacts", fmt.Sprintf("the step keeps %d sets of files and the most allowed is %d", len(n.Content), p.limits.Artifacts), "put the files in fewer sets")
		return out
	}
	names := map[string]*yaml.Node{}
	for i, item := range n.Content {
		if a, ok := p.parseArtifact(item, index(at, i), names); ok {
			out = append(out, a)
		}
	}
	// the sets are named and the names are unique, so their order is not kept
	slices.SortFunc(out, func(a, b Artifact) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// parseArtifact reads one set of files. names holds the names of the sets read so far.
func (p *parser) parseArtifact(item *yaml.Node, ip string, names map[string]*yaml.Node) (Artifact, bool) {
	a := Artifact{Paths: []string{}}
	var hasName, hasPaths bool
	wrote := map[string]bool{}
	if !p.object(item, ip, p.g.artifact, func(name string, _, v *yaml.Node) {
		wrote[name] = true
		switch name {
		case "name":
			hasName = p.artifactName(&a, v, ip+".name", names)
		case "paths":
			if emptyList(v) {
				p.fail(v, ip+".paths", CodeRequired, "an artifact needs at least one path", "list the files or directories to keep: paths: [out/]")
				break
			}
			a.Paths = p.patterns(v, ip+".paths", true)
			hasPaths = len(a.Paths) > 0
		}
	}) {
		return a, false
	}
	if !wrote["name"] {
		p.fail(item, ip+".name", CodeRequired, "an artifact needs a name", "write name: report")
	}
	if !wrote["paths"] {
		p.fail(item, ip+".paths", CodeRequired, "an artifact needs paths", "list the files or directories to keep: paths: [out/]")
	}
	return a, hasName && hasPaths
}

func (p *parser) artifactName(a *Artifact, v *yaml.Node, at string, names map[string]*yaml.Node) bool {
	text, ok := p.text(v, at)
	switch {
	case !ok:
		return false
	case !artifactNameRe.MatchString(text):
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a valid artifact name", text), "use lower-case letters, digits, dots, hyphens and underscores, at most 63 characters")
		return false
	case names[text] != nil:
		p.fail(v, at, CodeDuplicateKey, fmt.Sprintf("the artifact %q is written twice in this step (the first is on line %d)", text, names[text].Line), "give each set of files its own name")
		return false
	}
	a.Name = text
	names[text] = v
	return true
}

// hasMergeKey reports whether a mapping has a merge key (<<).
func hasMergeKey(m *yaml.Node) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Tag == "!!merge" {
			return true
		}
	}
	return false
}

// inlineLines warns about commands written inline that are too long to test as code. The commands still run.
func (p *parser) inlineLines(step string, n *yaml.Node, at, text string) {
	lines := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			lines++
		}
	}
	if lines > p.limits.InlineLines {
		p.warn(n, at, CodeInlineLong, fmt.Sprintf("the step %q runs %d lines of commands written inline, and more than %d is too long to test as code", step, lines, p.limits.InlineLines),
			"put the commands in a file of the repository and run it: run: ./scripts/"+step+".sh")
	}
}

// emptyList reports whether a list of texts written here holds nothing: no value, an empty list or an empty text.
func emptyList(n *yaml.Node) bool {
	switch n.Kind {
	case yaml.SequenceNode:
		return len(n.Content) == 0
	case yaml.ScalarNode:
		return isNull(n) || n.Value == ""
	}
	return false
}
