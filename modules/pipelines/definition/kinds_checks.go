package definition

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// kindObjects lists the objects of the kinds and of the mappings their keys hold, so that the schema, the
// reference and the tests cover them like every other mapping.
func kindObjects() []object {
	objs := []object{approvalObject(), approversObject(), rollbackObject(), imageBuildObject(), imageTagObject(), imageCacheObject(),
		imageSecretObject(), imageSignObject(), imageScanObject(), deployObject(), argocdObject(), writeBackObject(), changeObject(), syncObject(),
		syncResourceObject(), rolloutRefObject(), verifyObject(), verifyMetricObject(), failFastObject(), verifyCheckObject(), checkJSONObject(), verifyLogObject()}
	return objs
}

// stepObjectFor is the table of the keys of a step of the kind: the script step's own table for the default.
func (g grammar) stepObjectFor(kind string) (object, bool) {
	if kind == "" || kind == "step" {
		return g.step, true
	}
	for _, o := range g.kinds {
		if o.id == "step_"+kind {
			return o, true
		}
	}
	return object{}, false
}

func (g grammar) find(id string) object {
	for _, o := range g.kinds {
		if o.id == id {
			return o
		}
	}
	return object{}
}

func rEnvironment(name readFn) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		if n.Kind == yaml.ScalarNode {
			return name(p, n, at)
		}
		var out map[string]any
		if !p.object(n, at, object{id: "environment", title: "an environment", keys: []keySpec{{name: "input", doc: "An input of the run that holds the environment's name.", example: "env"}}},
			func(_ string, _, v *yaml.Node) {
				if text, ok := p.text(v, at+".input"); ok {
					if !inputNameRe.MatchString(text) {
						p.fail(v, at+".input", CodeValue, fmt.Sprintf("%q is not an input name", text), "")
						return
					}
					out = map[string]any{"input": text}
				}
			}) || out == nil {
			return nil, false
		}
		return out, true
	}
}

func rAddress(p *parser, n *yaml.Node, at string) (any, bool) {
	if n.Kind == yaml.ScalarNode {
		v, ok := rURL(p, n, at)
		if !ok {
			return nil, false
		}
		return map[string]any{"text": v}, true
	}
	return rValue("output")(p, n, at)
}

func rBaseline(p *parser, n *yaml.Node, at string) (any, bool) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!bool" && n.Value == "false" {
		return 0, true
	}
	if v, ok := p.whole(n, at, 0, 10); ok {
		return v, true
	}
	return nil, false
}

var deploymentFacts = []string{"canary_hash", "stable_hash", "namespace", "rollout", "application", "version", "previous_version", "environment", "service"}

func rParam(p *parser, n *yaml.Node, at string) (any, bool) {
	if n.Kind != yaml.MappingNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be { run: sha }, { input: name }, { output: step.key } or { deployment: fact }, but this is %s", at, describe(n)), "")
		}
		return nil, false
	}
	if len(n.Content) == 2 && n.Content[0].Value == "deployment" {
		text, ok := p.text(n.Content[1], at+".deployment")
		if ok && !slices.Contains(deploymentFacts, text) {
			p.fail(n.Content[1], at+".deployment", CodeValue, fmt.Sprintf("%q is not a fact of a deployment", text), "the facts are "+strings.Join(deploymentFacts, ", "))
			return nil, false
		}
		if !ok {
			return nil, false
		}
		return map[string]any{"deployment": text}, true
	}
	return rValue("output", "run", "input")(p, n, at)
}

func rHeaderValue(p *parser, n *yaml.Node, at string) (any, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return nil, false
	}
	if len(text) > 512 || strings.ContainsAny(text, "\r\n") {
		p.fail(n, at, CodeValue, "a header value is at most 512 characters on one line", "")
		return nil, false
	}
	return text, true
}

func oneOfKeys(p *parser, n *yaml.Node, at string, v map[string]any, names ...string) bool {
	var have []string
	for _, k := range names {
		if _, ok := v[k]; ok {
			have = append(have, k)
		}
	}
	if len(have) != 1 {
		p.fail(n, at, CodeValue, fmt.Sprintf("%s needs exactly one of %s", pathName(at, "this"), strings.Join(names, ", ")), "")
		return false
	}
	return true
}

