package definition

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Containers are named once at the top of the file and used by name: a step says which one its commands run in, and one with service: true runs
// beside the steps. A step takes the image, the variables and the size of its container when it is read, so what runs it knows no container.

// containerRead is a container steps run in, as the file gives it. image is nil when it was refused, which is said where it stands.
type containerRead struct {
	image     *Image
	env       map[string]string
	resources *Resources
}

// containersRead is what the file names under containers: those steps run in, and the names of the services, sorted. A step that names one
// that was refused is not told that there is none.
type containersRead struct {
	run      map[string]*containerRead
	services []string
}

// parseContainers reads the containers of the file; the services among them go into the definition.
func (p *parser) parseContainers(d *Definition, n *yaml.Node) containersRead {
	out := containersRead{run: map[string]*containerRead{}}
	if isNull(n) {
		return out
	}
	d.Services = map[string]Service{}
	count := 0
	p.object2(n, "containers", "containers", func(k, v *yaml.Node) {
		if count++; count > p.limits.Containers {
			if count == p.limits.Containers+1 {
				p.failLimit(k, "containers", "containers", fmt.Sprintf("the file names more than %d containers", p.limits.Containers), "")
			}
			return
		}
		at := join("containers", k.Value)
		switch {
		case !containerNameRe.MatchString(k.Value):
			p.fail(k, at, CodeValue, fmt.Sprintf("%q is not a valid container name", k.Value), "use lower-case letters, digits and hyphens, starting and ending with a letter or digit, at most 40 characters")
			return
		case k.Value == "workspace" || strings.HasPrefix(k.Value, "image-"):
			p.fail(k, at, CodeReserved, fmt.Sprintf("the container name %q is reserved", k.Value), "choose another name")
			return
		}
		p.parseContainer(d, &out, k, v)
	})
	if len(out.services) > p.limits.Services {
		p.failLimit(n, "containers", "services", fmt.Sprintf("the file names more than %d services", p.limits.Services), "")
	}
	slices.Sort(out.services)
	if len(d.Services) == 0 {
		d.Services = nil
	}
	return out
}

// parseContainer reads one container and puts it with the services or with those steps run in.
func (p *parser) parseContainer(d *Definition, out *containersRead, k, v *yaml.Node) {
	name, at := k.Value, join("containers", k.Value)
	if isNull(v) {
		p.fail(k, at, CodeRequired, "the container has no keys", "write image: registry.example/tool:1")
		out.run[name] = &containerRead{}
		return
	}
	sv, nodes := Service{Env: map[string]string{}}, map[string]*yaml.Node{}
	var image *Image
	isService := false
	whole := p.object(v, at, p.g.container, func(key string, kn, val *yaml.Node) {
		nodes[key] = kn
		kp := at + "." + key
		switch key {
		case "image":
			image = p.image(val, kp)
		case "service":
			isService, _ = p.boolean(val, kp)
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
	})
	if whole && nodes["image"] == nil {
		p.fail(k, at+".image", CodeRequired, "the container has no image", "write image: registry.example/tool:1")
	}
	if isService {
		out.services = append(out.services, name)
		if whole && image != nil {
			sv.Image = *image
			d.Services[name] = sv
		}
		return
	}
	out.run[name] = p.containerForSteps(at, nodes, image, sv)
}

// containerForSteps is a container that steps run in, of the keys that were read. The keys that only a service has are refused.
func (p *parser) containerForSteps(at string, nodes map[string]*yaml.Node, image *Image, sv Service) *containerRead {
	for _, key := range []string{"command", "ready"} {
		if nodes[key] != nil {
			p.fail(nodes[key], at+"."+key, CodeValue, key+" is for a service, and steps run in this container", "add service: true if it runs beside the steps, or remove "+key)
		}
	}
	c := &containerRead{image: image, env: sv.Env}
	if sv.CPUMillis != 0 || sv.MemoryBytes != 0 {
		c.resources = &Resources{CPUMillis: sv.CPUMillis, CPULimitMillis: sv.CPUMillis, MemoryBytes: sv.MemoryBytes, MemoryLimitBytes: sv.MemoryBytes}
	}
	return c
}

// containerOf finds the container a step or the defaults name; nil when there is none of that name, or one no step can run in, which is said.
func (p *parser) containerOf(n *yaml.Node, at string, have containersRead) *containerRead {
	name, ok := p.text(n, at)
	if !ok {
		return nil
	}
	if c := have.run[name]; c != nil {
		return c
	}
	if slices.Contains(have.services, name) {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is a service: it runs beside the steps, and no step runs in it", name), "name a container without service: true")
		return nil
	}
	known := "the file names no container a step can run in"
	if len(have.run) > 0 {
		known = "the containers are " + strings.Join(slices.Sorted(maps.Keys(have.run)), ", ")
	}
	p.fail(n, at, CodeValue, fmt.Sprintf("there is no container %q: %s", name, known), "name it under the top-level containers")
	return nil
}

// oneOfImageAndContainer refuses a step, or defaults, that writes both.
func (p *parser) oneOfImageAndContainer(image, container *yaml.Node, at string) {
	if image != nil && container != nil {
		p.fail(container, at, CodeValue, "image and container are both written: the container has an image", "keep one of the two")
	}
}

// stepContainer gives a step what it runs in: its own image or container, or that of the defaults.
func (p *parser) stepContainer(r *stepRead, f *stepFields, def defaultsRead) {
	p.oneOfImageAndContainer(f.imageNode, f.containerNode, r.path+".container")
	c := def.container
	switch {
	case f.image != nil:
		r.step.Image, c = *f.image, nil
	case f.imageNode != nil:
		return // written but refused: already reported
	case f.containerNode != nil:
		if c = p.containerOf(f.containerNode, r.path+".container", def.containers); c == nil {
			return
		}
	case c == nil && def.image != nil:
		r.step.Image = *def.image
	case c == nil && !def.wroteContainer:
		p.fail(r.key, r.path+".image", CodeRequired, fmt.Sprintf("the step %q has no image to run in", r.step.Name),
			"write image: registry.example/team/tool:1.2 on the step, or set defaults.image once for every step")
	}
	if c == nil {
		return
	}
	if c.image != nil {
		r.step.Image = *c.image
	}
	maps.Copy(r.step.Env, c.env)
	if r.step.Resources == nil && c.resources != nil {
		size := *c.resources
		r.step.Resources = &size
	}
}
