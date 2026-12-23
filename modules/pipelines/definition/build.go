package definition

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"

	"gopkg.in/yaml.v3"
)

// reservedStepNames are step names the platform writes itself: a file may not use them.
func reservedStepName(name string) bool { return name == "gate" }

// defaultsRead is what defaults gave: values that steps without their own take.
type defaultsRead struct {
	image      *Image
	imageNode  *yaml.Node
	env        map[string]string
	envNodes   map[string]*yaml.Node
	timeout    int // seconds; 0 when not set
	hasTimeout bool
	retry      *Retry
	cache      []Cache
	hasCache   bool
	// container is the one a step runs in that names none and has no image; wroteContainer says that one was written, good or not.
	container      *containerRead
	wroteContainer bool
	containers     containersRead
}

func (p *parser) document(root *yaml.Node) *Definition {
	d := &Definition{
		On:       Triggers{},
		Checkout: Checkout{Enabled: true, Depth: 1, Sparse: []string{}, Submodules: SubmodulesOff},
		Steps:    []Step{},
	}
	nodes := map[string]*yaml.Node{}
	if !p.object(root, "", p.g.top, func(name string, _, v *yaml.Node) { nodes[name] = v }) {
		return nil
	}
	p.name(d, nodes["pipeline"])
	if v, ok := nodes["on"]; ok {
		p.parseOn(d, v)
	}
	if v, ok := nodes["checkout"]; ok {
		p.parseCheckout(d, v)
	}
	var def defaultsRead
	if v, ok := nodes["containers"]; ok {
		def.containers = p.parseContainers(d, v)
	}
	if v, ok := nodes["defaults"]; ok {
		def = p.parseDefaults(v, def.containers)
	}
	if v, ok := nodes["supersede"]; ok {
		p.parseSupersede(d, v)
	}
	if v, ok := nodes["workspace"]; ok {
		p.parseWorkspace(d, v)
	}
	if v, ok := nodes["sandbox"]; ok {
		d.Sandbox, _ = p.oneOf(v, "sandbox", SandboxStrict)
	}
	if v, ok := nodes["station"]; ok {
		d.Station = p.parseStation(v, "station")
	}
	steps, ok := nodes["steps"]
	if !ok {
		p.fail(root, "steps", CodeRequired, "the file has no steps: a pipeline needs at least one", "write steps: { build: { image: registry.example/tool:1, run: make } }")
	} else {
		p.parseSteps(d, steps, def)
	}
	d.Schema = schemaRequired(d)
	if p.internal != nil {
		return nil
	}
	if size := d.size(); size > p.limits.NormalizedBytes {
		p.failLimit(nil, "", "normalized_bytes", fmt.Sprintf("with defaults applied to every step the definition holds about %d bytes of text and the most allowed is %d", size, p.limits.NormalizedBytes),
			"shorten defaults.env, or give steps fewer variables")
	}
	return d
}

// DefaultName is the name of the default pipeline when the file writes none.
const DefaultName = "default"

func (p *parser) name(d *Definition, v *yaml.Node) {
	if v != nil {
		name, ok := p.text(v, "pipeline")
		switch {
		case !ok:
		case name == "":
			p.fail(v, "pipeline", CodeRequired, "the pipeline's name is empty", "write a name such as pipeline: build")
		case !pipelineNameRe.MatchString(name):
			p.fail(v, "pipeline", CodeValue, fmt.Sprintf("%q is not a valid pipeline name", name), "use lower-case letters, digits and hyphens, starting with a letter or digit, at most 63 characters")
		default:
			d.Name = name
		}
		return
	}
	if p.opt.Key == "" {
		d.Name = DefaultName
		return
	}
	if !pipelineNameRe.MatchString(p.opt.Key) {
		p.fail(nil, "pipeline", CodeValue, fmt.Sprintf("the file name %q is not a valid pipeline name", p.opt.Key), "name the file with lower-case letters, digits and hyphens")
		return
	}
	d.Name = p.opt.Key
}

