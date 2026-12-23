package definition

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
)

var (
	serviceNameRe = regexp.MustCompile(serviceNamePattern)
	cpuRe         = regexp.MustCompile(cpuPattern)
	memoryRe      = regexp.MustCompile(memoryPattern)
	httpPathRe    = regexp.MustCompile(httpPathPattern)
)

const (
	maxCPUMillis   = 1_024_000
	maxMemoryBytes = int64(1) << 44
	maxWorkspaceEx = 50
)

// parseSupersede reads supersede: true or false, or the mapping that is true for more branches.
func (p *parser) parseSupersede(d *Definition, n *yaml.Node) {
	if n.Kind != yaml.MappingNode {
		if v, ok := p.boolean(n, "supersede"); ok {
			d.Supersede = &v
		}
		return
	}
	on := true
	d.Supersede = &on
	p.object(n, "supersede", p.g.supersede, func(name string, _, v *yaml.Node) {
		d.SupersedeDefaultBranch, _ = p.boolean(v, "supersede."+name)
	})
}

// parseWorkspace reads workspace.exclude. A path that leaves out everything is refused: the steps would have
// nothing to work on.
func (p *parser) parseWorkspace(d *Definition, n *yaml.Node) {
	if isNull(n) {
		return
	}
	w := &Workspace{Exclude: []string{}}
	p.object(n, "workspace", p.g.workspace, func(_ string, _, v *yaml.Node) {
		at := "workspace.exclude"
		paths := p.patterns(v, at, true)
		if len(paths) > maxWorkspaceEx {
			p.failLimit(v, at, "workspace_exclude", fmt.Sprintf("workspace.exclude lists %d paths and the most allowed is %d", len(paths), maxWorkspaceEx), "list a parent directory")
			return
		}
		for _, x := range paths {
			if x == "." || x == "*" || x == "**" || x == "./" {
				p.fail(v, at, CodeValue, fmt.Sprintf("the path %q leaves out the whole workspace", x), "list the directories later steps do not read")
				return
			}
		}
		w.Exclude = paths
	})
	d.Workspace = w
}

// parseStation reads a station: a pool, labels, or both.
func (p *parser) parseStation(n *yaml.Node, at string) *Station {
	if isNull(n) {
		p.fail(n, at, CodeRequired, "station is empty", "write station: { pool: build }, or labels a Station must have: station: { labels: [arm64] }")
		return nil
	}
	s := &Station{Labels: []string{}}
	wrote := false
	ok := p.object(n, at, p.g.station, func(name string, _, v *yaml.Node) {
		wrote = true
		switch name {
		case "pool":
			if text, good := p.text(v, at+".pool"); good {
				if !stationrule.Pool(text) {
					p.fail(v, at+".pool", CodeValue, fmt.Sprintf("%q is not a pool name", text), "a pool's name is lower-case letters, digits and hyphens, beginning with a letter, at most 40 characters")
					return
				}
				s.Pool = text
				p.pools = append(p.pools, PoolUse{Path: at + ".pool", Pool: text, Line: v.Line, Column: v.Column})
			}
		case "labels":
			s.Labels = p.labels(v, at+".labels")
		}
	})
	if ok && !wrote {
		p.fail(n, at, CodeRequired, "station names neither a pool nor labels", "write a pool: or labels: [..]")
		return nil
	}
	return s
}

func (p *parser) labels(n *yaml.Node, at string) []string {
	items, _ := p.stringList(n, at)
	if len(items) > maxLabels {
		p.failLimit(n, at, "station_labels", fmt.Sprintf("%s lists %d labels and the most allowed is %d", at, len(items), maxLabels), "")
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		switch {
		case !stationrule.Label(it.value):
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("%q is not a label", it.value), "use lower-case letters, digits, dots, underscores, hyphens and equals signs, at most 63 characters")
		case slices.Contains(out, it.value):
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the label %q is listed twice", it.value), "remove one")
		default:
			out = append(out, it.value)
		}
	}
	slices.Sort(out)
	return out
}

// parseResources reads the CPU and memory of a step.
func (p *parser) parseResources(n *yaml.Node, at string) *Resources {
	if isNull(n) {
		p.fail(n, at, CodeRequired, "resources is empty", "write resources: { cpu: 500m, memory: 1Gi }")
		return nil
	}
	r := &Resources{}
	nodes := map[string]*yaml.Node{}
	if !p.object(n, at, p.g.resources, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		nodes[name] = v
		switch name {
		case "cpu":
			r.CPUMillis, _ = p.cpu(v, kp)
		case "cpu_limit":
			r.CPULimitMillis, _ = p.cpu(v, kp)
		case "memory":
			r.MemoryBytes, _ = p.memory(v, kp)
		case "memory_limit":
			r.MemoryLimitBytes, _ = p.memory(v, kp)
		}
	}) {
		return nil
	}
	p.limitResources(r, nodes, at)
	return r
}

