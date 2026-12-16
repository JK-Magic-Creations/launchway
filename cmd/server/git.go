package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// The Git transport is served on its own listener, apart from the API: a clone or a push can run for hours, and the API server's
// limits on a request would end it. It is off unless -git-listen names an address.

// errGitRoot: the transport is on and no directory holds its repositories.
var errGitRoot = errors.New("server: the Git transport needs -git-root, the directory its repositories are kept in")

// gitArgs say where the Git transport listens, where its repositories are kept and which Git program runs.
type gitArgs struct {
	listen, root, binary string
}

func (g *gitArgs) register(fs *flag.FlagSet) {
	fs.StringVar(&g.listen, "git-listen", "", "the address of the Git transport (clone and fetch of public repositories); empty leaves it off")
	fs.StringVar(&g.root, "git-root", "", "the absolute directory the Git repositories are kept in; required with -git-listen")
	fs.StringVar(&g.binary, "git-binary", "/usr/bin/git", "the absolute path of the git program; it must be 2.55.1 or newer")
}

// validate refuses a transport that is on without a directory for its repositories.
func (g gitArgs) validate() error {
	if g.listen != "" && g.root == "" {
		return errGitRoot
	}
	return nil
}

// startGit serves the Git transport on the listener named by g, until the stop it returns is called. Off, it does nothing and
// returns a stop that does nothing. The transport is the role's: it is given the one Authorizer and the one Gate this branch has,
// and no Notifier, so a push that is accepted is not yet recorded (see the transport's known limits).
func startGit(base context.Context, log *slog.Logger, clk clock.Clock, g gitArgs, runner role.Runner) (func(context.Context) error, error) {
	if g.listen == "" {
		return func(context.Context) error { return nil }, nil
	}
	// The transport's own life ends when it is stopped: the role's Wait returns once that context ends and its work has exited.
	life, endLife := context.WithCancel(base)
	storage, err := role.NewStorage(life, g.root, g.binary, runner)
	if err != nil {
		endLife()
		return nil, fmt.Errorf("the Git transport: %w", err)
	}
	srv, err := role.NewServer(role.Config{Storage: storage, Authorizer: role.PublicOnly(storage), Gate: role.NewNameGate(storage),
		Context: life, Clock: clk, Logger: log})
	if err != nil {
		endLife()
		return nil, fmt.Errorf("the Git transport: %w", err)
	}
	hs := &http.Server{Handler: gitRoutes(srv), ReadHeaderTimeout: gitHeaderTimeout}
	srv.ConfigureHTTP(hs)
	var lc net.ListenConfig
	ln, err := lc.Listen(life, "tcp", g.listen)
	if err != nil {
		endLife()
		return nil, fmt.Errorf("the Git transport: listen on %s: %w", g.listen, err)
	}
	task := spawn.Go(life, "git transport listener", func(context.Context) error {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	log.LogAttrs(life, slog.LevelInfo, "the Git transport listens", slog.String("address", ln.Addr().String()))
	return func(ctx context.Context) error {
		// The listener stops taking connections and lets the requests in flight finish, until ctx ends; what is left is then cut.
		shut := hs.Shutdown(ctx)
		endLife()
		return errors.Join(shut, srv.Wait(ctx), task.Wait(ctx))
	}, nil
}

// gitHeaderTimeout bounds how long a client may take to send its headers; it is the role's default, which ConfigureHTTP applies too.
const gitHeaderTimeout = 20 * time.Second

// gitPrefix is the path the transport is mounted at; the role's own addresses follow it.
const gitPrefix = "/git"

// gitRoutes mounts the role's server at gitPrefix. A request for anything else is refused here, and no path is redirected: an
// address that is not the one the server writes is answered as it is, never sent somewhere else. Basic credentials are refused when
// the request did not come over TLS, because the transport's server does not terminate TLS itself.
func gitRoutes(srv *role.Server) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gitPrefix && !strings.HasPrefix(r.URL.Path, gitPrefix+"/") {
			http.Error(w, "Not found.", http.StatusNotFound)
			return
		}
		if r.TLS == nil && hasBasic(r.Header.Get("Authorization")) {
			http.Error(w, "Basic credentials are refused over plain HTTP. Send the request over HTTPS.", http.StatusBadRequest)
			return
		}
		inner := r.Clone(r.Context())
		inner.URL.Path = strings.TrimPrefix(r.URL.Path, gitPrefix)
		if inner.URL.RawPath != "" {
			inner.URL.RawPath = strings.TrimPrefix(inner.URL.RawPath, gitPrefix)
		}
		srv.ServeHTTP(w, inner)
	})
}

// hasBasic says an Authorization header is a Basic credential.
func hasBasic(header string) bool {
	scheme, _, _ := strings.Cut(header, " ")
	return strings.EqualFold(scheme, "Basic")
}
