package definition

import "github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"

// The keys that say how and where a step runs: services, resources, retry, station, and the pipeline's
// supersede and workspace. They follow the production grammar (plan 20, ruling 5): a service is defined once by
// name, and a step names the ones it starts.

const (
	containerNamePattern = `^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`
	poolNamePattern      = `^[a-z0-9][a-z0-9._-]{0,62}$`
	cpuPattern           = `^([0-9]+(\.[0-9]+)?|[0-9]+m)$`
	memoryPattern        = `^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|k|M|G|T)?$`
	httpPathPattern      = `^/[A-Za-z0-9._~:@%/+,=-]*$`
	maxRetries           = 10
	maxLabels            = 16
)

func wholeShape(lo, hi int) map[string]any {
	return map[string]any{"type": "integer", "minimum": lo, "maximum": hi}
}

func retryShape() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"oneOf": []any{wholeShape(0, maxRetries), ref("retry")(l)}}
	}
}

func textList(item map[string]any, maxItems int) map[string]any {
	return map[string]any{"type": "array", "items": item, "maxItems": maxItems, "uniqueItems": true}
}

func containerObject() object {
	return object{id: "container", title: "a container", keys: []keySpec{
		{name: "image", doc: "The image: a registry address with a tag or a digest.", shape: imageShape(), example: "registry.example/postgres:17"},
		{name: "env", doc: "Variables of the service, or of every step that runs in the container; a step's own value wins.", shape: envShape(), example: "{ POSTGRES_PASSWORD: test }"},
		{name: "service", doc: "true: it runs beside the steps, started fresh for each. Without it, steps run in it by naming it.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "boolean"} }, example: "true"},
		{name: "command", doc: "For a service: the command to run instead of the image's own, one value or a list of arguments.",
			shape: func(Limits) map[string]any {
				item := map[string]any{"type": "string", "minLength": 1}
				return map[string]any{"oneOf": []any{item, map[string]any{"type": "array", "items": item, "minItems": 1}}}
			}, example: "[postgres, -c, fsync=off]"},
		{name: "ready", doc: "For a service: when it is ready. The step's commands start only then.", shape: ref("ready"), example: "{ tcp: 5432 }"},
		{name: "cpu", doc: "CPU promised, such as 500m or 2: the service's, or that of a step in it that writes no resources.", shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": cpuPattern} }, example: "500m"},
		{name: "memory", doc: "Memory promised, such as 512Mi or 2Gi, in the same way.", shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": memoryPattern} }, example: "512Mi"},
	}}
}

func readyObject() object {
	return object{id: "ready", title: "a service's ready check", keys: []keySpec{
		{name: "run", doc: "A command run inside the service; ready when it exits 0. Exactly one of run, tcp and http.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "minLength": 1} }, example: "pg_isready"},
		{name: "tcp", doc: "A port on localhost that accepts connections.", shape: func(Limits) map[string]any { return wholeShape(1, 65535) }, example: "5432"},
		{name: "http", doc: "A GET on localhost that answers 2xx: { path, port }.", shape: ref("ready_http"), example: "{ path: /health, port: 8080 }"},
		{name: "every", doc: "How often to check, at least 1s. Default 2s.", shape: durationShape(), example: "2s"},
		{name: "within", doc: "How long to wait, at most 10m. Default 60s.", shape: durationShape(), example: "60s"},
	}}
}

func readyHTTPObject() object {
	return object{id: "ready_http", title: "a service's http check", keys: []keySpec{
		{name: "path", doc: "Starts with /, with no spaces or shell characters. Default /.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": httpPathPattern} }, example: "/health"},
		{name: "port", doc: "The port on localhost.", shape: func(Limits) map[string]any { return wholeShape(1, 65535) }, example: "8080"},
	}}
}

func supersedeObject() object {
	return object{id: "supersede", title: "supersede", keys: []keySpec{
		{name: "default_branch", doc: "true: a newer push replaces older ones on the default branch of the repository too.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "boolean"} }, example: "true"},
	}}
}

func workspaceObject() object {
	return object{id: "workspace", title: "workspace", keys: []keySpec{
		{name: "exclude", doc: "Paths left out of the workspace that is carried from step to step, relative to the repository's root. A step's own files there stay in that step.",
			shape: patternList(), example: "[node_modules]"},
	}}
}

func retryObject() object {
	return object{id: "retry", title: "retry", keys: []keySpec{
		{name: "times", doc: "Extra attempts after a failure, 0 to 10.", shape: func(Limits) map[string]any { return wholeShape(0, maxRetries) }, example: "3"},
		{name: "wait", doc: "The pause before the first retry, 1s to 1h.", shape: durationShape(), example: "20s"},
		{name: "backoff", doc: "What the pause is multiplied by for each retry after the first, 1 to 10. Goes with wait.",
			shape: func(Limits) map[string]any { return wholeShape(1, 10) }, example: "2"},
		{name: "on", doc: "The causes that are retried: exit, timeout, infrastructure. Default: every cause, but not a step whose Station was lost or whose end was not seen: name the cause for that.",
			shape: func(Limits) map[string]any {
				return textList(map[string]any{"enum": []any{"exit", "timeout", "infrastructure"}}, 3)
			}, example: "[timeout]"},
	}}
}

func resourcesObject() object {
	cpu := func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": cpuPattern} }
	mem := func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": memoryPattern} }
	return object{id: "resources", title: "resources", keys: []keySpec{
		{name: "cpu", doc: "CPU promised, such as 500m, 2 or 0.5; at least 1m.", shape: cpu, example: "500m"},
		{name: "cpu_limit", doc: "The most CPU the step may use. Not below cpu. Default: cpu.", shape: cpu, example: "2"},
		{name: "memory", doc: "Memory promised, such as 512Mi, 6Gi or 2G (Ki Mi Gi Ti are powers of 1024, k M G T of 1000).", shape: mem, example: "1Gi"},
		{name: "memory_limit", doc: "The most memory the step may use; above it the step is stopped. Not below memory. Default: memory.", shape: mem, example: "2Gi"},
	}}
}

func stationObject() object {
	return object{id: "station", title: "station", keys: []keySpec{
		{name: "pool", doc: "One pool of Stations of the Organization. It must be the pipeline's own pool, or one that lists the pipeline or its repository among those it serves.", shape: func(Limits) map[string]any { return stringShape(stationrule.PoolPattern, stationrule.MaxPool) }, example: "build"},
		{name: "labels", doc: "Labels a Station must all have. At most 16.",
			shape: func(Limits) map[string]any {
				return textList(stringShape(stationrule.LabelPattern, stationrule.MaxLabel), maxLabels)
			}, example: "[arm64]"},
	}}
}

func cachesShape() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"type": "array", "maxItems": maxCaches, "items": ref("cache")(l)}
	}
}