// limitResources holds that no limit is below what is promised, and gives a promise without a limit itself as its limit.
func (p *parser) limitResources(r *Resources, nodes map[string]*yaml.Node, at string) {
	if r.CPULimitMillis != 0 && r.CPUMillis != 0 && r.CPULimitMillis < r.CPUMillis {
		p.fail(nodes["cpu_limit"], at+".cpu_limit", CodeValue, "cpu_limit is below cpu", "a limit is at least what is promised")
	}
	if r.MemoryLimitBytes != 0 && r.MemoryBytes != 0 && r.MemoryLimitBytes < r.MemoryBytes {
		p.fail(nodes["memory_limit"], at+".memory_limit", CodeValue, "memory_limit is below memory", "a limit is at least what is promised")
	}
	if r.CPUMillis != 0 && r.CPULimitMillis == 0 {
		r.CPULimitMillis = r.CPUMillis
	}
	if r.MemoryBytes != 0 && r.MemoryLimitBytes == 0 {
		r.MemoryLimitBytes = r.MemoryBytes
	}
}

// cpu reads a CPU quantity: whole or decimal cores, or millicores with m. It returns millicores.
func (p *parser) cpu(n *yaml.Node, at string) (int, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return 0, false
	}
	if !cpuRe.MatchString(text) {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not a CPU quantity", text), "write cores or millicores: 2, 0.5 or 500m")
		return 0, false
	}
	number, inMillis := strings.CutSuffix(text, "m")
	millis, err := strconv.ParseFloat(number, 64)
	if !inMillis {
		millis *= 1000
	}
	if err != nil || millis < 1 || millis > maxCPUMillis || millis != math.Trunc(millis) {
		p.fail(n, at, CodeValue, fmt.Sprintf("%s is from 1m to %d cores, in whole millicores, not %s", at, maxCPUMillis/1000, text), "")
		return 0, false
	}
	return int(millis), true
}

// memoryUnits are the bytes in one of each unit of a memory quantity.
func memoryUnits() map[string]float64 {
	return map[string]float64{"": 1, "k": 1e3, "M": 1e6, "G": 1e9, "T": 1e12, "Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30, "Ti": 1 << 40}
}

// memory reads a memory quantity and returns bytes.
func (p *parser) memory(n *yaml.Node, at string) (int64, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return 0, false
	}
	m := memoryRe.FindStringSubmatch(text)
	if m == nil {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not a memory quantity", text), "write a number with a unit: 512Mi, 2Gi or 2G")
		return 0, false
	}
	num, err := strconv.ParseFloat(strings.TrimRight(text, "KMGTik"), 64)
	bytes := num * memoryUnits()[m[2]]
	if err != nil || bytes < 1<<20 || bytes > float64(maxMemoryBytes) {
		p.fail(n, at, CodeValue, fmt.Sprintf("%s is from 1Mi to 16Ti, not %s", at, text), "")
		return 0, false
	}
	return int64(bytes), true
}

// parseRetry reads retry: a whole number, or times with a pause and the causes that are retried.
func (p *parser) parseRetry(n *yaml.Node, at string) *Retry {
	if n.Kind == yaml.ScalarNode && !isNull(n) {
		if times, ok := p.whole(n, at, 0, maxRetries); ok {
			return &Retry{Times: times, On: []string{}}
		}
		return nil
	}
	if isNull(n) {
		p.fail(n, at, CodeRequired, "retry is empty", "write retry: 2, or retry: { times: 3, wait: 20s }")
		return nil
	}
	return p.retryMapping(n, at)
}

// retryMapping reads the mapping form of retry.
func (p *parser) retryMapping(n *yaml.Node, at string) *Retry {
	r := &Retry{On: []string{}}
	var hasTimes, hasBackoff bool
	nodes := map[string]*yaml.Node{}
	if !p.object(n, at, p.g.retry, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		nodes[name] = v
		switch name {
		case "times":
			r.Times, hasTimes = p.whole(v, kp, 0, maxRetries)
		case "wait":
			r.WaitSeconds, _ = p.pause(v, kp)
		case "backoff":
			r.Backoff, hasBackoff = p.whole(v, kp, 1, 10)
		case "on":
			r.On = p.causes(v, kp)
		}
	}) {
		return nil
	}
	if nodes["times"] == nil {
		p.fail(n, at+".times", CodeRequired, "retry needs times", "write times: 3, the extra attempts after a failure")
		return nil
	}
	if hasBackoff && r.WaitSeconds == 0 {
		p.fail(nodes["backoff"], at+".backoff", CodeValue, "backoff goes with wait: there is no pause to multiply", "write wait: 20s")
	}
	if r.WaitSeconds > 0 && r.Backoff == 0 {
		r.Backoff = 1
	}
	if !hasTimes {
		return nil
	}
	return r
}

