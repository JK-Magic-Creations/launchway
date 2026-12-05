package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// ErrWallNotBuilt is what opening an engine for several Organizations reports when the wall between them is not whole in the
// database and the role the engine connects as may not build it. The server never builds the wall as a side effect of
// opening: the owner of the tables does, once, with `launchway bases build-wall`.
var ErrWallNotBuilt = errors.New("the wall between Organizations is not built in this database")

// checkWall is what openWall does on PostgreSQL: it reads the catalog and, when the wall is whole, changes nothing (so the
// role needs no right to change tables). When it is not whole and the role owns every table the build would change, it builds
// what is missing; when it does not own them, it refuses and names the command that builds it.
//
// With noBuild (server.migrate: never) it never builds: a wall that is not whole is refused, as for a role that does not own the tables.
//
// With policies false only the keys are required (Options.WallWithoutPolicies).
func (e *Engine) checkWall(ctx context.Context, env *store.Env, policies, noBuild bool) error {
	st, err := env.WallState(ctx)
	if err != nil {
		return err
	}
	if st.Whole(policies) {
		return nil
	}
	may, why, err := env.MayBuildWall(ctx, st.Tables(policies), len(st.Keys) > 0)
	if err != nil {
		return err
	}
	if !may || noBuild { // a server told not to migrate never builds the wall, even as the owner
		missing := st.Missing(policies)
		shown := missing
		if len(shown) > 3 {
			shown = append(append([]string(nil), shown[:3]...), fmt.Sprintf("and %d more", len(missing)-3))
		}
		if may {
			why = "this server is told not to change the database"
		}
		return fmt.Errorf("%w (%s); build it as the table owner with `launchway bases build-wall` (%s)", ErrWallNotBuilt, strings.Join(shown, "; "), why)
	}
	if err := buildWall(ctx, env, policies); err != nil {
		return err
	}
	if after, err := env.WallState(ctx); err != nil {
		return err
	} else if !after.Whole(policies) {
		return fmt.Errorf("%w: it was built and is still missing %s", ErrWallNotBuilt, strings.Join(after.Missing(policies), "; "))
	}
	return nil
}

// buildWall makes the keys of the 67 contracted tables begin with base_id and, with policies, puts row-level security on the
// Scoped tables. Each step changes only what the catalog says is missing. It needs the rights of the table owner.
func buildWall(ctx context.Context, env *store.Env, policies bool) error {
	for _, step := range []struct {
		do  func(context.Context, int) error
		min int
	}{
		{env.ContractKeys, schemaWall},
		{env.ContractSettingsKeys, schemaWallSettings},
		{env.ContractGitKeys, schemaWallGit},
		{env.ContractGitRulesKeys, schemaWallGitRules},
		{env.ContractPullsKeys, schemaWallPulls},
		{env.ContractGitRestKeys, schemaWallRestOfGit},
		{env.ContractRunnersCachesKeys, schemaWallRunnersCaches},
		{env.ContractWorkKeys, schemaWorkWall},
	} {
		if err := step.do(ctx, step.min); err != nil {
			return err
		}
	}
	if !policies {
		return nil
	}
	return env.EnsureRLS(ctx)
}

// BuildWall brings the database at addr to this build's schema and builds the wall between Organizations in it: the keys of
// the contracted tables and the row-level security of the Scoped ones. It must be run as the owner of the tables (the role
// that migrates), and is safe to repeat: a wall that is whole is left as it is. It is what `launchway bases build-wall` runs.
func BuildWall(addr string, log *slog.Logger) error { return buildWallAt(addr, log, true) }

// BuildWallKeys is BuildWall without the row-level security: only the keys. The tests' walled template uses it for the
// packages whose statements are not yet all bound to an Organization (internal/testdb).
func BuildWallKeys(addr string, log *slog.Logger) error { return buildWallAt(addr, log, false) }

func buildWallAt(addr string, log *slog.Logger, policies bool) error {
	known, err := knownSchema()
	if err != nil {
		return err
	}
	if log == nil {
		log = slog.Default()
	}
	db, _, err := openDB(addr, 0, known, log)
	if err != nil {
		return err
	}
	defer db.Close()
	var mu sync.Mutex
	lock := func() func() {
		if db.pg {
			return func() {}
		}
		mu.Lock()
		return mu.Unlock
	}
	env := &store.Env{DB: dbxConn{db}, PG: db.pg, WriteLock: lock}
	return buildWall(context.Background(), env, policies)
}
