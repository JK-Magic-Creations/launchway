package check

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"gopkg.in/yaml.v3"
)

// The closed lists of keys a pipeline may hold. A key outside them (when, if, branches, filters and the
// like on a step) is refused, because it could make a gate run less often than every time.
func topKeys() []string {
	return []string{"pipeline", "on", "supersede", "inputs", "containers", "steps"}
}
func stepKeys() []string {
	return []string{"description", "cache", "run", "resources", "timeout", "needs", "container", "image"}
}

// An input of the pipeline only takes a variable of the project (from), with no default and no condition: the one in use names the
// repository address the judge step needs.
func inputKeys() []string { return []string{"type", "from", "description"} }
func cacheKeys() []string {
	return []string{"name", "paths", "key", "fallback", "save"}
}
func cacheKeyKeys() []string { return []string{"files", "text"} }
func resourceKeys() []string { return []string{"cpu", "cpu_limit", "memory", "memory_limit"} }
func containerKeys() []string {
	return []string{"image", "service", "env", "command", "ready", "cpu", "memory"}
}
func readyKeys() []string { return []string{"run", "every", "within"} }

// pinnedByDigest matches an image reference that names its content: a tag alone can move.
var pinnedByDigest = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)

// as returns v as a T, or the zero value of T when it is something else.
func as[T any](v any) T {
	t, ok := v.(T)
	if !ok {
		var zero T
		return zero
	}
	return t
}

func asMap(v any) map[string]any { return as[map[string]any](v) }

func parsePipeline(text string) (map[string]any, error) {
	var doc map[string]any
	if err := yaml.NewDecoder(bytes.NewReader([]byte(text))).Decode(&doc); err != nil {
		return nil, fmt.Errorf("does not parse: %w", err)
	}
	return doc, nil
}

func unknownKeys(where string, m map[string]any, allowed []string) []string {
	var out []string
	for k := range m {
		if !slices.Contains(allowed, k) {
			out = append(out, fmt.Sprintf("%s: the key %q is not in the permitted list (%s)", where, k, strings.Join(allowed, ", ")))
		}
	}
	sort.Strings(out)
	return out
}

// PipelineFindings judges one pipeline file on its own against the closed lists of keys.
func PipelineFindings(text string) []string {
	doc, err := parsePipeline(text)
	if err != nil {
		return []string{report.Text(err)}
	}
	out := unknownKeys("pipeline", doc, topKeys())
	out = append(out, containerFindings(asMap(doc["containers"]))...)
	for name, in := range asMap(doc["inputs"]) {
		out = append(out, unknownKeys("input "+name, asMap(in), inputKeys())...)
	}
	steps := asMap(doc["steps"])
	names := make([]string, 0, len(steps))
	for name := range steps {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		step := asMap(steps[name])
		out = append(out, unknownKeys("step "+name, step, stepKeys())...)
		if c := as[string](step["container"]); c != "" {
			if _, ok := asMap(doc["containers"])[c]; !ok {
				out = append(out, fmt.Sprintf("step %s runs in the container %q, which is not a container of the pipeline", name, c))
			}
		}
		if image := as[string](step["image"]); image != "" && !pinnedByDigest.MatchString(image) {
			out = append(out, fmt.Sprintf("step %s: the image %q is not pinned by digest (@sha256:...)", name, image))
		}
		out = append(out, unknownKeys("step "+name+" resources", asMap(step["resources"]), resourceKeys())...)
		caches := as[[]any](step["cache"])
		for _, c := range caches {
			cache := asMap(c)
			out = append(out, unknownKeys("step "+name+" cache", cache, cacheKeys())...)
			out = append(out, unknownKeys("step "+name+" cache key", asMap(cache["key"]), cacheKeyKeys())...)
		}
	}
	return out
}

// containerFindings judges the containers (the services the tests need): only the permitted keys, and every image pinned by
// digest, the same rule as for the image of the steps.
func containerFindings(containers map[string]any) []string {
	names := make([]string, 0, len(containers))
	for name := range containers {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		c := asMap(containers[name])
		where := "container " + name
		out = append(out, unknownKeys(where, c, containerKeys())...)
		out = append(out, unknownKeys(where+" ready", asMap(c["ready"]), readyKeys())...)
		if image := as[string](c["image"]); !pinnedByDigest.MatchString(image) {
			out = append(out, fmt.Sprintf("%s: the image %q is not pinned by digest (@sha256:...)", where, image))
		}
	}
	return out
}

// leaves flattens a value into "path=value" strings.
func leaves(prefix string, v any) []string {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			return []string{prefix + "={}"}
		}
		var out []string
		for k, child := range x {
			out = append(out, leaves(prefix+"."+k, child)...)
		}
		return out
	case []any:
		var out []string
		for _, child := range x {
			out = append(out, leaves(prefix, child)...)
		}
		return out
	}
	return []string{fmt.Sprintf("%s=%v", prefix, v)}
}

func makeTargetsOf(run string) []string {
	var out []string
	for _, line := range strings.Split(run, "\n") {
		if words := strings.Fields(line); len(words) > 0 && words[0] == "make" {
			out = append(out, words[1:]...)
		}
	}
	return out
}

// comparePipeline refuses a step removed, a step that runs fewer make targets, a step that waits for
// fewer steps, a trigger removed, and any key outside the permitted lists.
func comparePipeline(base, head string) []string {
	b, err := parsePipeline(base)
	if err != nil {
		return []string{"the base file " + report.Text(err)}
	}
	h, err := parsePipeline(head)
	if err != nil {
		return []string{report.Text(err)}
	}
	out := PipelineFindings(head)
	if gone := missing(leaves("on", b["on"]), leaves("on", h["on"])); len(gone) > 0 {
		out = append(out, list("triggers removed:", gone))
	}
	bs, hs := asMap(b["steps"]), asMap(h["steps"])
	names := make([]string, 0, len(bs))
	for name := range bs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hstep, ok := hs[name]
		if !ok {
			out = append(out, "step "+name+" was removed")
			continue
		}
		out = append(out, compareStep(name, asMap(bs[name]), asMap(hstep))...)
	}
	return out
}

func compareStep(name string, b, h map[string]any) []string {
	var out []string
	bRun, hRun := as[string](b["run"]), as[string](h["run"])
	if gone := missing(makeTargetsOf(bRun), makeTargetsOf(hRun)); len(gone) > 0 {
		out = append(out, fmt.Sprintf("step %s no longer runs make %s", name, strings.Join(gone, ", ")))
	}
	bNeeds, hNeeds := stringList(b["needs"]), stringList(h["needs"])
	if gone := missing(bNeeds, hNeeds); len(gone) > 0 {
		out = append(out, fmt.Sprintf("step %s no longer waits for %s", name, strings.Join(gone, ", ")))
	}
	return out
}

func stringList(v any) []string {
	items := as[[]any](v)
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, fmt.Sprint(it))
	}
	return out
}
