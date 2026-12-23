package definition

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Inputs: the typed values a run is started with. A value comes from what the start gives, else from the variable the input names
// (from:), else from the input's default.

const (
	// MaxInputs is how many inputs a pipeline declares.
	MaxInputs = 30
	// MaxInputBytes is how long the value of one input is.
	MaxInputBytes = 4096

	runInputNamePattern = `^[A-Za-z][A-Za-z0-9_.-]{0,63}$`
	variableNamePattern = `^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`
)

var (
	runInputNameRe = regexp.MustCompile(runInputNamePattern)
	variableNameRe = regexp.MustCompile(variableNamePattern)
)

// Input is one value a run takes.
type Input struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Default     *string  `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	From        string   `json:"from,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// EnvName is the variable a step reads the input's value from: LAUNCHWAY_INPUT_ and the name in upper case, "-" and "." as "_".
func (in Input) EnvName() string {
	return "LAUNCHWAY_INPUT_" + strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(in.Name))
}

// fits refuses a value the input's type does not take, saying why; "" means it fits.
func (in Input) fits(value string) string {
	switch {
	case len(value) > MaxInputBytes:
		return fmt.Sprintf("a value holds at most %d bytes", MaxInputBytes)
	case strings.ContainsRune(value, 0):
		return "a value holds no NUL byte"
	}
	switch in.Type {
	case "number":
		if f, err := strconv.ParseFloat(value, 64); err != nil || f-f != 0 {
			return "the value is not a number"
		}
	case "boolean":
		if value != "true" && value != "false" {
			return "a boolean is true or false"
		}
	case "choice":
		if !slices.Contains(in.Options, value) {
			return "the value is one of " + strings.Join(in.Options, ", ")
		}
	}
	return ""
}

// Where the value of an input came from.
const (
	FromStart    = "start"
	FromVariable = "variable"
	FromDefault  = "default"
	FromNothing  = "none"
)

// VariableValue is a variable as an input takes it.
type VariableValue struct {
	Value  string
	Locked bool
}

// InputValue is the value an input has in a run.
type InputValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Source is FromStart, FromVariable, FromDefault or FromNothing.
	Source string `json:"source"`
	// Variable is the variable the value was taken from, when Source is FromVariable.
	Variable string `json:"variable,omitempty"`
}

// resolve is the value one input gets and where it comes from, or why it can have none.
func (in Input) resolve(given string, has bool, variables map[string]VariableValue) (InputValue, string) {
	variable, bound := variables[in.From]
	bound = bound && in.From != ""
	switch {
	case has && bound && variable.Locked && given != variable.Value:
		return InputValue{}, "the variable " + in.From + " is locked, so the start cannot give another value"
	case has:
		return InputValue{Name: in.Name, Value: given, Source: FromStart}, ""
	case bound:
		return InputValue{Name: in.Name, Value: variable.Value, Source: FromVariable, Variable: in.From}, ""
	case in.Default != nil:
		return InputValue{Name: in.Name, Value: *in.Default, Source: FromDefault}, ""
	case !in.Required:
		return InputValue{Name: in.Name, Source: FromNothing}, ""
	case in.From != "":
		return InputValue{}, "a value is required: give one at the start, or set the variable " + in.From
	}
	return InputValue{}, "a value is required"
}

