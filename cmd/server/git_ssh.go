package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/netip"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitssh"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// Git over SSH is served on a listener of its own, beside the smart HTTP one and in the same Git role: a person who has registered a
// public key clones and pushes with git@host:organization/name.git. It is off unless -git-ssh-listen names an address.

var (
	errSSHNeedsGit         = errors.New("server: -git-ssh-listen needs the Git transport (-git-listen and -git-root)")
	errSSHNeedsHostKey     = errors.New("server: -git-ssh-listen needs -git-ssh-host-key-file, the file that holds the server's SSH host key")
	errSSHGenerateNotLocal = errors.New("server: -git-ssh-generate-host-key is for development and is refused unless -git-ssh-listen is a loopback address (127.0.0.1 or [::1]): a server that people reach is given its host key")
	errSSHNeedsAccess      = errors.New("server: the SSH door was not given the identity part")
)

// sshArgs say where Git over SSH listens and which host key it presents.
type sshArgs struct {
	listen, hostKeyFile string
	// generate lets a host key file that does not exist be made. It is for a development server: a server in production is given its key.
	generate bool
	// publicAddress is the host, with its port when not 22, people reach the SSH door at (-git-ssh-public-address).
	publicAddress string
	// access is what a key is checked against; serve gives it the identity part.
	access sshAccess
	// ready, when set, is told the SSH server once it exists, for the readiness check.
	ready *sshReadiness
}

func (a *sshArgs) register(fs *flag.FlagSet) {
	fs.StringVar(&a.listen, "git-ssh-listen", "", "the address Git over SSH listens on, such as :2222; empty leaves it off; it needs the Git transport")
	fs.StringVar(&a.hostKeyFile, "git-ssh-host-key-file", "", "the file that holds the private SSH host key of the server (several keys of different types, one after the other, are all presented): it must exist and must not be readable by every user of the machine; required with -git-ssh-listen")
	fs.StringVar(&a.publicAddress, "git-ssh-public-address", "", "the host people reach Git over SSH at, with a port when it is not 22, such as git.example.com or ssh.example.com:2222; a repository's SSH clone address is made of it, and with none no SSH address is shown; it is given to the server that answers the API, and is ignored by a server that serves Git with SSH off")
	fs.BoolVar(&a.generate, "git-ssh-generate-host-key", false, "for development, and only with a loopback -git-ssh-listen: make the host key file when it does not exist")
}

// offered is the public address of Git over SSH as clients are told it: none when this server serves Git itself and its SSH door is
// off. A server that serves only the API takes the word it was given.
func (a sshArgs) offered(g gitArgs) string {
	if g.listen != "" && a.listen == "" {
		return ""
	}
	return a.publicAddress
}

// validate refuses an SSH door that is on without the Git transport or a host key.
func (a sshArgs) validate(g gitArgs) error {
	if a.publicAddress != "" {
		if err := gitmodule.CheckSSHAddress(a.publicAddress); err != nil {
			return fmt.Errorf("server: -git-ssh-public-address %w", err)
		}
	}
	switch {
	case a.listen == "":
		return nil
	case g.listen == "" || g.root == "":
		return errSSHNeedsGit
	case a.hostKeyFile == "":
		return errSSHNeedsHostKey
	case a.generate && !loopbackAddress(a.listen):
		return errSSHGenerateNotLocal
	}
	return nil
}

// loopbackAddress says an address names the loopback interface by its number: a name, an empty host or a wildcard is not one.
func loopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// sshAccess is what the door asks of the identity part.
type sshAccess interface {
	SSHKeyOwnerOf(ctx context.Context, fingerprint string) (access.SSHKeyOwner, error)
	UsedSSHKey(ctx context.Context, owner access.SSHKeyOwner) error
	SSHPrincipal(ctx context.Context, owner access.SSHKeyOwner, org uuid.UUID) (api.Principal, error)
}

// sshKeyContext carries the SHA256 fingerprint of the key that signed in, for the record of a push.
type sshKeyContext struct{}

// sshHandler is the application side of the SSH listener: a key is a person, the person is a member of the Organization of the
// address, and the rest is the decision the smart HTTP door ends in (api.TransportResolver), the same Authorizer, the same Git.
type sshHandler struct {
	access sshAccess
	door   api.TransportResolver
	srv    *role.Server
	log    *slog.Logger
	// gate is the check of the storage at start: nothing is served over SSH until it is open, as nothing is served over HTTP.
	gate *verifyGate
}

