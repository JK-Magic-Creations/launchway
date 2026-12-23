package module

import (
	"fmt"
	"slices"
)

// The kinds a module declares and binds a function for, for the modules that need it: lookups (what it can say exists) and reports (what it
// takes). What the two share is here; how each is called is its own.

// bindKind keeps the function a module gives for a kind it declared. It refuses one given after the start, for a kind the manifest does not
// have, a second one for the same kind, and none at all.
func bindKind[F any](k *Kit, noun string, declared []string, kind string, fn F, given bool, in map[string]F) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound %s %s after it started", ErrStart, k.name, noun, kind)
	case !given || !slices.Contains(declared, kind):
		return fmt.Errorf("%w: module %s binds %s %s, which its manifest does not declare, or binds no function", ErrStart, k.name, noun, kind)
	}
	if _, twice := in[kind]; twice {
		return fmt.Errorf("%w: module %s binds %s %s twice", ErrStart, k.name, noun, kind)
	}
	in[kind] = fn
	return nil
}

// completeKinds refuses a module that left a kind it declared without its function.
func completeKinds[F any](module, noun string, declared []string, bound map[string]F) error {
	for _, kind := range declared {
		if _, ok := bound[kind]; !ok {
			return fmt.Errorf("%w: module %s declares %s %s and bound no function for it", ErrStart, module, noun, kind)
		}
	}
	return nil
}

// kindsOfNeeds are the kinds the modules that man needs declared: what the module may ask or send.
func (s *Set) kindsOfNeeds(man Manifest, kinds func(Manifest) []string) map[string]bool {
	allowed := map[string]bool{}
	for _, m := range s.manifests {
		if slices.Contains(man.Needs, m.Name) {
			for _, kind := range kinds(m) {
				allowed[kind] = true
			}
		}
	}
	return allowed
}
