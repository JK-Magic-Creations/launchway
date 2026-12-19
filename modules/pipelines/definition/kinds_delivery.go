package definition

import "regexp"

var (
	versionRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	metricRe   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	httpStatus = regexp.MustCompile(`^([1-5]xx|[1-5][0-9]{2}(-[1-5][0-9]{2})?)$`)
	headerRe   = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	groupRe    = regexp.MustCompile(`^[A-Za-z0-9._-]{0,64}$`)
)

func deployObject() object {
	envName := rText(envNameBody, 63, "an environment name")
	return kindObject("step_deploy", "a deploy step", KindDeploy, []string{"description", "needs", "when", "timeout"}, []keySpec{
		field("environment", "The environment: a name, or { input: name }.", rEnvironment(envName), func(l Limits) map[string]any {
			return map[string]any{"oneOf": []any{stringShape(envNameBody.String(), 63), map[string]any{"type": "object", "additionalProperties": false, "required": []any{"input"},
				"properties": map[string]any{"input": map[string]any{"type": "string"}}}}}
		}, "prod", required()),
		field("service", "What is deployed there. Default: the Project's name.", rText(envNameBody, 63, "a service name"), textShape(63, envNameBody.String()), "shop"),
		field("version", "What the environment's current version shows. Default { run: short_sha }.", rValue("output", "run", "input"), valueShape, "{ output: build.tag }"),
		field("address", "Where this deployment can be seen: an http or https address in place, or { output: step.key }.", rAddress, valueShape, "https://preview.example/shop"),
		field("argocd", "How to launch with Argo CD.", rObject(argocdObject), refShape("argocd"), "{ application: shop, write_back: { repo: gitops, branch: main, changes: [{ file: a.yaml, image: team/shop, tag: { run: short_sha } }] } }", required()),
		field("rollout", "An Argo Rollouts rollout to wait for as well.", rObject(rolloutRefObject), refShape("rollout_ref"), "{ name: shop, namespace: shop }"),
		field("on_cancel", "leave (default), or abort: when the run is cancelled by hand while the deployment is open, abort the rollout. abort needs rollout.",
			rEnum("leave", "abort"), enumShape("leave", "abort"), "abort", defaultsTo("leave")),
	}, later("delivering to a fleet of hosts is not supported yet", "fleet"))
}

func argocdObject() object {
	return object{id: "argocd", title: "argocd", keys: []keySpec{
		field("application", "The Argo CD application.", rText(kubeNameRe, 253, "a Kubernetes name"), textShape(253, kubeNameRe.String()), "shop", required()),
		field("write_back", "The commit to make: { repo, branch, changes }.", rObject(writeBackObject), refShape("write_back"), "{ repo: gitops, branch: main, changes: [{ file: a.yaml, image: team/shop, tag: { run: short_sha } }] }", required()),
		field("sync", "Whether and how to ask Argo CD to sync.", rObject(syncObject), refShape("sync"), "{ request: auto }"),
		field("health", "application (default): the application's sync and health decide. resources: only the resources under sync.resources decide.",
			rEnum("application", "resources"), enumShape("application", "resources"), "resources", defaultsTo("application")),
	}}
}

func writeBackObject() object {
	return object{id: "write_back", title: "write_back", keys: []keySpec{
		field("repo", "A repository the launch Station's configuration names.", rText(repoNameRe, 63, "a repository name"), textShape(63, repoNameRe.String()), "gitops", required()),
		field("branch", "The branch to commit to.", rText(refNameRe, 255, "a branch name"), textShape(255, refNameRe.String()), "main", required()),
		field("changes", "The edits to make: at least 1, at most 50.", rList(rObject(changeObject), 1, 50, false, false), listShape(refShape("change"), 1, 50, false), "[{ file: a.yaml, image: team/shop, tag: { run: short_sha } }]", required()),
	}}
}