// ResolveInputs gives every declared input its value: what the start gave, else the variable it names, else its default, else
// nothing. It refuses a value for an input that is not declared, one that does not fit, one that would replace a locked variable
// and a required input with no value; each refusal is a sentence that begins with the input's name.
func ResolveInputs(inputs []Input, given map[string]string, variables map[string]VariableValue) ([]InputValue, []string) {
	var out []InputValue
	var refused []string
	declared := map[string]bool{}
	refuse := func(name, why string) { refused = append(refused, name+": "+why) }
	for _, in := range inputs {
		declared[in.Name] = true
		value, has := given[in.Name]
		v, why := in.resolve(value, has, variables)
		if why == "" && v.Source != FromNothing {
			why = in.fits(v.Value)
		}
		if why != "" {
			refuse(in.Name, why)
			continue
		}
		out = append(out, v)
	}
	names := make([]string, 0, len(given))
	for name := range given {
		if !declared[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		refuse(name, "the pipeline declares no input of this name")
	}
	return out, refused
}

func (p *parser) parseInputs(d *Definition, n *yaml.Node) {
	const at = "inputs"
	if n.Kind != yaml.MappingNode {
		p.fail(n, at, CodeType, "inputs must be a mapping of names to inputs, but this is "+describe(n), "write inputs: { region: { type: string, default: eu } }")
		return
	}
	if len(n.Content)/2 > MaxInputs {
		p.fail(n, at, CodeValue, fmt.Sprintf("a pipeline declares at most %d inputs", MaxInputs), "")
		return
	}
	seen := map[string]string{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		path := join(at, k.Value)
		if !runInputNameRe.MatchString(k.Value) {
			p.fail(k, path, CodeValue, fmt.Sprintf("%q is not a valid input name", k.Value), "start with a letter; use at most 64 letters, digits, _ . and -")
			continue
		}
		in := Input{Name: k.Value}
		if other, taken := seen[in.EnvName()]; taken {
			p.fail(k, path, CodeDuplicateKey, fmt.Sprintf("%q and %q would both be read as %s", other, in.Name, in.EnvName()), "rename one of them")
			continue
		}
		seen[in.EnvName()] = in.Name
		p.parseInput(&in, atKeyIfEmpty(v, k), path)
		d.Inputs = append(d.Inputs, in)
	}
}

func (p *parser) inputType(in *Input, v *yaml.Node, at string) {
	s, ok := p.text(v, at)
	if !ok {
		return
	}
	if types := []string{"string", "number", "boolean", "choice"}; !slices.Contains(types, s) {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a type of input", s), "a type is "+strings.Join(types, ", "))
		return
	}
	in.Type = s
}

func (p *parser) inputFrom(in *Input, v *yaml.Node, at string) {
	s, ok := p.text(v, at)
	if !ok {
		return
	}
	if !variableNameRe.MatchString(s) {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a name of a variable", s), "from: names a variable of the Project or the Organization")
		return
	}
	in.From = s
}

func (p *parser) inputOptions(in *Input, v *yaml.Node, at string) {
	if v.Kind != yaml.SequenceNode || len(v.Content) == 0 || len(v.Content) > 100 {
		p.fail(v, at, CodeType, "options is a list of 1 to 100 texts", "write options: [dev, prod]")
		return
	}
	for _, item := range v.Content {
		if s, ok := p.text(item, at); ok {
			in.Options = append(in.Options, s)
		}
	}
}

// inputDefault is judged once the type is known, whatever the order of the keys.
func (p *parser) inputDefault(in *Input, n *yaml.Node, path string) {
	if n == nil {
		return
	}
	at := join(path, "default")
	s, ok := p.text(n, at)
	if !ok {
		return
	}
	if why := in.fits(s); why != "" {
		p.fail(n, at, CodeValue, why, "")
		return
	}
	in.Default = &s
}

func (p *parser) parseInput(in *Input, n *yaml.Node, path string) {
	var defaultNode *yaml.Node
	p.object(n, path, p.g.input, func(name string, _, v *yaml.Node) {
		at := join(path, name)
		switch name {
		case "type":
			p.inputType(in, v, at)
		case "description":
			if s, ok := p.text(v, at); ok {
				in.Description = s
			}
		case "default":
			defaultNode = v
		case "required":
			in.Required, _ = p.boolean(v, at)
		case "from":
			p.inputFrom(in, v, at)
		case "options":
			p.inputOptions(in, v, at)
		}
	})
	if in.Type == "" {
		if in.Type = "string"; len(in.Options) > 0 {
			in.Type = "choice"
		}
	}
	if (in.Type == "choice") != (len(in.Options) > 0) {
		p.fail(n, path, CodeValue, "options goes with type: choice, and a choice needs it", "")
		return
	}
	p.inputDefault(in, defaultNode, path)
}

// IsInputName says whether a text is a name an input can have.
func IsInputName(name string) bool { return runInputNameRe.MatchString(name) }