// pause reads a pause between attempts: 1s to 1h.
func (p *parser) pause(n *yaml.Node, at string) (int, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return 0, false
	}
	secs, bad := parseDuration(text)
	switch {
	case bad != "":
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not a duration: %s", text, bad), "write a number with a unit, such as 20s or 1m")
		return 0, false
	case secs < 1 || secs > 3600:
		p.fail(n, at, CodeValue, fmt.Sprintf("%s is from 1s to 1h, not %s", at, text), "")
		return 0, false
	}
	return secs, true
}

func (p *parser) causes(n *yaml.Node, at string) []string {
	items, _ := p.stringList(n, at)
	out := []string{}
	for _, it := range items {
		switch {
		case !slices.Contains([]string{"exit", "timeout", "infrastructure"}, it.value):
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("%q is not a cause", it.value), "the causes are exit, timeout and infrastructure")
		case slices.Contains(out, it.value):
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the cause %q is listed twice", it.value), "remove one")
		default:
			out = append(out, it.value)
		}
	}
	slices.Sort(out)
	return out
}

// parseOnFailure reads on_failure. Stop is the default and is kept as nothing, so that the same meaning is the
// same bytes.
func (p *parser) parseOnFailure(n *yaml.Node, at string) string {
	text, ok := p.text(n, at)
	switch {
	case !ok:
		return ""
	case text == OnFailureContinue:
		return text
	case text == "stop":
		return ""
	}
	p.fail(n, at, CodeValue, fmt.Sprintf("%q is not stop or continue", text), "write on_failure: continue to let the step fail without failing the Flight")
	return ""
}

// parseIfDisconnected reads if_disconnected. Continue is the default and is kept as nothing, as parseOnFailure does.
func (p *parser) parseIfDisconnected(n *yaml.Node, at string) string {
	text, ok := p.text(n, at)
	switch {
	case !ok:
		return ""
	case text == IfDisconnectedStop:
		return text
	case text == "continue":
		return ""
	}
	p.fail(n, at, CodeValue, fmt.Sprintf("%q is not stop or continue", text), "write if_disconnected: stop to have the step ended when its Station cannot reach the server")
	return ""
}

// parseServices reads the services of the file.
func (p *parser) parseServices(d *Definition, n *yaml.Node) {
	if isNull(n) {
		return
	}
	d.Services = map[string]Service{}
	p.object2(n, "services", "services", func(k, v *yaml.Node) {
		at := join("services", k.Value)
		switch {
		case len(d.Services) >= p.limits.Services:
			if len(d.Services) == p.limits.Services {
				p.failLimit(k, "services", "services", fmt.Sprintf("the file defines more than %d services", p.limits.Services), "")
				d.Services[""] = Service{}
			}
			return
		case !serviceNameRe.MatchString(k.Value):
			p.fail(k, at, CodeValue, fmt.Sprintf("%q is not a valid service name", k.Value), "use lower-case letters, digits and hyphens, starting and ending with a letter or digit, at most 40 characters")
			return
		case k.Value == "workspace" || strings.HasPrefix(k.Value, "image-"):
			p.fail(k, at, CodeReserved, fmt.Sprintf("the service name %q is reserved", k.Value), "choose another name")
			return
		}
		if sv, ok := p.parseService(k, v, at); ok {
			d.Services[k.Value] = sv
		}
	})
	delete(d.Services, "")
	if len(d.Services) == 0 {
		d.Services = nil
	}
}

func (p *parser) parseService(k, v *yaml.Node, at string) (Service, bool) {
	sv := Service{Env: map[string]string{}}
	var haveImage bool
	if isNull(v) {
		p.fail(k, at, CodeRequired, "the service has no keys", "write image: registry.example/postgres:17")
		return sv, false
	}
	if !p.object(v, at, p.g.service, func(name string, _, val *yaml.Node) {
		kp := at + "." + name
		switch name {
		case "image":
			if img := p.image(val, kp); img != nil {
				sv.Image, haveImage = *img, true
			}
		case "env":
			sv.Env, _ = p.parseEnv(val, kp)
		case "command":
			sv.Command = p.command(val, kp)
		case "ready":
			sv.Ready = p.parseReady(val, kp)
		case "cpu":
			sv.CPUMillis, _ = p.cpu(val, kp)
		case "memory":
			sv.MemoryBytes, _ = p.memory(val, kp)
		}
	}) {
		return sv, false
	}
	if !haveImage {
		p.fail(k, at+".image", CodeRequired, "the service has no image", "write image: registry.example/postgres:17")
		return sv, false
	}
	return sv, true
}

