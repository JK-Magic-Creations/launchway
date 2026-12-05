package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// runBuildWall is `launchway bases build-wall`: it builds the wall between Organizations in the database at addr, as the role
// the address names, which must own the tables. The server never does this when it opens: it checks and refuses. Without
// multi_base in the bootstrap file it does nothing, so that an installation with one Organization is not changed by a
// mistyped command.
func runBuildWall(multiBase bool, addr string, out io.Writer) error {
	if !multiBase {
		return errors.New("build-wall needs multi_base: true in the bootstrap file: it rewrites the keys of 67 tables and cannot be undone except from a backup (docs/development/the-wall.md)")
	}
	if err := engine.BuildWall(addr, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		return fmt.Errorf("building the wall: %w", err)
	}
	fmt.Fprintln(out, "The wall between Organizations is built in this database.")
	return nil
}