// attachChecks gives each object its check. It is called by the grammar builder once.
func attachChecks(objs []object) []object {
	for i := range objs {
		switch objs[i].id {
		case "step_image":
			objs[i].check = checkImage
		case "step_deploy":
			objs[i].check = checkDeploy
		case "step_verify":
			objs[i].check = checkVerify
		case "approvers":
			objs[i].check = checkApprovers
		case "change":
			objs[i].check = checkChange
		case "sync_resource":
			objs[i].check = checkSyncResource
		case "rollout_ref":
			objs[i].check = checkRolloutRef
		case "verify_metric":
			objs[i].check = checkMetric
		case "verify_log":
			objs[i].check = checkLog
		case "verify_check":
			objs[i].check = checkVerifyCheck
		case "image_scan":
			objs[i].check = checkScan
		}
	}
	return objs
}

func checkImage(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	good := true
	if push, wrote := v["push"].(bool); (!wrote || push) && v["tags"] == nil {
		p.fail(n, join(at, "tags"), CodeRequired, "an image step that pushes needs tags", "write tags: [{ repository: team/app, tag: { run: short_sha } }], or push: false")
		good = false
	}
	if secrets, _ := v["secrets"].([]any); len(secrets) > 0 {
		ids := map[string]bool{}
		for _, s := range secrets {
			id, _ := s.(map[string]any)["id"].(string)
			if ids[id] {
				p.fail(n, join(at, "secrets"), CodeDuplicateKey, fmt.Sprintf("the build secret id %q is used twice", id), "give each secret its own id")
				good = false
			}
			ids[id] = true
		}
	}
	return good
}

func checkScan(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	if v["mode"] == "enforce" && v["fail_on"] == nil {
		p.fail(n, join(at, "fail_on"), CodeRequired, "mode: enforce needs fail_on", "write fail_on: high")
		return false
	}
	return true
}

func checkDeploy(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	if v["on_cancel"] == "abort" && v["rollout"] == nil {
		p.fail(n, join(at, "on_cancel"), CodeValue, "on_cancel: abort needs a rollout to abort", "write rollout: { name: ..., namespace: ... }")
		return false
	}
	return true
}

func checkApprovers(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	users, _ := v["users"].([]any)
	groups, _ := v["groups"].([]any)
	count, _ := v["count"].(int)
	if len(users) == 0 && len(groups) == 0 {
		p.fail(n, at, CodeRequired, "approvers names neither users nor groups", "write approvers: { groups: [owners] }")
		return false
	}
	if count > len(users) && len(groups) == 0 {
		p.fail(n, join(at, "count"), CodeValue, fmt.Sprintf("count is %d and only %d users are listed", count, len(users)), "")
		return false
	}
	return true
}

func checkChange(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	_, hasImage := v["image"]
	_, hasTag := v["tag"]
	_, hasDigest := v["digest"]
	_, hasSet := v["set"]
	_, hasValue := v["value"]
	switch {
	case hasImage == hasSet:
		p.fail(n, at, CodeValue, "a change names an image (with tag or digest) or a YAML path to set (with value), not both and not neither", "write { file: a.yaml, image: team/shop, tag: ... } or { file: a.yaml, set: image.tag, value: ... }")
		return false
	case hasImage && !hasTag && !hasDigest:
		p.fail(n, at, CodeRequired, "a change of an image needs a tag, a digest or both", "")
		return false
	case hasSet && !hasValue:
		p.fail(n, at, CodeRequired, "a change of a path needs value", "")
		return false
	case hasImage && hasValue, hasSet && (hasTag || hasDigest), hasSet && v["format"] != nil:
		p.fail(n, at, CodeValue, "tag, digest and format go with image, and value goes with set", "")
		return false
	}
	return true
}

var knownGroups = map[string]string{"Rollout": "argoproj.io", "AnalysisTemplate": "argoproj.io", "Deployment": "apps", "StatefulSet": "apps", "DaemonSet": "apps",
	"ReplicaSet": "apps", "Job": "batch", "CronJob": "batch", "Ingress": "networking.k8s.io", "Service": "", "ConfigMap": "", "ServiceAccount": "", "PersistentVolumeClaim": ""}

func checkSyncResource(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	kind, _ := v["kind"].(string)
	if _, known := knownGroups[kind]; !known && v["group"] == nil {
		p.fail(n, join(at, "group"), CodeRequired, fmt.Sprintf("the kind %s needs its API group", kind), "write group: <the API group>")
		return false
	}
	return true
}