func cacheObject() object {
	return object{id: "cache", title: "a cache", keys: []keySpec{
		{name: "name", doc: "The cache's name: lower-case letters, digits, dots, hyphens and underscores. Unique in the step.",
			shape: func(Limits) map[string]any { return stringShape(cacheNamePattern, 64) }, example: "go"},
		{name: "paths", doc: "Directories or files to keep, relative to the workspace. At most 20.", shape: pathList(), example: "[.cache/go]"},
		{name: "key", doc: "What the entry's key is made of: files, text, versions.", shape: ref("cache_key"), example: "{ files: [go.sum] }"},
		{name: "fallback", doc: "none (default) or latest: start from the newest entry of the same name when none has the exact key.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{FallbackNone, FallbackLatest}} }, example: "none"},
		{name: "save", doc: "After which outcomes the paths are saved: success (default), always or never.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{SaveSuccess, SaveAlways, SaveNever}} }, example: "success"},
		{name: "sensitive", doc: "true: the cache is never read outside the scope that wrote it.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "boolean"} }, example: "true"},
		{name: "share", doc: "A group name: caches of the Project with the same group and name see each other's entries.",
			shape: func(Limits) map[string]any { return stringShape(cacheNamePattern, 64) }, example: "toolchain"},
		{name: "max_age", doc: "How old an entry may be before it counts as missing: 90m, 36h or 7d; from 1 hour to 365 days.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": `^[0-9]+[mhd]$`} }, example: "7d"},
	}}
}

func cacheKeyObject() object {
	return object{id: "cache_key", title: "a cache key", keys: []keySpec{
		{name: "files", doc: "Files whose paths and contents are hashed, such as a lock file. At most 20 globs.", shape: patternList(), example: "[go.sum]"},
		{name: "text", doc: "Text mixed into the key, so that changing it starts the cache over. At most 256 bytes.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "maxLength": maxCacheText} }, example: "go-1.27"},
		{name: "versions", doc: "Things the key depends on: a command run in the step's image (its output is part of the key) or { file }. At most 10.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "array", "maxItems": maxCacheVersions, "items": map[string]any{"oneOf": []any{
					map[string]any{"type": "string", "minLength": 1, "maxLength": maxVersionRun}, ref("cache_version")(l)}}}
			}, example: "[\"go version\"]"},
	}}
}