func changeObject() object {
	return object{id: "change", title: "a change", keys: []keySpec{
		field("file", "The file, relative to the repository's root.", rWorkPath, textShape(256, ""), "apps/shop/rollout.yaml", required()),
		field("image", "The image whose references change, such as team/shop. With tag or digest.", rText(imageRepoRe, 255, "an image name"), textShape(255, imageRepoRe.String()), "team/shop"),
		field("tag", "The new tag.", rValue("output", "run", "input"), valueShape, "{ run: short_sha }"),
		field("digest", "The new digest, such as { output: image.digest }.", rValue("output", "run", "input"), valueShape, "{ output: image.digest }"),
		field("format", "tag, digest or tag_and_digest. Default: from the values given.", rEnum("tag", "digest", "tag_and_digest"), enumShape("tag", "digest", "tag_and_digest"), "digest"),
		field("set", "The scalar to change, as a YAML path such as image.tag. With value.", rText(yamlPathRe, 200, "a YAML path"), textShape(200, yamlPathRe.String()), "image.tag"),
		field("value", "Its new value.", rValue("output", "run", "input"), valueShape, "{ run: short_sha }"),
	}}
}

func syncObject() object {
	return object{id: "sync", title: "sync", keys: []keySpec{
		field("request", "auto (default: ask only if the application does not sync by itself), always or never.", rEnum("auto", "always", "never"), enumShape("auto", "always", "never"), "always", defaultsTo("auto")),
		field("resources", "Sync, and judge, only these. At most 50.", rList(rObject(syncResourceObject), 1, 50, false, false), listShape(refShape("sync_resource"), 1, 50, false), "[{ kind: Deployment, name: shop, group: apps }]"),
		field("prune", "Prune resources Git no longer has. Default false.", rBool, boolShape, "true", defaultsTo(false)),
		field("windows", "While an Argo CD sync window does not allow the sync: wait (default) or fail.", rEnum("wait", "fail"), enumShape("wait", "fail"), "fail", defaultsTo("wait")),
		field("refresh", "ask (default): ask Argo CD to re-read the repository while waiting. never: wait for Argo CD to look by itself.", rEnum("ask", "never"), enumShape("ask", "never"), "never", defaultsTo("ask")),
		field("leftovers", "With pruning off, what to do about objects an earlier render made: report (default) or warn.", rEnum("report", "warn"), enumShape("report", "warn"), "warn", defaultsTo("report")),
	}}
}

func syncResourceObject() object {
	return object{id: "sync_resource", title: "a sync resource", keys: []keySpec{
		field("kind", "As Kubernetes writes it, such as Rollout or Deployment.", rText(kubeKindRe, 63, "a Kubernetes kind"), textShape(63, kubeKindRe.String()), "Deployment", required()),
		field("name", "The resource's name.", rText(kubeNameRe, 253, "a Kubernetes name"), textShape(253, kubeNameRe.String()), "shop", required()),
		field("namespace", "The resource's namespace.", rText(kubeNameRe, 63, "a namespace"), textShape(63, kubeNameRe.String()), "shop"),
		field("group", "The API group. Required for kinds other than the common ones.", rText(groupDNSRe, 253, "an API group"), textShape(253, groupDNSRe.String()), "apps"),
	}}
}

func rolloutRefObject() object {
	return object{id: "rollout_ref", title: "rollout", keys: []keySpec{
		field("name", "The rollout's name.", rText(kubeNameRe, 253, "a Kubernetes name"), textShape(253, kubeNameRe.String()), "shop", required()),
		field("namespace", "Its namespace.", rText(kubeNameRe, 63, "a namespace"), textShape(63, kubeNameRe.String()), "shop", required()),
		field("until", "healthy (default), or paused: end the step at the rollout's first indefinite pause.", rEnum("healthy", "paused"), enumShape("healthy", "paused"), "paused", defaultsTo("healthy")),
		field("pauses", "What to do at an indefinite pause on the way to healthy: wait (default), promote or fail. Not with until: paused.", rEnum("wait", "promote", "fail"), enumShape("wait", "promote", "fail"), "promote", defaultsTo("wait")),
		field("unverified", "Say that real traffic may reach the new version before a verify step proved it. Default false.", rBool, boolShape, "true", defaultsTo(false)),
	}}
}