func checkRolloutRef(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	if v["until"] == "paused" && v["pauses"] != nil {
		p.fail(n, join(at, "pauses"), CodeValue, "pauses does not go with until: paused", "")
		return false
	}
	return true
}

func checkMetric(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	good := oneOfKeys(p, n, at, v, "query", "statement", "check")
	if v["stable_query"] != nil && v["query"] == nil {
		p.fail(n, join(at, "stable_query"), CodeValue, "stable_query goes with query", "")
		good = false
	}
	minV, hasMin := v["min"].(float64)
	maxV, hasMax := v["max"].(float64)
	if hasMin && hasMax && minV > maxV {
		p.fail(n, join(at, "min"), CodeValue, "min is above max", "")
		good = false
	}
	return good
}

func checkLog(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	good := oneOfKeys(p, n, at, v, "query", "statement")
	if v["stable_query"] != nil && v["query"] == nil {
		p.fail(n, join(at, "stable_query"), CodeValue, "stable_query goes with query", "")
		good = false
	}
	return good
}

func checkVerifyCheck(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	good := true
	url, _ := v["url"].(string)
	kind, _ := v["kind"].(string)
	switch {
	case kind == "tcp" && (strings.Contains(url, "://") || !strings.Contains(url, ":")):
		p.fail(n, join(at, "url"), CodeValue, "a tcp check's url is host:port", "")
		good = false
	case kind != "tcp" && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://"):
		p.fail(n, join(at, "url"), CodeValue, "an http check's url starts with http:// or https://", "")
		good = false
	case strings.ContainsAny(url, " {}@\t"):
		p.fail(n, join(at, "url"), CodeValue, "a check's url has no user name, no spaces and no placeholders", "")
		good = false
	}
	for _, field := range []string{"headers", "secret_headers"} {
		m, _ := v[field].(map[string]any)
		for name := range m {
			if l := strings.ToLower(name); l == "authorization" || l == "cookie" {
				p.fail(n, join(join(at, field), name), CodeValue, fmt.Sprintf("the header %s is not written here: use secret_headers for a credential", name), "")
				good = false
			}
		}
	}
	timeout := 5
	if t, ok := v["timeout"].(int); ok {
		timeout = t
	}
	if l, ok := v["max_latency"].(int); ok && l > timeout {
		p.fail(n, join(at, "max_latency"), CodeValue, "max_latency is longer than timeout", "")
		good = false
	}
	return good
}

func checkVerify(p *parser, n *yaml.Node, at string, v map[string]any) bool {
	good := true
	_, hasDep := v["deployment"]
	_, hasEnv := v["environment"]
	_, hasSvc := v["service"]
	if hasDep == (hasEnv || hasSvc) || hasEnv != hasSvc {
		p.fail(n, at, CodeValue, "a verify step names its deployment, or an environment with a service", "write deployment: deploy, or environment: prod and service: shop")
		good = false
	}
	metrics, _ := v["metrics"].([]any)
	logs, _ := v["logs"].([]any)
	if len(metrics)+len(logs) == 0 {
		p.fail(n, at, CodeRequired, "a verify step needs metrics or logs to judge", "write metrics: [{ name: errors, source: prometheus, query: ..., max: 0.01 }]")
		good = false
	}
	names := map[string]bool{}
	for _, list := range [][]any{metrics, logs} {
		for _, item := range list {
			name, _ := item.(map[string]any)["name"].(string)
			if names[name] {
				p.fail(n, at, CodeDuplicateKey, fmt.Sprintf("the name %q is used twice among metrics and logs", name), "")
				good = false
			}
			names[name] = true
		}
	}
	duration, interval := 600, 60
	if d, ok := v["duration"].(int); ok {
		duration = d
	}
	if i, ok := v["interval"].(int); ok {
		interval = i
	}
	switch {
	case duration%interval != 0 || duration < interval:
		p.fail(n, join(at, "duration"), CodeValue, "duration is a whole number of intervals", "")
		good = false
	case duration/interval > 120:
		p.fail(n, join(at, "interval"), CodeValue, "at most 120 intervals fit in the window", "")
		good = false
	}
	return good
}

// stepShape is the schema of a step: one of the kinds. The kind key tells them apart.
func stepShape(l Limits) map[string]any {
	alts := []any{ref("step")(l)}
	for _, kind := range kindNames[1:] {
		alts = append(alts, ref("step_"+kind)(l))
	}
	return map[string]any{"oneOf": alts}
}

