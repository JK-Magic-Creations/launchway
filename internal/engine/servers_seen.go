package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
	return e.countServers(ctx, `application_name = ''`)
}

// countServers counts the connections to this database, by this role, that match a condition on their application
// name. SQLite has one process, so none. When this build's own connection does not show its name, it is an error.
func (e *Engine) countServers(ctx context.Context, cond string, args ...any) (int, error) {
	if !e.db.pg {
		return 0, nil
	}
	var own string
	if err := e.db.QueryRowContext(ctx, `SELECT current_setting('application_name')`).Scan(&own); err != nil {
		return 0, err
	}
	if own == "" {
		return 0, ErrCannotSeeServers
	}
	var n int
	err := e.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND usename = current_user AND pid <> pg_backend_pid()
		  AND backend_type = 'client backend' AND (`+cond+`)`, args...).Scan(&n)
	return n, err
}

// serversBefore counts the connections of the role that are not known to be of a server that knows schema v. It fails
// closed: every connection whose name is not launchway-s<number> with the number at least v counts, so a server of an
// older release, a session of psql or a backup under the same role, and any unknown name all count. A caller that needs to be sure takes an error as
// "some".
func (e *Engine) serversBefore(ctx context.Context, v int) (int, error) {
	return e.countServers(ctx, `application_name !~ '^launchway-s[0-9]{1,6}$' OR CAST(CASE WHEN application_name ~ '^launchway-s[0-9]{1,6}$' THEN substr(application_name, 12) END AS integer) < ?`, v)
}
