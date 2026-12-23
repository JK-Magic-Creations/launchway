package module

import (
	"fmt"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// Protocol declares the module's raw protocol door: a prefix ("/v2"), the routes under it with their methods, and the handlers that serve
// and refuse (api.ProtocolDecl). The server makes the door (api.NewProtocol) with the authentication, the limits and the Organization
// resolution every door has, and serves it at the prefix beside the API. A module declares at most one, and no two modules declare
// prefixes that answer the same address: that is a refusal when the set starts. Every permission a route names is one the module's own
// contract declares (x-launchway-permissions): a module's door asks for nothing of another part's. Use the form of Transport only for Git's protocol.
func (k *Kit) Protocol(decl api.ProtocolDecl) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound a protocol door after it started", ErrStart, k.name)
	case k.protocol != nil:
		return fmt.Errorf("%w: module %s bound a protocol door twice", ErrStart, k.name)
	}
	if err := api.CheckProtocol(decl); err != nil {
		return fmt.Errorf("%w: module %s: %w", ErrStart, k.name, err)
	}
	if err := ownPermissions(k.declare.Contract, decl.Routes); err != nil {
		return fmt.Errorf("%w: module %s: %w", ErrStart, k.name, err)
	}
	k.protocol = &decl
	return nil
}

// ownPermissions refuses a route that names a permission the module's contract does not declare.
func ownPermissions(fragment []byte, routes []api.ProtocolRoute) error {
	declared, err := contract.FragmentPermissions(fragment)
	if err != nil {
		return err
	}
	for _, r := range routes {
		for _, p := range append([]string{r.Permission}, r.Permissions...) {
			if p != "" && !slices.Contains(declared, p) {
				return fmt.Errorf("%w: route %s names the permission %q, which the module's contract does not declare", api.ErrProtocolRoute, r.Name, p)
			}
		}
	}
	return nil
}

// ProtocolDoor is a started module's protocol door as the server makes it.
type ProtocolDoor struct {
	Module string
	Decl   api.ProtocolDecl
}

// Protocols are the protocol doors the started modules declared, in the modules' order.
func (s *Started) Protocols() []ProtocolDoor { return slices.Clone(s.protocols) }

// admitProtocol adds a module's door, or refuses one that answers an address a door of an earlier module answers.
func (s *Started) admitProtocol(module string, declared *api.ProtocolDecl) error {
	if declared == nil {
		return nil
	}
	decl := *declared
	for _, other := range s.protocols {
		if api.OverlapsPrefix(decl.Prefix, other.Decl.Prefix) {
			return fmt.Errorf("%w: modules %s and %s declare protocol doors at %q and %q, which answer the same addresses", ErrStart, other.Module, module, other.Decl.Prefix, decl.Prefix)
		}
	}
	s.protocols = append(s.protocols, ProtocolDoor{Module: module, Decl: decl})
	return nil
}
