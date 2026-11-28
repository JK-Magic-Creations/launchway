package inventory

import (
	"context"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/expression"
)

// RecordEnv is the context of a mapping's transform: the CMDB's record (every field as text) and the value the field
// mapping found, which the expression turns into the value Launchway keeps.
var recordEnv = expression.NewEnv("record", "value")

// Mapping says how one kind of CMDB record becomes Launchway's fields: Fields names the CMDB field each Launchway
// field is read from (a default applies when it is left out), and Transforms holds, for a Launchway field, an expr
// expression over record and value. Both are configuration, so a different CMDB shape needs no code.
type Mapping struct {
	Fields     map[string]string `json:"fields,omitempty"`
	Transforms map[string]string `json:"transforms,omitempty"`
}

// Validate compiles the transforms, so that a mistake is reported when the connection is saved.
func (m Mapping) Validate(kind string) error {
	for f, text := range m.Transforms {
		if _, err := expression.CompileValue(recordEnv, text); err != nil {
			return fmt.Errorf("the transform of %s.%s: %v", kind, f, err)
		}
	}
	return nil
}

// field reads a Launchway field of a record: the CMDB field the mapping names (or the default), then the transform.
func (m Mapping) field(ctx context.Context, name, def string, rec map[string]string) (string, error) {
	src := def
	if v, ok := m.Fields[name]; ok {
		src = v
	}
	val := rec[src]
	if text, ok := m.Transforms[name]; ok {
		prog, err := expression.CompileValue(recordEnv, text)
		if err != nil {
			return "", err
		}
		out, err := prog.Evaluate(ctx, map[string]any{"record": toAny(rec), "value": val})
		if err != nil {
			return "", fmt.Errorf("the transform of %s: %v", name, err)
		}
		return expression.Stringify(out), nil
	}
	return val, nil
}

func toAny(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// truthy reads a yes the way CMDBs write it.
func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y", "on":
		return true
	}
	return false
}
