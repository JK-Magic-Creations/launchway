package testlib

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Over gives an address on each transport that reaches the same database; an address already on the transport is
// returned as it is.
func TestOverReachesTheSameDatabaseOnEachTransport(t *testing.T) {
	base := EmptyDatabaseURL(t)
	want := strings.Split(strings.Split(base, "?")[0], "/")
	for _, transport := range Transports() {
		addr := Over(t, base, transport)
		if Over(t, addr, transport) != addr {
			t.Errorf("%s: an address on the transport was changed", transport)
		}
		if (transport == Socket) != strings.Contains(addr, "host=%2F") {
			t.Errorf("%s: %s", transport, addr)
		}
		conn, err := pgx.Connect(t.Context(), addr)
		if err != nil {
			t.Fatalf("%s: %v", transport, err)
		}
		cfg := conn.Config()
		err = errors.Join(conn.Ping(t.Context()), conn.Close(t.Context()))
		if err != nil || cfg.Database != want[len(want)-1] {
			t.Errorf("%s: %v, database %q, want %q", transport, err, cfg.Database, want[len(want)-1])
		}
	}
}