func (h sshHandler) Authenticate(ctx context.Context, key ssh.PublicKey, _ netip.Addr) (gitssh.Identity, error) {
	owner, err := h.access.SSHKeyOwnerOf(ctx, ssh.FingerprintSHA256(key))
	if err != nil {
		return gitssh.Identity{}, err
	}
	return gitssh.Identity{Data: owner}, nil
}

func (h sshHandler) Used(ctx context.Context, id gitssh.Identity, _ netip.Addr) {
	owner, ok := id.Data.(access.SSHKeyOwner)
	if !ok {
		return
	}
	if err := h.access.UsedSSHKey(ctx, owner); err != nil {
		h.log.Warn("noting that an SSH key was used", "error", err)
	}
}

func (sshHandler) Greeting(id gitssh.Identity) string {
	return fmt.Sprintf("Hi! You are signed in to Launchway with the key %s. Shell access is not provided: use git clone and git push.", id.Fingerprint)
}

func (h sshHandler) Serve(ctx context.Context, s gitssh.Session, c gitssh.Command) int {
	owner, ok := s.Identity.Data.(access.SSHKeyOwner)
	if !ok {
		return 1
	}
	say := func(format string, a ...any) {
		if _, err := fmt.Fprintf(s.Err, "Launchway: "+format+"\n", a...); err != nil {
			h.log.Debug("ssh: telling the person", "error", err)
		}
	}
	if h.gate != nil && !h.gate.isOpen() {
		say("Storage not verified: the Git storage is being checked against the records, or failed its check, and serves nothing yet.")
		return 1
	}
	operation := api.TransportFetch
	if c.Service == gitssh.ReceivePack {
		operation = api.TransportReceive
	}
	protocol, err := role.CheckProtocol(c.Protocol)
	if err != nil {
		say("The GIT_PROTOCOL setting is not valid: it should be a list such as version=2.")
		return 1
	}
	call, err := h.door.ResolveNamed(c.Organization, c.Repository, operation, func(ctx context.Context, org uuid.UUID) (api.Principal, error) {
		who, perr := h.access.SSHPrincipal(ctx, owner, org)
		if errors.Is(perr, access.ErrSSHKeyUnknown) {
			// A key removed or ended since the connection signed in: the credential is refused, as a revoked token is.
			return who, fmt.Errorf("%w: %w", api.ErrUnauthenticated, perr)
		}
		return who, perr
	})
	if err != nil {
		say("The repository address is not one this server serves. It is organization/name.git.")
		return 1
	}
	ctx = context.WithValue(context.WithValue(ctx, transportCallKey{}, call), sshKeyContext{}, s.Identity.Fingerprint)
	return h.srv.ServeSSH(ctx, role.SSHRequest{Service: c.Service, Organization: call.Organization, Repository: call.Repository, Client: s.Remote,
		Protocol: protocol, In: s.In, Out: s.Out, Err: s.Err, Interrupt: s.Interrupt})
}

// startSSH serves Git over SSH on the listener the arguments name, until the stop it returns is called.
func startSSH(base context.Context, log *slog.Logger, clk clock.Clock, a sshArgs, srv *role.Server, handler any, gate *verifyGate) (func(context.Context) error, error) {
	if a.listen == "" {
		return func(context.Context) error { return nil }, nil
	}
	door, ok := handler.(api.TransportResolver)
	if !ok || a.access == nil {
		return nil, errSSHNeedsAccess
	}
	signers, err := gitssh.LoadHostKeys(a.hostKeyFile, a.generate)
	if err != nil {
		return nil, err
	}
	server, err := gitssh.New(gitssh.Config{HostKeys: signers, Handler: sshHandler{access: a.access, door: door, srv: srv, log: log, gate: gate}, Log: log, Clock: clk})
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(base, "tcp", a.listen)
	if err != nil {
		return nil, fmt.Errorf("git over SSH: listen on %s: %w", a.listen, err)
	}
	life, end := context.WithCancel(base)
	task := spawn.Go(life, "git ssh listener", func(ctx context.Context) error { return server.Serve(ctx, ln) })
	a.ready.set(server)
	log.LogAttrs(life, slog.LevelInfo, "Git over SSH listens", slog.String("address", ln.Addr().String()), slog.Any("host_keys", gitssh.Fingerprints(signers)))
	return func(ctx context.Context) error {
		// The listener stops taking connections and the ones running finish, until ctx ends; what is left is then cut.
		server.Close()
		waited := server.Wait(ctx)
		end()
		return errors.Join(waited, task.Wait(ctx), server.Wait(ctx))
	}, nil
}