func cacheVersionObject() object {
	return object{id: "cache_version", title: "a cache version", keys: []keySpec{
		{name: "run", doc: "A command run in the step's image before the commands; its output is part of the key.",
			shape: func(Limits) map[string]any {
				return map[string]any{"type": "string", "minLength": 1, "maxLength": maxVersionRun}
			}, example: "node --version"},
		{name: "file", doc: "A file whose SHA-256 is part of the key.", shape: patternList(), example: ".nvmrc"},
	}}
}

func pathsOrMapping(id string) func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"oneOf": []any{pathList()(l), ref(id)(l)}}
	}
}

func reportsObject() object {
	return object{id: "reports", title: "reports", keys: []keySpec{
		{name: "tests", doc: "Test results in JUnit XML, go test -json and other formats: files, or { paths, attachments }.",
			shape: pathsOrMapping("reports_tests"), example: "reports/junit.xml"},
		held("reading security findings is not supported yet",
			keySpec{name: "findings", doc: "Security scanner results in SARIF 2.1.0.", shape: pathList(), example: "reports/findings.sarif"}),
		held("reading software bills of materials is not supported yet; keep the file with artifacts",
			keySpec{name: "sbom", doc: "Software bills of materials in CycloneDX JSON, kept as the step's artifacts.", shape: pathList(), example: "reports/sbom.json"}),
		held("reading coverage is not supported yet", keySpec{name: "coverage", doc: "Coverage reports (Cobertura, JaCoCo, LCOV, Go coverprofile): files, or { paths, fail_under }.",
			shape: pathsOrMapping("reports_coverage"), example: "coverage.out"}),
		held("hosting HTML reports is not supported yet; keep the directory with artifacts", keySpec{name: "html", doc: "Directories of HTML reports, hosted sandboxed: { name, path, index } or a list of them. At most 10.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{ref("reports_html")(l), map[string]any{"type": "array", "maxItems": maxHTMLReports, "items": ref("reports_html")(l)}}}
			}, example: "{ path: playwright-report }"}),
	}}
}

func reportsTestsObject() object {
	return object{id: "reports_tests", title: "tests reports", keys: []keySpec{
		{name: "paths", doc: "The test result files.", shape: pathList(), example: "[reports/junit.xml]"},
		held("keeping the files a test report names is not supported yet; keep the directory with artifacts", keySpec{name: "attachments", doc: "A directory below the workspace holding the screenshots, videos and traces the reports name.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "string", "minLength": 1, "maxLength": l.PatternBytes}
			}, example: "reports/media"}),
	}}
}

func reportsCoverageObject() object {
	return object{id: "reports_coverage", title: "coverage reports", keys: []keySpec{
		{name: "paths", doc: "The coverage files.", shape: pathList(), example: "[coverage.out]"},
		{name: "fail_under", doc: "The step fails when coverage is below it: a percentage of lines (80, 72.5 or \"80%\") or { lines, branches, functions }.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{numberOrText(), ref("reports_fail_under")(l)}}
			}, example: "80"},
	}}
}

func reportsFailUnderObject() object {
	pc := func(Limits) map[string]any { return numberOrText() }
	return object{id: "reports_fail_under", title: "fail_under", keys: []keySpec{
		{name: "lines", doc: "The least percentage of lines covered.", shape: pc, example: "80"},
		{name: "branches", doc: "The least percentage of branches covered.", shape: pc, example: "70"},
		{name: "functions", doc: "The least percentage of functions covered.", shape: pc, example: "90"},
	}}
}

func reportsHTMLObject() object {
	return object{id: "reports_html", title: "an HTML report", keys: []keySpec{
		{name: "name", doc: "The report's name; the last part of path by default.", shape: func(Limits) map[string]any { return stringShape(htmlNamePattern, 64) }, example: "playwright"},
		{name: "path", doc: "The directory the tool wrote its report to, below the workspace.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "string", "minLength": 1, "maxLength": l.PatternBytes}
			}, example: "playwright-report"},
		{name: "index", doc: "The page the report opens at, relative to path. Default index.html.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "string", "minLength": 1, "maxLength": l.PatternBytes}
			}, example: "index.html"},
	}}
}

func numberOrText() map[string]any {
	return map[string]any{"oneOf": []any{map[string]any{"type": "number"}, map[string]any{"type": "string"}}}
}