var (
	kubeKindRe = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)
	groupDNSRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
)

func verifyObject() object {
	return kindObject("step_verify", "a verify step", KindVerify, []string{"description", "needs", "when", "timeout"}, []keySpec{
		field("deployment", "The deploy step whose deployment to watch. One of deployment, or environment with service.", rText(stepNameRe, 63, "a step name"), textShape(63, stepNamePattern), "deploy"),
		field("environment", "Instead of deployment: the environment to watch, with service.", rText(envNameBody, 63, "an environment name"), textShape(63, envNameBody.String()), "prod"),
		field("service", "The service to watch, with environment.", rText(envNameBody, 63, "a service name"), textShape(63, envNameBody.String()), "shop"),
		field("delay", "Before the first interval, to let the new version warm up: at most 1h. Default 0s.", rSeconds(0, 3600), durationShape(), "1m", defaultsTo(0)),
		field("duration", "The window to watch: a whole number of intervals, at most 6h. Default 10m.", rSeconds(10, 21600), durationShape(), "10m", defaultsTo(600)),
		field("interval", "How often readings are taken and judged, at least 10s. At most 120 intervals fit in the window. Default 1m.", rSeconds(10, 21600), durationShape(), "1m", defaultsTo(60)),
		field("sensitivity", "low, medium (default) or high: how large a deviation must be to fail.", rEnum("low", "medium", "high"), enumShape("low", "medium", "high"), "high", defaultsTo("medium")),
		field("baseline", "How many earlier passed verifications to compare with, 0 to 10, or false for none. Default 3.", rBaseline, func(Limits) map[string]any {
			return map[string]any{"oneOf": []any{wholeShape(0, 10), map[string]any{"const": false}}}
		}, "5", defaultsTo(3)),
		field("on_fail", "fail (default), abort (also abort the rollout at once) or rollback (leave the revert to the roll back step).", rEnum("fail", "abort", "rollback"), enumShape("fail", "abort", "rollback"), "abort", defaultsTo("fail")),
		field("on_inconclusive", "fail (default), pass or pause (wait for a person).", rEnum("fail", "pass", "pause"), enumShape("fail", "pass", "pause"), "pause", defaultsTo("fail")),
		field("params", "Typed values the queries use as {{name}}: { run: sha }, { input: name }, { output: step.key } or { deployment: fact }. At most 30.",
			rMap(paramNameRe, 30, rParam), mapShape(paramNameRe.String(), 30, func(Limits) map[string]any { return map[string]any{"type": []any{"string", "object"}} }), "{ ns: { deployment: namespace } }"),
		field("metrics", "The metrics to read and judge. At most 20. At least one of metrics and logs.", rList(rObject(verifyMetricObject), 1, 20, false, false), listShape(refShape("verify_metric"), 1, 20, false),
			"[{ name: errors, source: prometheus, query: up, max: 1 }]"),
		field("logs", "The log queries to read, cluster and compare. At most 10.", rList(rObject(verifyLogObject), 1, 10, false, false), listShape(refShape("verify_log"), 1, 10, false),
			"[{ name: app, source: loki, query: '{app=\"x\"}' }]"),
		field("decide", "statistics (default): the verdict is made by built-in statistics.", rEnum("statistics"), enumShape("statistics"), "statistics", defaultsTo("statistics")),
	}, later("explaining the verdict with a model is not supported yet", "model"))
}

