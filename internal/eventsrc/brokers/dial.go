package brokers

import (
	"context"
	"net"
	"time"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

// dialer connects through the installation's egress control (eventsrc.DialControl), for libraries that take a dialer.
type dialer struct{}

func (dialer) Dial(network, address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 15 * time.Second, Control: eventsrc.Control}).Dial(network, address)
}

func (dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 15 * time.Second, Control: eventsrc.Control}).DialContext(ctx, network, address)
}