func (p *parser) command(n *yaml.Node, at string) []string {
	items, _ := p.stringList(n, at)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.value == "" || strings.IndexFunc(it.value, func(r rune) bool { return r < ' ' && r != '\t' }) >= 0 {
			p.fail(it.node, it.path, CodeValue, "a command argument is empty or holds a control character", "")
			continue
		}
		out = append(out, it.value)
	}
	if len(out) == 0 && len(items) == 0 {
		p.fail(n, at, CodeRequired, "command is empty", "remove it to run the image's own command")
	}
	return out
}

func (p *parser) parseReady(n *yaml.Node, at string) *Ready {
	if isNull(n) {
		p.fail(n, at, CodeRequired, "ready is empty", "write ready: { tcp: 5432 }")
		return nil
	}
	r := &Ready{EverySeconds: 2, WithinSeconds: 60}
	var kinds []string // the checks written, valid or not
	var bad bool       // a check or a time was written and refused: that is reported, and nothing more is said
	if !p.object(n, at, p.g.ready, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		var ok bool
		switch name {
		case "run":
			kinds = append(kinds, ReadyRun)
			var text string
			if text, ok = p.text(v, kp); ok && strings.TrimSpace(text) == "" {
				p.fail(v, kp, CodeRequired, "run is empty", "write the command that exits 0 when the service is ready")
				ok = false
			}
			r.Run = text
		case "tcp":
			kinds = append(kinds, ReadyTCP)
			r.Port, ok = p.whole(v, kp, 1, 65535)
		case "http":
			kinds = append(kinds, ReadyHTTP)
			ok = p.parseReadyHTTP(r, v, kp)
		case "every":
			r.EverySeconds, ok = p.between(v, kp, 1, 600)
		case "within":
			r.WithinSeconds, ok = p.between(v, kp, 1, 600)
		}
		bad = bad || !ok
	}) {
		return nil
	}
	if len(kinds) != 1 {
		p.fail(n, at, CodeValue, "ready needs exactly one of run, tcp and http", "write ready: { tcp: 5432 }")
		return nil
	}
	if bad {
		return nil
	}
	r.Kind = kinds[0]
	if r.EverySeconds > r.WithinSeconds {
		p.fail(n, at+".every", CodeValue, "every is longer than within: the service would be checked once at most", "check more often than the time allowed")
	}
	return r
}

func (p *parser) parseReadyHTTP(r *Ready, n *yaml.Node, at string) bool {
	r.Path = "/"
	var havePort bool
	if !p.object(n, at, p.g.readyHTTP, func(name string, _, v *yaml.Node) {
		switch name {
		case "path":
			if text, ok := p.text(v, at+".path"); ok {
				if !httpPathRe.MatchString(text) {
					p.fail(v, at+".path", CodeValue, fmt.Sprintf("%q is not a path to check", text), "start with / and use letters, digits and . _ ~ : @ % / + , = -")
					return
				}
				r.Path = text
			}
		case "port":
			r.Port, havePort = p.whole(v, at+".port", 1, 65535)
		}
	}) {
		return false
	}
	if !havePort {
		p.fail(n, at+".port", CodeRequired, "an http check needs a port", "write http: { path: /health, port: 8080 }")
		return false
	}
	return true
}

// between reads a duration of whole seconds, minutes or hours between lo and hi seconds.
func (p *parser) between(n *yaml.Node, at string, lo, hi int) (int, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return 0, false
	}
	secs, bad := parseDuration(text)
	switch {
	case bad != "":
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not a duration: %s", text, bad), "write a number with a unit, such as 2s or 1m")
		return 0, false
	case secs < lo || secs > hi:
		p.fail(n, at, CodeValue, fmt.Sprintf("%s is from %ds to %ds, not %s", at, lo, hi, text), "")
		return 0, false
	}
	return secs, true
}

// stepServices reads the services a step starts. names are the services the file defines.
func (p *parser) stepServices(r *stepRead, n *yaml.Node, names []string) []string {
	at := r.path + ".services"
	if n.Kind != yaml.SequenceNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be a list of service names, but this is %s", at, describe(n)), "write services: [db], or services: [] for none")
		}
		return nil
	}
	items, _ := p.stringList(n, at)
	out := []string{}
	for _, it := range items {
		switch {
		case !slices.Contains(names, it.value):
			have := "the file defines no services"
			if len(names) > 0 {
				have = "the services are " + strings.Join(names, ", ")
			}
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("%q is not a service of the pipeline: %s", it.value, have), "define it under the top-level services")
		case slices.Contains(out, it.value):
			p.fail(it.node, it.path, CodeValue, fmt.Sprintf("the service %q is listed twice", it.value), "remove one")
		default:
			out = append(out, it.value)
		}
	}
	slices.Sort(out)
	return out
}