// pattern checks one pattern of a list of branches, tags or paths. workspace is true for paths inside the
// workspace, which may not leave it.
func (p *parser) pattern(it listItem, workspace bool) bool {
	switch {
	case it.value == "":
		p.fail(it.node, it.path, CodeValue, "a pattern is empty", "remove it, or write the pattern")
	case len(it.value) > p.limits.PatternBytes:
		p.failLimit(it.node, it.path, "pattern_bytes", fmt.Sprintf("the pattern is %d bytes long and the longest allowed is %d", len(it.value), p.limits.PatternBytes), "")
	case strings.ContainsRune(it.value, 0) || strings.Contains(it.value, "\\"):
		p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the pattern %q has a backslash or a control character", it.value), "write paths with forward slashes")
	case strings.HasPrefix(it.value, "!"):
		p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the pattern %q starts with !, which is reserved for leaving patterns out", it.value),
			"to leave files out of a trigger use paths_ignore")
	default:
		if err := pattern.CheckScope(it.value); err != nil {
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("%q is not a valid pattern: * matches within one path segment, ** across segments, ? one character, [a-z] a range", it.value), "")
			return false
		}
		if workspace {
			if strings.HasPrefix(it.value, "/") || it.value == ".." || strings.HasPrefix(it.value, "../") || strings.Contains(it.value, "/../") || strings.HasSuffix(it.value, "/..") {
				p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the path %q leaves the workspace", it.value), "write paths relative to the repository's root, without .. or a leading /")
				return false
			}
		}
		return true
	}
	return false
}

// patterns reads and checks a list of patterns.
func (p *parser) patterns(n *yaml.Node, at string, workspace bool) []string {
	items, _ := p.stringList(n, at)
	if len(items) > p.limits.Patterns {
		p.failLimit(n, at, "patterns", fmt.Sprintf("%s lists %d patterns and the most allowed is %d", at, len(items), p.limits.Patterns), "use a broader pattern")
		return []string{}
	}
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		if !p.pattern(it, workspace) {
			continue
		}
		if seen[it.value] {
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the pattern %q is listed twice", it.value), "remove one")
			continue
		}
		seen[it.value] = true
		out = append(out, it.value)
	}
	// a list of patterns is a set: its order is not kept, so the same set always reads the same
	slices.Sort(out)
	return out
}

func (p *parser) parseOn(d *Definition, n *yaml.Node) {
	if isNull(n) {
		p.fail(n, "on", CodeValue, "on is empty", "remove it for a pipeline that is only started by hand, or write on: { push: { branches: [main] } }")
		return
	}
	p.object(n, "on", p.g.on, func(name string, k, v *yaml.Node) {
		switch name {
		case "push":
			d.On.Push = p.parsePush(v)
		case "pull_request":
			d.On.PullRequest = p.parsePullRequest(v)
			p.warn(k, "on.pull_request", CodeNotStarted, "pull requests do not start runs yet", "write on: { push: {} } to run at every push to the branch of a pull request")
		}
	})
}

func (p *parser) parsePush(n *yaml.Node) *PushTrigger {
	t := &PushTrigger{Branches: []string{}, Tags: []string{}, Paths: []string{}, PathsIgnore: []string{}}
	if isNull(n) {
		t.AllBranches = true
		return t
	}
	var paths, ignore *yaml.Node
	p.object(n, "on.push", p.g.push, func(name string, k, v *yaml.Node) {
		at := "on.push." + name
		switch name {
		case "branches":
			t.Branches = p.patterns(v, at, false)
		case "tags":
			t.Tags = p.patterns(v, at, false)
		case "paths":
			t.Paths, paths = p.patterns(v, at, true), k
		case "paths_ignore":
			t.PathsIgnore, ignore = p.patterns(v, at, true), k
		}
	})
	t.AllBranches = len(t.Branches) == 0 && len(t.Tags) == 0
	if paths != nil && ignore != nil {
		p.fail(ignore, "on.push.paths_ignore", CodeValue, "paths and paths_ignore cannot be written together", "list what to start for in paths, or what to skip in paths_ignore")
	}
	return t
}

func (p *parser) parsePullRequest(n *yaml.Node) *PullRequestTrigger {
	t := &PullRequestTrigger{Into: []string{}, Paths: []string{}, PathsIgnore: []string{}}
	if isNull(n) {
		return t
	}
	var paths, ignore *yaml.Node
	p.object(n, "on.pull_request", p.g.pullRequest, func(name string, k, v *yaml.Node) {
		at := "on.pull_request." + name
		switch name {
		case "into":
			t.Into = p.patterns(v, at, false)
		case "paths":
			t.Paths, paths = p.patterns(v, at, true), k
		case "paths_ignore":
			t.PathsIgnore, ignore = p.patterns(v, at, true), k
		}
	})
	if paths != nil && ignore != nil {
		p.fail(ignore, "on.pull_request.paths_ignore", CodeValue, "paths and paths_ignore cannot be written together", "list what to start for in paths, or what to skip in paths_ignore")
	}
	return t
}

