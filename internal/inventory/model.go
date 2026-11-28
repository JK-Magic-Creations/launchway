package inventory

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// FlightInfo is what Launchway knows about one repository that has pipelines.
type FlightInfo struct {
	Name      string
	Unit      string   // the Squadron (Squadron) it sits in today; "" when it sits in none
	Topics    []string // topics the repository declares (from its service file)
	Pipelines []string // pipeline file keys ("" is the default pipeline)
	// Declaration is the content of .launchway/service.yaml, nil when the repository has none.
	Declaration []byte
}

// Sources is what Launchway already knows, which the built-in inventory is made from.
type Sources interface {
	Flights(ctx context.Context) ([]FlightInfo, error)
	// Images lists the image repositories the builds and Launches have used.
	Images(ctx context.Context) ([]string, error)
	// Units lists the Squadrons (Squadrons) that exist.
	Units(ctx context.Context) ([]string, error)
}

// Manager keeps the inventory of one Base.
type Manager struct {
	Store   *store.Inventory
	Scope   store.Scope
	Sources Sources
	// Provider builds the connection's provider; nil means only the built-in inventory is available.
	Provider func(ctx context.Context, c store.Connection) (Provider, error)
	// NewProject makes a Squadron (a Squadron) for an application service read from a CMDB.
	NewProject func(ctx context.Context, name, display string) error
	Now        func() time.Time
	NewID      func(prefix string) string
}

func (m *Manager) now() int64 {
	if m.Now != nil {
		return m.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// componentID is the id of the component of a kind and reference: the same everywhere it is made, so that a refresh
// finds what it made before without a lookup.
func componentID(kind, ref string) string {
	return "cmp_" + stableHash(kind+"\x00"+ref)
}
