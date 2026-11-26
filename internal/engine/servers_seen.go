package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrCannotSeeServers means this build's own connection does not show its
// name to PostgreSQL (a connection pooler that drops it), so unnamed
// connections cannot be told from this build's: the caller must not wait for
// them to stop.
var ErrCannotSeeServers = errors.New("this server's own database connection does not show its application name, so older servers cannot be told from this one")

// ApplicationName is what this build's connections call themselves in
// PostgreSQL (pg_stat_activity.application_name). Builds before encryption at
// rest did not name theirs, so a connection with an empty name that belongs to
// this database and role is a server of an older release: the one signal an
// older server cannot help giving, because it holds connections while it runs.
//
// From schema 70 a build adds its schema to the name (launchway-s70), so that a server can tell which schema the
// others know.
const ApplicationName = "launchway"

// applicationName is the name this build's connections take: the base name and the build's newest schema.
func applicationName() string { return fmt.Sprintf("%s-s%d", ApplicationName, len(migrations)) }

// withApplicationName names the connections unless the address already does.
func withApplicationName(addr string) string {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme == "" {
		return addr // a key=value string: the operator chose; leave it
	}
	q := u.Query()
	if q.Get("application_name") != "" {
		return addr
	}
	q.Set("application_name", applicationName())
	u.RawQuery = q.Encode()
	return u.String()
}

// OlderServers counts the connections to this database, by this database
// role, that do not name themselves: servers of a release that did not, still
// running. SQLite has one process, so none. It is what the sealing of
// existing secrets waits on, so that no older server meets a sealed value.
func (e *Engine) OlderServers(ctx context.Context) (int, error) {
	names, err := e.serverNames(ctx, `application_name = ''`)
	return len(names), err
}

// serverNames lists the application names of the connections to this database, by this role, that match a condition
// on their name, one for each connection. SQLite has one process, so none. When this build's own connection does not
// show its name, it is an error.
func (e *Engine) serverNames(ctx context.Context, cond string, args ...any) ([]string, error) {
	if !e.db.pg {
		return nil, nil
	}
	var own string
	if err := e.db.QueryRowContext(ctx, `SELECT current_setting('application_name')`).Scan(&own); err != nil {
		return nil, err
	}
	if own == "" {
		return nil, ErrCannotSeeServers
	}
	rows, err := e.db.QueryContext(ctx, rebind(true, `SELECT application_name FROM pg_stat_activity
		WHERE datname = current_database() AND usename = current_user AND pid <> pg_backend_pid()
		  AND backend_type = 'client backend' AND (`+cond+`)`), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// ToolNames are the application names of well-known tools that may connect under a server's role without turning
// off the several-pipelines mode: the PostgreSQL client tools, and the name the tests of Launchway give their own
// helper connections. Any other name that is not a server of schema 70 or newer turns it off.
var ToolNames = []string{"psql", "pg_dump", "pg_dumpall", "pg_restore", "pg_basebackup", "launchway-test"}

// serversBefore lists the connections of the role that may be of a server that does not know schema v: those that do
// not name themselves, those that name only the base name, those that name an older schema, and any other name that is
// not one of ToolNames. It fails closed on a name it does not know. A caller that needs to be sure takes an error as
// "some".
func (e *Engine) serversBefore(ctx context.Context, v int) ([]string, error) {
	in := strings.TrimSuffix(strings.Repeat("?,", len(ToolNames)), ",")
	args := []any{v}
	for _, n := range ToolNames {
		args = append(args, n)
	}
	return e.serverNames(ctx, `CASE WHEN application_name ~ '^launchway-s[0-9]{1,6}$' THEN CAST(substr(application_name, 12) AS integer) < ?
		ELSE application_name NOT IN (`+in+`) END`, args...)
}
