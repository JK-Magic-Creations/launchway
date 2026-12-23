package module

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Variable is a variable as a module reads it.
type Variable struct {
	Value  string
	Locked bool
}

// VariablesFor reads the values the names have for a resource of the module: of its Project over the Organization's, unless the
// Organization locked its own, those for every environment. A name with none is left out. A server with no register of Projects
// has none.
func (k *Kit) VariablesFor(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, names ...string) (map[string]Variable, error) {
	out := map[string]Variable{}
	if k.variables == nil || len(names) == 0 {
		return out, nil
	}
	values, locked, err := k.variables.VariablesFor(ctx, u, kind, id, names...)
	if err != nil {
		return nil, err
	}
	for name, value := range values {
		out[name] = Variable{Value: value, Locked: locked[name]}
	}
	return out, nil
}

// LooksLikeCredential says whether a text has the shape of a credential, which no value that members read may hold.
func LooksLikeCredential(text string) bool { return projects.LooksLikeCredential(text) }