func (p *parser) parseCheckout(d *Definition, n *yaml.Node) {
	switch {
	case isNull(n):
		p.fail(n, "checkout", CodeValue, "checkout is empty", "write checkout: false to skip the clone, or leave checkout out for a shallow clone of the Flight's commit")
	case n.Kind == yaml.ScalarNode && n.Value == "none":
		p.fail(n, "checkout", CodeValue, `"none" is not a value of checkout`, "write checkout: false to skip the clone")
	case n.Kind == yaml.ScalarNode:
		// false skips the clone; the options mean nothing without the step
		if n.Tag == "!!bool" && n.Value == "false" {
			d.Checkout.Enabled = false
		} else {
			p.fail(n, "checkout", CodeValue, "checkout is false or a mapping of options", "write checkout: false to skip the clone, or leave checkout out for a shallow clone of the Flight's commit")
		}
	default:
		p.object(n, "checkout", p.g.checkout, func(name string, _, v *yaml.Node) { p.checkoutOption(d, name, v) })
	}
}

func (p *parser) checkoutOption(d *Definition, name string, v *yaml.Node) {
	at := "checkout." + name
	switch name {
	case "depth":
		if depth, ok := p.whole(v, at, 0, 1_000_000); ok {
			d.Checkout.Depth = depth
		}
	case "sparse":
		d.Checkout.Sparse = p.patterns(v, at, true)
	case "submodules":
		p.submodules(d, v, at)
	case "large_files":
		if on, ok := p.boolean(v, at); ok {
			d.Checkout.LargeFiles = on
		}
	}
}

func (p *parser) submodules(d *Definition, v *yaml.Node, at string) {
	switch {
	case v.Kind == yaml.ScalarNode && v.Value == "recursive" && v.Tag == "!!str":
		d.Checkout.Submodules = SubmodulesRecursive
	case v.Kind == yaml.ScalarNode && v.Tag == "!!bool" && v.Value == "true":
		d.Checkout.Submodules = SubmodulesOn
	case v.Kind == yaml.ScalarNode && v.Tag == "!!bool" && v.Value == "false":
		d.Checkout.Submodules = SubmodulesOff
	case v.Kind != yaml.AliasNode:
		p.fail(v, at, CodeValue, "submodules is false, true or recursive", "write submodules: recursive to fetch submodules of submodules")
	}
}

func (p *parser) parseDefaults(n *yaml.Node, have containersRead) defaultsRead {
	r := defaultsRead{containers: have, env: map[string]string{}, envNodes: map[string]*yaml.Node{}}
	if isNull(n) {
		return r
	}
	var containerNode *yaml.Node
	p.object(n, "defaults", p.g.defaults, func(name string, _, v *yaml.Node) {
		at := "defaults." + name
		switch name {
		case "image":
			r.image, r.imageNode = p.image(v, at), v
		case "container":
			r.container, containerNode = p.containerOf(v, at, have), v
		case "env":
			r.env, r.envNodes = p.parseEnv(v, at)
		case "timeout":
			if secs, ok := p.duration(v, at); ok {
				r.timeout, r.hasTimeout = secs, true
			}
		case "retry":
			r.retry = p.parseRetry(v, at)
		case "cache":
			r.cache, r.hasCache = p.parseCaches(v, at), true
		}
	})
	r.wroteContainer = containerNode != nil
	p.oneOfImageAndContainer(r.imageNode, containerNode, "defaults.container")
	return r
}

// image reads an image reference.
func (p *parser) image(n *yaml.Node, path string) *Image {
	ref, ok := p.text(n, path)
	if !ok {
		return nil
	}
	img, issue := parseImage(ref, p.limits)
	if issue != nil {
		if issue.limit != "" {
			p.failLimit(n, path, issue.limit, issue.message, issue.suggestion)
		} else {
			p.fail(n, path, CodeImage, issue.message, issue.suggestion)
		}
		return nil
	}
	if img.Tag == "latest" && !img.Pinned {
		p.warn(n, path, CodeFloatingTag, "the tag latest moves: the digest is fixed when a Flight starts, but two Flights may run different code",
			"use a version tag, or pin a digest with @sha256:...")
	}
	return &img
}

// duration reads a timeout such as 90s, 10m or 1h30m.
func (p *parser) duration(n *yaml.Node, path string) (int, bool) {
	text, ok := p.text(n, path)
	if !ok {
		return 0, false
	}
	secs, err := parseDuration(text)
	switch {
	case err != "":
		p.fail(n, path, CodeValue, fmt.Sprintf("%q is not a duration: %s", text, err), "write a number with a unit, such as 90s, 10m or 1h30m")
		return 0, false
	case secs < int(p.limits.MinTimeout.Seconds()) || secs > int(p.limits.MaxTimeout.Seconds()):
		p.fail(n, path, CodeValue, fmt.Sprintf("a timeout is from %s to %s, not %s", shortDuration(p.limits.MinTimeout), shortDuration(p.limits.MaxTimeout), text), "")
		return 0, false
	}
	return secs, true
}