func verifyMetricObject() object {
	query := rText(nil, 8192, "a query")
	return object{id: "verify_metric", title: "a verify metric", keys: []keySpec{
		field("name", "Lower-case letters, digits, - and _, starting with a letter; unique among metrics and logs.", rText(metricRe, 63, "a metric name"), textShape(63, metricRe.String()), "errors", required()),
		field("source", "A health source of the Station.", rText(metricRe, 63, "a source name"), textShape(63, metricRe.String()), "prometheus", required()),
		field("query", "The query in the source's language, at most 8 KiB. Exactly one of query, statement and check.", query, textShape(8192, ""), "up"),
		field("stable_query", "The same for the stable version, read in the same interval.", query, textShape(8192, ""), "up{stable=\"true\"}"),
		field("statement", "For SQL and HTTP sources: the name of a statement the source's operator wrote.", rText(metricRe, 63, "a statement name"), textShape(63, metricRe.String()), "error-rate"),
		field("index", "For Elasticsearch and OpenSearch: the index to search.", rText(indexRe, 255, "an index"), textShape(255, indexRe.String()), "logs-*"),
		field("check", "Instead of query: a call the Station makes itself to the service.", rObject(verifyCheckObject), refShape("verify_check"), "{ url: \"http://api.shop:8080/health\" }"),
		field("direction", "higher-is-worse (default), lower-is-worse or either.", rEnum("higher-is-worse", "lower-is-worse", "either"), enumShape("higher-is-worse", "lower-is-worse", "either"), "either", defaultsTo("higher-is-worse")),
		field("max", "A fixed upper bound.", rNumber(-1e15, 1e15), numberShape, "0.01"),
		field("min", "A fixed lower bound. Not above max.", rNumber(-1e15, 1e15), numberShape, "0"),
		field("fail_fast", "{ max, min }: a reading beyond these fails the whole verification at once.", rObject(failFastObject), refShape("verify_fail_fast"), "{ max: 0.2 }"),
		field("failures", "Failing intervals in a row that fail the metric, 1 to 120. Default 2.", rWhole(1, 120), wholeShapeFn(1, 120), "3"),
		field("min_intervals", "Intervals with data a metric needs, 1 to 120. Default: half the intervals.", rWhole(1, 120), wholeShapeFn(1, 120), "3"),
		field("min_points", "Readings an interval needs to count as having data, 1 to 500. Default 1.", rWhole(1, 500), wholeShapeFn(1, 500), "2", defaultsTo(1)),
		field("step", "The resolution of the readings, 5s to 1h. Default 30s.", rSeconds(5, 3600), durationShape(), "15s", defaultsTo(30)),
		field("baseline", "false turns the comparison with earlier verifications off for this metric. Default true.", rBool, boolShape, "false", defaultsTo(true)),
	}}
}

func failFastObject() object {
	return object{id: "verify_fail_fast", title: "fail_fast", keys: []keySpec{
		field("max", "A reading above this fails the verification at once.", rNumber(-1e15, 1e15), numberShape, "0.2"),
		field("min", "A reading below this fails the verification at once.", rNumber(-1e15, 1e15), numberShape, "0"),
	}}
}

