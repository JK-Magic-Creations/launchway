package definition

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// The files a step hands to the steps that need it. Each is one file or one directory of the workspace, by name, and it is found at the same
// path by every step that names the producer in needs, on whichever Station that step runs.

// The types of an output.
const (
	OutputFile      = "file"
	OutputDirectory = "directory"
)

// maxOutputs is how many outputs one step may have. It is also how many slots the server declares for a step's outputs.
const maxOutputs = 10

// MaxOutputs is how many outputs one step may have.
func MaxOutputs() int { return maxOutputs }

// Output is a file or a directory of the workspace that a step hands to the steps that need it.
type Output struct {
	Name string `json:"name"`
	// Type is OutputFile or OutputDirectory.
	Type string `json:"type"`
	// Path is where it is in the workspace, relative to its root, with no slash at its end.
	Path string `json:"path"`
}

func outputObject() object {
	return object{id: "output", title: "an output", keys: []keySpec{
		{name: "type", doc: "directory or file: what the path must be when the step ends.",
			shape: func(Limits) map[string]any { return map[string]any{"enum": []any{OutputDirectory, OutputFile}} }, example: "directory"},
		{name: "path", doc: "Where it is in the workspace, relative to its root. Every step that needs this one finds it at the same path.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"type": "string", "minLength": 1, "maxLength": l.PatternBytes}
			}, example: "dist"},
	}}
}

func outputsShape() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"type": "object", "maxProperties": maxOutputs, "propertyNames": map[string]any{"pattern": artifactNamePattern}, "additionalProperties": ref("output")(l)}
	}
}

func (p *parser) parseOutputs(n *yaml.Node, at string) []Output {
	var out []Output
	p.object2(n, at, "output", func(k, v *yaml.Node) {
		kp := at + "." + k.Value
		if !artifactNameRe.MatchString(k.Value) {
			p.fail(k, kp, CodeValue, fmt.Sprintf("%q is not a valid output name", k.Value), "use lower-case letters, digits, dots, hyphens and underscores, at most 63 characters")
			return
		}
		if o, ok := p.parseOutput(k, v, kp); ok {
			out = append(out, o)
		}
	})
	if n.Kind == yaml.MappingNode && len(n.Content)/2 > maxOutputs {
		p.failLimit(n, at, "outputs", fmt.Sprintf("the step has %d outputs and the most allowed is %d", len(n.Content)/2, maxOutputs), "hand over one directory that holds them")
		return nil
	}
	slices.SortFunc(out, func(a, b Output) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (p *parser) parseOutput(k, v *yaml.Node, at string) (Output, bool) {
	o, good, wrote := Output{Name: k.Value}, true, map[string]bool{}
	if !p.object(v, at, p.g.output, func(name string, _, val *yaml.Node) {
		wrote[name] = true
		var ok bool
		switch name {
		case "type":
			o.Type, ok = p.outputType(val, at+".type")
		case "path":
			o.Path, ok = p.outputPath(val, at+".path")
		}
		good = good && ok
	}) {
		return o, false
	}
	for _, need := range []string{"type", "path"} {
		if !wrote[need] {
			p.fail(k, join(at, need), CodeRequired, "an output needs "+need, "write "+k.Value+": { type: directory, path: dist }")
			good = false
		}
	}
	return o, good
}

// outputType reads the type of an output. The types of a value are known and refused as not supported yet.
func (p *parser) outputType(v *yaml.Node, at string) (string, bool) {
	text, ok := p.text(v, at)
	switch {
	case !ok:
	case text == OutputFile || text == OutputDirectory:
		return text, true
	case slices.Contains([]string{"string", "number", "boolean", "list", "choice", "json", "digest", "version"}, text):
		p.fail(v, at, CodeNotYet, fmt.Sprintf("an output of the type %s, which is a value, is not supported yet", text), "write the value to a file and hand that over: { type: file, path: version.txt }")
	default:
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a type of output", text), "write directory or file")
	}
	return "", false
}

// outputPath reads the path of an output: one plain place in the workspace, not the whole of it and nothing of the repository's own .git.
func (p *parser) outputPath(v *yaml.Node, at string) (string, bool) {
	text, ok := p.text(v, at)
	if !ok || !p.pattern(listItem{value: text, node: v, path: at}, true) {
		return "", false
	}
	clean := path.Clean(text)
	switch {
	case strings.ContainsAny(text, "*?[]"):
		p.fail(v, at, CodeValue, fmt.Sprintf("the path %q has a pattern, and an output is one file or one directory", text), "name the directory that holds the files")
	case clean == ".":
		p.fail(v, at, CodeValue, "the whole workspace is not an output", "name the directory the step writes, for example dist")
	case clean == ".git" || strings.HasPrefix(clean, ".git/"):
		p.fail(v, at, CodeValue, "the .git directory is never handed on: it holds the repository's history and can hold a credential", "")
	default:
		return clean, true
	}
	return "", false
}

// madeOutput is an output with the step that makes it.
type madeOutput struct {
	Output
	by *stepRead
}

// checkOutputs refuses two outputs of the file at one path, or one inside the other: which of them a step would find there would hang on the
// order in which they were fetched.
func (p *parser) checkOutputs(steps []*stepRead) {
	var all []madeOutput
	for _, s := range steps {
		for _, o := range s.step.Outputs {
			all = append(all, madeOutput{Output: o, by: s})
		}
	}
	// With a slash at the end of each, a path stands right behind the ones it is inside of.
	slices.SortStableFunc(all, func(a, b madeOutput) int { return strings.Compare(a.Path+"/", b.Path+"/") })
	for i := 1; i < len(all); i++ {
		m, o := all[i-1], all[i]
		if !strings.HasPrefix(o.Path+"/", m.Path+"/") {
			continue
		}
		p.fail(o.by.key, o.by.path+".outputs."+o.Name+".path", CodeValue,
			fmt.Sprintf("the output %q is at %s, and the output %q of the step %q is at %s: a step that needs both could not hold them", o.Name, o.Path, m.Name, m.by.step.Name, m.Path),
			"write each output to a place of its own, for example dist/"+o.by.step.Name)
	}
}