// parseDuration reads hours, minutes and seconds written together: 1h30m, 90s. It returns a problem as text.
func parseDuration(text string) (int, string) {
	if text == "" {
		return 0, "it is empty"
	}
	total, num, seen := 0, 0, false
	digits := false
	last := byte(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c >= '0' && c <= '9':
			num, digits = num*10+int(c-'0'), true
			if num > 10_000_000 {
				return 0, "the number is too large"
			}
		case (c == 'h' || c == 'm' || c == 's') && digits:
			order := map[byte]int{'h': 1, 'm': 2, 's': 3}
			if last != 0 && order[c] <= order[last] {
				return 0, "write the units largest first, once each, for example 1h30m"
			}
			mult := map[byte]int{'h': 3600, 'm': 60, 's': 1}[c]
			total += num * mult
			num, digits, last, seen = 0, false, c, true
		default:
			return 0, "only whole numbers with the units h, m and s are accepted"
		}
	}
	if digits || !seen {
		return 0, "a number needs a unit: h, m or s"
	}
	return total, ""
}

// envName checks the name of a variable.
func (p *parser) envName(k *yaml.Node, path string) bool {
	switch name := k.Value; {
	case !envNameRe.MatchString(name):
		p.fail(k, path, CodeValue, fmt.Sprintf("%q is not a valid variable name", name), "use letters, digits and underscores, not starting with a digit")
	case strings.HasPrefix(strings.ToUpper(name), "LAUNCHWAY_"):
		p.fail(k, path, CodeReserved, "names starting with LAUNCHWAY_ are reserved for the platform", "choose another name")
	default:
		return true
	}
	return false
}

// parseEnv reads a mapping of variables.
func (p *parser) parseEnv(n *yaml.Node, at string) (map[string]string, map[string]*yaml.Node) {
	env, nodes := map[string]string{}, map[string]*yaml.Node{}
	if isNull(n) {
		return env, nodes
	}
	p.object2(n, at, "variables", func(k, v *yaml.Node) {
		kp := join(at, k.Value)
		if !p.envName(k, kp) {
			return
		}
		if v.Kind != yaml.ScalarNode {
			if v.Kind != yaml.AliasNode {
				p.fail(v, kp, CodeType, fmt.Sprintf("%s must be text, but this is %s", kp, describe(v)), "a variable holds one value; write a list as text")
			}
			return
		}
		value := v.Value
		if isNull(v) {
			value = ""
		}
		p.checkText(v, kp, value)
		if kind, _ := findSecret(value); kind == "" && secretName(k.Value) && literalLooksSecret(value) {
			p.warn(v, kp, CodeSecretName, fmt.Sprintf("%s looks like it holds a credential, and a value is written here", k.Value),
				"if it is one, keep it in a secret store and write secrets: { "+k.Value+": { store: ..., key: ... } }")
		}
		env[k.Value], nodes[k.Value] = value, k
	})
	return env, nodes
}

// object2 walks a mapping whose keys are free (names chosen by the author): it reports a repeated key and
// calls fn for each. The key text is checked by the caller.
func (p *parser) object2(n *yaml.Node, path, what string, fn func(k, v *yaml.Node)) {
	if n.Kind != yaml.MappingNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, path, CodeType, fmt.Sprintf("%s must be a mapping of names to %s, but this is %s", path, what, describe(n)), "")
		}
		return
	}
	first := map[string]*yaml.Node{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
			continue
		}
		if prev, dup := first[k.Value]; dup {
			p.fail(k, join(path, k.Value), CodeDuplicateKey, fmt.Sprintf("%q is written twice in %s (the first is on line %d)", k.Value, path, prev.Line), "remove one: the file does not merge them")
			continue
		}
		first[k.Value] = k
		fn(k, atKeyIfEmpty(v, k))
	}
}

// checkText warns about another tool's substitution syntax in a value, which is not filled in. A credential in
// the text is refused earlier, when the whole file is scanned.
func (p *parser) checkText(n *yaml.Node, path, text string) {
	if mark, ok := looksLikeSubstitution(text); ok && !strings.HasSuffix(path, ".run") {
		p.warn(n, path, CodeSubstitution, fmt.Sprintf("%s is written here, but values are never filled in: the text reaches the step as it is", mark),
			"to give a step a value, set a variable under env and read it in run")
	}
}

// offsetPosition is the file position of a byte offset inside a scalar's text.
func (p *parser) offsetPosition(n *yaml.Node, text string, off int) (int, int) {
	before := text[:off]
	line := strings.Count(before, "\n") + 1
	col := runeLen(before[strings.LastIndex(before, "\n")+1:]) + 1
	return p.inScalar(n, line, col)
}

// shortDuration writes a duration without its empty parts: 24h, 1h30m, 45s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
