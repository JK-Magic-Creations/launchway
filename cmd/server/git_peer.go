package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/cellpeer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	gitpeer "github.com/jk-magic-creations/launchway-kernel/modules/git/peer"
)

// The servers of a cell that have no disk ask the one that has it (modules/git/peer), over a connection both ends prove the cell's
// key on (kernel/cellpeer). The server with the Git transport answers them on a listener of its own (-git-peer-listen), which nothing
// but the cell's own servers is to reach; the others are told where it is (-git-role-address).

// peerCalls is how many calls to the Git server one server waits on at once: fewer than its connections of the database, since a
// request holds one while it waits.
const peerCalls = data.DefaultMaxConns - 4

var (
	errPeerListen = errors.New("server: -git-peer-listen answers for the repositories of this server, so it needs -git-listen")
	errPeerBoth   = errors.New("server: -git-role-address is for a server that keeps no repositories, so it does not go with -git-listen")
)

// checkPeer refuses settings of cell peers that contradict the rest.
func (g gitArgs) checkPeer() error {
	switch {
	case g.peerListen != "" && g.listen == "":
		return errPeerListen
	case g.roleAddress != "" && g.listen != "":
		return errPeerBoth
	}
	if g.roleAddress != "" {
		if _, _, err := net.SplitHostPort(g.roleAddress); err != nil {
			return fmt.Errorf("server: -git-role-address is a host and a port: %w", err)
		}
	}
	return nil
}

// newPeer is the client of the Git server for a server told where it is, and nil for every other.
func (g gitArgs) newPeer(log *slog.Logger) (*gitpeer.Client, error) {
	if g.roleAddress == "" {
		return nil, nil
	}
	address := g.roleAddress
	return gitpeer.NewClient(func(gitview.Caller) string { return address }, peerCalls, clock.Real(), log)
}

// peerIdentity is the identity of this server among the cell's peers.
func peerIdentity(ctx context.Context, ids *access.Service) (*cellpeer.Identity, error) {
	secrets, err := ids.PeerSecrets(ctx, cellpeer.Label)
	if err != nil {
		return nil, fmt.Errorf("the key of the cell's peers: %w", err)
	}
	return cellpeer.New(secrets, clock.Real()) // the certificates are checked against the real time
}

// connectPeer gives the client of the Git server its connection.
func connectPeer(ctx context.Context, ids *access.Service, client *gitpeer.Client) error {
	if client == nil {
		return nil
	}
	identity, err := peerIdentity(ctx, ids)
	if err != nil {
		return err
	}
	httpClient, err := identity.Client(gitpeer.WriteTime)
	if err != nil {
		return err
	}
	archives, err := identity.Client(gitpeer.ArchiveTime)
	if err != nil {
		return err
	}
	client.Connect(httpClient, archives)
	return nil
}

// startPeerListener answers the cell's peers on address until the stop it returns is called. An empty address listens nowhere.
func startPeerListener(ctx, base context.Context, log *slog.Logger, address string, ids *access.Service, disk *gitmodule.DiskLink) (func(context.Context) error, error) {
	if address == "" {
		return func(context.Context) error { return nil }, nil
	}
	identity, err := peerIdentity(ctx, ids)
	if err != nil {
		return nil, err
	}
	hs := &http.Server{
		Handler: gitpeer.Handler(disk.Browser, log), TLSConfig: identity.ServerTLS(),
		ReadHeaderTimeout: gitHeaderTimeout, ReadTimeout: gitpeer.WriteTime, WriteTimeout: 2 * gitpeer.WriteTime, ErrorLog: serverErrorLog(log),
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen for the cell's peers: %w", err)
	}
	task := spawn.Go(base, "git cell peer listener", func(context.Context) error {
		if serr := hs.ServeTLS(ln, "", ""); !errors.Is(serr, http.ErrServerClosed) {
			return serr
		}
		return nil
	})
	log.LogAttrs(ctx, slog.LevelInfo, "answering the cell's peers", slog.String("address", ln.Addr().String()))
	return func(ctx context.Context) error {
		shut := hs.Shutdown(ctx)
		if shut != nil {
			shut = errors.Join(shut, hs.Close())
		}
		return errors.Join(shut, task.Wait(ctx))
	}, nil
}

// startPeers connects the client of the Git server, for a server told where it is, and starts the listener that answers the cell's
// peers, for one told where to listen. The stop it returns ends the listener and then what stopTransport ends; when it fails it has
// ended both.
func startPeers(ctx, base context.Context, log *slog.Logger, g gitArgs, ids *access.Service, stopTransport func(context.Context) error) (func(context.Context) error, error) {
	err := connectPeer(ctx, ids, g.peer)
	var stopPeers func(context.Context) error
	if err == nil {
		stopPeers, err = startPeerListener(ctx, base, log, g.peerListen, ids, g.disk)
	}
	if err != nil {
		grace, cancel := context.WithTimeout(base, shutdownGrace)
		defer cancel()
		return nil, errors.Join(err, stopTransport(grace))
	}
	return func(ctx context.Context) error { return errors.Join(stopPeers(ctx), stopTransport(ctx)) }, nil
}
