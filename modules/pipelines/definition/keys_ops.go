package definition

// The keys that say how and where a step runs: services, resources, retry, station, and the pipeline's
// supersede and workspace. They follow the production grammar (plan 20, ruling 5): a service is defined once by
// name, and a step names the ones it starts.

const (
	serviceNamePattern = `^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`
	poolNamePattern    = `^[a-z0-9][a-z0-9._-]{0,62}$`
	cpuPattern         = `^([0-9]+(\.[0-9]+)?|[0-9]+m)$`
	memoryPattern      = `^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|k|M|G|T)?$`
	httpPathPattern    = `^/[A-Za-z0-9._~:@%/+,=-]*$`
	maxRetries         = 10
	maxLabels          = 16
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

func serviceObject() object {
	return object{id: "service", title: "a service", keys: []keySpec{
		{name: "image", doc: "The service's image: a registry address with a tag or a digest.", shape: imageShape(), example: "registry.example/postgres:17"},
		{name: "env", doc: "Variables of the service.", shape: envShape(), example: "{ POSTGRES_PASSWORD: test }"},
		{name: "command", doc: "The command to run instead of the image's own, one value or a list of arguments.",
			shape: func(Limits) map[string]any {
				item := map[string]any{"type": "string", "minLength": 1}
				return map[string]any{"oneOf": []any{item, map[string]any{"type": "array", "items": item, "minItems": 1}}}
			}, example: "[postgres, -c, fsync=off]"},
		{name: "ready", doc: "When the service is ready: the first step starts only then.", shape: ref("ready"), example: "{ tcp: 5432 }"},
		{name: "cpu", doc: "CPU the service is promised, such as 500m or 2.", shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": cpuPattern} }, example: "500m"},
		{name: "memory", doc: "Memory the service is promised, such as 512Mi or 2Gi.", shape: func(Limits) map[string]any { return map[string]any{"type": "string", "pattern": memoryPattern} }, example: "512Mi"},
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
		{name: "on", doc: "The causes that are retried: exit, timeout, infrastructure. Default: every cause.",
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
		{name: "pool", doc: "One pool of Stations that serves the Project.", shape: func(Limits) map[string]any { return stringShape(poolNamePattern, 63) }, example: "build"},
		{name: "labels", doc: "Labels a Station must all have. At most 16.",
			shape: func(Limits) map[string]any { return textList(stringShape(poolNamePattern, 63), maxLabels) }, example: "[arm64]"},
	}}
}