func verifyCheckObject() object {
	return object{id: "verify_check", title: "a verify check", keys: withLater([]keySpec{
		field("kind", "http (default), or tcp: the call only connects.", rEnum("http", "tcp"), enumShape("http", "tcp"), "tcp", defaultsTo("http")),
		field("url", "http://host:port/path or https://...; for tcp host:port. No user, no password, no placeholders.", rText(nil, 2000, "an address"), textShape(2000, ""), "http://api.shop:8080/health", required()),
		field("method", "GET (default) or HEAD: a health check never changes anything.", rEnum("GET", "HEAD"), enumShape("GET", "HEAD"), "HEAD", defaultsTo("GET")),
		field("status", "The statuses that count as healthy: 200, a class such as 2xx, or a range such as 200-299. Default [2xx].", rList(rText(httpStatus, 7, "a status"), 1, 10, true, true),
			listShape(func(Limits) map[string]any { return stringShape(httpStatus.String(), 7) }, 1, 10, true), "[200, 204]"),
		field("body_contains", "Text the first 64 KiB of the answer must contain.", rText(nil, 1024, "text"), textShape(1024, ""), "ok"),
		field("json", "{ path, equals }: the answer is JSON and the value at the dotted path equals the text.", rObject(checkJSONObject), refShape("verify_check_json"), "{ path: status, equals: ok }"),
		field("headers", "Headers sent as written, at most 10. Authorization and Cookie are refused here.", rMap(headerRe, 10, rHeaderValue), mapShape(headerRe.String(), 10, func(Limits) map[string]any { return map[string]any{"type": "string"} }), "{ Host: api.shop }"),
		field("secret_headers", "Header name to a secret reference; the Station reads the value for each interval and it is never shown.", rMap(headerRe, 10, rSecretRef), mapShape(headerRe.String(), 10, secretRefShape), "{ X-Probe: { store: kube, key: probe } }"),
		field("timeout", "One call, 1s to 30s. Default 5s.", rSeconds(1, 30), durationShape(), "10s", defaultsTo(5)),
		field("max_latency", "The slowest answer that counts as healthy, at least 1s here.", rSeconds(1, 30), durationShape(), "2s"),
		field("every", "The time between calls, at least 1s. Default 5s.", rSeconds(1, 3600), durationShape(), "10s", defaultsTo(5)),
		field("success", "The share of calls in an interval that must be healthy, above 0 and at most 1. Default 1.", rNumber(0.0001, 1), numberShape, "0.95", defaultsTo(1.0)),
		field("server_name", "The name to verify in the TLS certificate, when the address is not that name.", rText(groupDNSRe, 253, "a host name"), textShape(253, groupDNSRe.String()), "api.shop"),
	}, later("skipping the certificate check is not supported: verification of certificates is never turned off", "insecure_tls"))}
}

func checkJSONObject() object {
	return object{id: "verify_check_json", title: "a JSON check", keys: []keySpec{
		field("path", "A dotted path into the JSON answer.", rText(nil, 256, "a path"), textShape(256, ""), "status", required()),
		field("equals", "The text the value there must equal.", rText(nil, 256, "text"), textShape(256, ""), "ok", required()),
	}}
}

func verifyLogObject() object {
	query := rText(nil, 8192, "a query")
	return object{id: "verify_log", title: "a verify log query", keys: []keySpec{
		field("name", "As for a metric.", rText(metricRe, 63, "a name"), textShape(63, metricRe.String()), "app", required()),
		field("source", "A health source, such as Loki, ClickHouse or Elasticsearch.", rText(metricRe, 63, "a source name"), textShape(63, metricRe.String()), "loki", required()),
		field("query", "The query in the source's language. Exactly one of query and statement.", query, textShape(8192, ""), "'{app=\"shop\"}'"),
		field("stable_query", "The same for the stable version.", query, textShape(8192, ""), "'{app=\"shop\",track=\"stable\"}'"),
		field("statement", "The name of a statement the source's operator wrote.", rText(metricRe, 63, "a statement name"), textShape(63, metricRe.String()), "errors"),
		field("index", "For Elasticsearch and OpenSearch: the index to search.", rText(indexRe, 255, "an index"), textShape(255, indexRe.String()), "logs-*"),
		field("errors", "auto (default): clusters whose lines have words such as error, exception or panic are errors; all: the query selects only errors.", rEnum("auto", "all"), enumShape("auto", "all"), "all", defaultsTo("auto")),
		field("max_lines", "Lines read per interval, 1 to 50000. Default 5000.", rWhole(1, 50000), wholeShapeFn(1, 50000), "1000", defaultsTo(5000)),
		field("baseline", "false turns the comparison with earlier verifications off. Default true.", rBool, boolShape, "false", defaultsTo(true)),
	}}
}
