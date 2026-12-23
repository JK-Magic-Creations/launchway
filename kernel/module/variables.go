package module

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Variable is a variable of an Organization as a module reads it.
type Variable struct {
	Value  string
	Locked bool
}

// OrganizationVariables reads the Organization's values of the names given, those for every environment; a name with none is left
// out. A server with no register of Projects has none.
func (k *Kit) OrganizationVariables(ctx context.Context, u *work.Unit, names ...string) (map[string]Variable, error) {
	out := map[string]Variable{}
	if k.variables == nil || len(names) == 0 {
		return out, nil
	}
	values, locked, err := k.variables.OrganizationVariables(ctx, u, names...)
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