// checkKinds judges the steps against each other: a step that names a deployment names a deploy step it needs, a
// deploy step has one roll back step, and two deliveries to one place are ordered.
func (p *parser) checkKinds(steps []*stepRead) {
	byName := map[string]*stepRead{}
	for _, s := range steps {
		byName[s.step.Name] = s
	}
	reaches := func(from, to string) bool { return reachable(byName, from, to) }
	rollbacks := map[string]string{}
	for _, s := range steps {
		dep, _ := s.step.Body["deployment"].(string)
		if dep == "" {
			continue
		}
		at := join(s.path, "deployment")
		target := byName[dep]
		switch {
		case target == nil:
			p.fail(s.key, at, CodeNeedsUnknown, fmt.Sprintf("deployment names %q, but no step has that name", dep), "name the deploy step")
		case target.step.Kind != KindDeploy:
			p.fail(s.key, at, CodeValue, fmt.Sprintf("deployment names %q, which is not a deploy step", dep), "name a step with kind: deploy")
		case !reaches(s.step.Name, dep):
			p.fail(s.key, at, CodeValue, fmt.Sprintf("the step needs to come after %q: add it to needs", dep), "write needs: ["+dep+"]")
		case s.step.Kind == KindRollback:
			if other, dup := rollbacks[dep]; dup {
				p.fail(s.key, at, CodeDuplicateKey, fmt.Sprintf("the deploy step %q already has the roll back step %q", dep, other), "a deploy step has at most one roll back step")
			}
			rollbacks[dep] = s.step.Name
			if abort, _ := s.step.Body["abort_first"].(bool); abort && target.step.Body["rollout"] == nil {
				p.fail(s.key, join(s.path, "abort_first"), CodeValue, "abort_first needs a rollout on the deploy step", "")
			}
		}
	}
	p.checkVerifyRollback(steps, rollbacks, byName)
	p.checkDeliveriesAreOrdered(steps, byName)
}

// reachable reports whether from needs to, directly or not.
func reachable(byName map[string]*stepRead, from, to string) bool {
	seen := map[string]bool{}
	stack := []string{from}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		s := byName[cur]
		if s == nil {
			continue
		}
		for _, n := range s.step.Needs {
			if n == to {
				return true
			}
			if !seen[n] {
				seen[n] = true
				stack = append(stack, n)
			}
		}
	}
	return false
}

// checkVerifyRollback: on_fail: rollback leaves the revert to a roll back step that needs the verify step.
func (p *parser) checkVerifyRollback(steps []*stepRead, rollbacks map[string]string, byName map[string]*stepRead) {
	for _, s := range steps {
		if s.step.Kind != KindVerify || s.step.Body["on_fail"] != "rollback" {
			continue
		}
		dep, _ := s.step.Body["deployment"].(string)
		rb := rollbacks[dep]
		if dep == "" || rb == "" || !reachable(byName, rb, s.step.Name) {
			p.fail(s.key, join(s.path, "on_fail"), CodeValue, "on_fail: rollback needs a roll back step of the deployment that needs this step", "add a step with kind: rollback, deployment: <the deploy step> and needs: ["+s.step.Name+"]")
		}
	}
}

// checkDeliveriesAreOrdered: two deploy steps to the same service and environment must be ordered by needs.
func (p *parser) checkDeliveriesAreOrdered(steps []*stepRead, byName map[string]*stepRead) {
	place := func(s *stepRead) string {
		env, _ := json.Marshal(s.step.Body["environment"])
		svc, _ := s.step.Body["service"].(string)
		return string(env) + "/" + svc
	}
	var deploys []*stepRead
	for _, s := range steps {
		if s.step.Kind == KindDeploy {
			deploys = append(deploys, s)
		}
	}
	for i, a := range deploys {
		for _, b := range deploys[i+1:] {
			if place(a) == place(b) && !reachable(byName, a.step.Name, b.step.Name) && !reachable(byName, b.step.Name, a.step.Name) {
				p.fail(b.key, b.path, CodeValue, fmt.Sprintf("the deploy steps %q and %q deliver to the same service and environment and are not ordered", a.step.Name, b.step.Name), "make one need the other")
			}
		}
	}
}

// stepKindIDs are the schema names of the steps that are not scripts.
func stepKindIDs() []string {
	var out []string
	for _, kind := range kindNames[1:] {
		out = append(out, "step_"+kind)
	}
	return out
}
