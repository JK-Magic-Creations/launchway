package blob

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// The seams a store may be behind.
const (
	// SeamHosted: the control plane's own store, reached with bytes of its own (S3-compatible or filesystem).
	SeamHosted = ""
	// SeamAgent: a store behind the customer's agent; the control plane never carries its bytes.
	SeamAgent = "agent"
	// SeamExternal: an outside system the customer runs; the control plane never carries its bytes.
	SeamExternal = "external"
)

// StoreSpec is a store registered with the part.
type StoreSpec struct {
	// ID is the name placements use.
	ID string
	// Region is where the bytes live, for the placement policy's list of regions.
	Region string
	Store  store.Store
	// Seam says whether the control plane may carry the bytes.
	Seam string
	// CustomerKey is true for a store that encrypts at rest with a key the customer holds, on top of what this part does.
	CustomerKey bool
	// DedicatedTo, when set, makes the store (a bucket, say) the one place of a single Organization: no other Organization can be
	// placed in it. It is how a bucket per Organization is had: the default layout is one prefix per Organization in a shared
	// store, and a placement that names a dedicated store gives the Organization a store of its own.
	DedicatedTo uuid.UUID
}

// usableBy refuses a store dedicated to another Organization.
func (sp StoreSpec) usableBy(org uuid.UUID) error {
	if sp.DedicatedTo != uuid.Nil && sp.DedicatedTo != org {
		return fmt.Errorf("%w: the store %q belongs to another Organization", ErrForbiddenStore, sp.ID)
	}
	return nil
}

var storeID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// Stores is the set of registered stores. It is made when the program starts and not changed after.
type Stores struct {
	m map[string]StoreSpec
}

// NewStores registers the stores. A name used twice, a name that is not 1-64 lower-case letters, digits and '-', or a store
// that is nil is an error.
func NewStores(specs ...StoreSpec) (*Stores, error) {
	s := &Stores{m: make(map[string]StoreSpec, len(specs))}
	for _, sp := range specs {
		switch {
		case !storeID.MatchString(sp.ID):
			return nil, fmt.Errorf("%w: the store id %q is not 1-64 lower-case letters, digits and '-'", ErrInvalid, sp.ID)
		case sp.Store == nil:
			return nil, fmt.Errorf("%w: the store %q has no store behind it", ErrInvalid, sp.ID)
		case sp.Seam != SeamHosted && sp.Seam != SeamAgent && sp.Seam != SeamExternal:
			return nil, fmt.Errorf("%w: the store %q has the seam %q, which is not hosted, agent or external", ErrInvalid, sp.ID, sp.Seam)
		}
		if _, dup := s.m[sp.ID]; dup {
			return nil, fmt.Errorf("%w: the store %q is registered twice", ErrInvalid, sp.ID)
		}
		s.m[sp.ID] = sp
	}
	return s, nil
}

func (s *Stores) get(id string) (StoreSpec, bool) {
	sp, ok := s.m[id]
	return sp, ok
}

// IDs lists the registered stores in order.
func (s *Stores) IDs() []string {
	out := make([]string, 0, len(s.m))
	for id := range s.m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// carries says whether the control plane may move bytes through this store.
func (sp StoreSpec) carries() bool { return sp.Seam == SeamHosted }

// signs says whether the store can make a signed URL.
func (sp StoreSpec) signs() bool {
	_, ok := sp.Store.(store.Presigner)
	return ok
}

// presigner is the store as a signer of URLs; a store that cannot sign is ErrNeedsDirect-free proxy mode and is never asked.
func (sp StoreSpec) presigner() (store.Presigner, error) {
	p, ok := sp.Store.(store.Presigner)
	if !ok {
		return nil, fmt.Errorf("%w: the store %q cannot sign URLs", ErrInvalid, sp.ID)
	}
	return p, nil
}
