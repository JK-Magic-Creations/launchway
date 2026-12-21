package gitssh

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// Identity is who an authenticated connection is. Name is shown in the greeting and the logs, Fingerprint is the SHA256 fingerprint of
// the key that signed in (never the key), and Data is the Handler's own, which comes back with every command.
type Identity struct {
	Name        string
	Fingerprint string
	Data        any
}

// Session is the channel of one command.
type Session struct {
	Identity Identity
	Remote   netip.Addr
	In       io.Reader
	Out      io.Writer
	Err      io.Writer
	// Interrupt ends a read of In and a write of Out that are blocked on a client that has gone quiet. It does not block.
	Interrupt func()
}

// Handler is what the listener asks of the application.
type Handler interface {
	// Authenticate says who a public key is. Any error refuses the key; its text is logged, with the key's fingerprint and never the
	// key, and the client learns only that the key was refused.
	Authenticate(ctx context.Context, key ssh.PublicKey, remote netip.Addr) (Identity, error)
	// Used is called once a connection has authenticated, so that the use of a key is recorded only for a signature that was checked.
	Used(ctx context.Context, id Identity, remote netip.Addr)
	// Serve runs one command and returns its exit status. It writes what the person should read to s.Err.
	Serve(ctx context.Context, s Session, c Command) int
	// Greeting is what a login with no command is answered with.
	Greeting(id Identity) string
}

// User is the one user name a connection may use: the "git" of git@host:owner/name.git. Who the caller is comes from the key alone.
const User = "git"

// Config configures a Server. A zero limit is the default noted.
type Config struct {
	HostKeys []ssh.Signer
	Handler  Handler
	Log      *slog.Logger
	Clock    clock.Clock
	// MaxConns bounds the connections in all (256), MaxPerAddr those from one source address (20), MaxPerKey those of one key (10).
	MaxConns, MaxPerAddr, MaxPerKey int
	// LoginGrace is the time to complete the handshake and sign in (20 seconds).
	LoginGrace time.Duration
	// MaxAuthTries is how many keys a client may offer on one connection (6).
	MaxAuthTries int
	// FailLimit failed sign-ins from one address within FailWindow (10 in a minute) close its connections and refuse new ones for
	// BanFor (5 minutes).
	FailLimit          int
	FailWindow, BanFor time.Duration
	// ConnRate bounds the new connections from one source address within FailWindow (120): a flood of connections that never sign in
	// is refused at the door, before any key is looked up.
	ConnRate int
	// MaxLookups bounds the key lookups one connection may cause (12), and MaxSessions the sessions it may hold open at once (10).
	MaxLookups, MaxSessions int
	// IdleTimeout ends a connection that moves no bytes (10 minutes); MaxDuration ends any connection (6 hours).
	IdleTimeout, MaxDuration time.Duration
}

// Server is the listener.
type Server struct {
	c      Config
	mu     sync.Mutex
	conns  int
	byAddr map[string]int
	byKey  map[string]int
	fails  map[string]*failures
	rates  map[string][]time.Time
	tasks  map[uint64]*spawn.Task
	next   uint64
	ln     net.Listener
	wg     sync.WaitGroup
	done   chan struct{}
	once   sync.Once
}

type failures struct {
	times []time.Time
	until time.Time
}

// keyExchanges, ciphers, macs and signature algorithms are the modern ones only: no SHA-1, no CBC, no DSA.
func keyExchanges() []string {
	return []string{ssh.KeyExchangeMLKEM768X25519, ssh.KeyExchangeCurve25519, "curve25519-sha256@libssh.org", ssh.KeyExchangeECDHP256, ssh.KeyExchangeECDHP384, ssh.KeyExchangeECDHP521}
}

func ciphers() []string {
	return []string{ssh.CipherChaCha20Poly1305, ssh.CipherAES256GCM, ssh.CipherAES128GCM, ssh.CipherAES256CTR, ssh.CipherAES192CTR, ssh.CipherAES128CTR}
}

func macs() []string { return []string{ssh.HMACSHA256ETM, ssh.HMACSHA512ETM} }

func signatureAlgorithms() []string {
	return []string{ssh.KeyAlgoED25519, ssh.KeyAlgoSKED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoSKECDSA256,
		ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}
}

// ErrConfig is wrapped by the refusal of a Config.
var ErrConfig = errors.New("gitssh: the listener cannot be made")

// New makes a Server.
func New(c Config) (*Server, error) {
	if c.Handler == nil || len(c.HostKeys) == 0 || c.Clock == nil {
		return nil, errors.New("gitssh: a Handler, a host key and a Clock are required")
	}
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	for _, p := range []*int{&c.MaxConns, &c.MaxPerAddr, &c.MaxPerKey, &c.MaxAuthTries, &c.FailLimit, &c.ConnRate, &c.MaxLookups, &c.MaxSessions} {
		if *p < 0 {
			return nil, errors.New("gitssh: a limit cannot be negative")
		}
	}
	orInt(&c.MaxConns, 256)
	orInt(&c.MaxPerAddr, 20)
	orInt(&c.MaxPerKey, 10)
	orInt(&c.MaxAuthTries, 6)
	orInt(&c.FailLimit, 10)
	orInt(&c.ConnRate, 120)
	orInt(&c.MaxLookups, 12)
	orInt(&c.MaxSessions, 10)
	orTime(&c.LoginGrace, 20*time.Second)
	orTime(&c.FailWindow, time.Minute)
	orTime(&c.BanFor, 5*time.Minute)
	orTime(&c.IdleTimeout, 10*time.Minute)
	orTime(&c.MaxDuration, 6*time.Hour)
	s := &Server{c: c, tasks: map[uint64]*spawn.Task{}, byAddr: map[string]int{}, byKey: map[string]int{}, fails: map[string]*failures{}, rates: map[string][]time.Time{}, done: make(chan struct{})}
	return s, nil
}

// serverConfig is the configuration of one connection: the same for all but the count of the key lookups the connection may cause,
// which it keeps to itself, so that a client that asks over and over about keys is cut off by what it did and no one else.
func (s *Server) serverConfig(ctx context.Context) *ssh.ServerConfig {
	var lookups atomic.Int32
	sc := &ssh.ServerConfig{
		Config:                  ssh.Config{KeyExchanges: keyExchanges(), Ciphers: ciphers(), MACs: macs()},
		PublicKeyAuthAlgorithms: signatureAlgorithms(),
		MaxAuthTries:            s.c.MaxAuthTries,
		ServerVersion:           "SSH-2.0-Launchway",
	}
	sc.PublicKeyCallback = func(cm ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if int(lookups.Add(1)) > s.c.MaxLookups {
			s.c.Log.Info("ssh: key refused", "remote", addrOf(cm.RemoteAddr()).String(), "why", "too many key lookups on one connection")
			return nil, errRefused
		}
		return s.publicKey(ctx, cm, key)
	}
	for _, k := range s.c.HostKeys {
		sc.AddHostKey(k)
	}
	return sc
}

func orInt(p *int, def int) {
	if *p == 0 {
		*p = def
	}
}

func orTime(p *time.Duration, def time.Duration) {
	if *p == 0 {
		*p = def
	}
}

// Serve accepts connections on ln until Close is called or ctx ends, and returns nil after either. Each connection's context is a
// child of ctx.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	select {
	case <-s.done: // Close came before the listener was known to it, or just after: a listener Close already closed is closed, not a failure
		if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			return err
		}
		return nil
	default:
	}
	watch := spawn.Go(ctx, "git ssh listener shutdown", func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			s.Close()
		case <-s.done:
		}
		return nil
	})
	defer func() {
		s.Close()
		if err := watch.Wait(ctx); err != nil && ctx.Err() == nil {
			s.c.Log.Error("the SSH listener's watch ended badly", "error", err)
		}
	}()
	for {
		nc, err := ln.Accept()
		if err != nil {
			select {
			case <-s.done:
				return nil
			default:
			}
			if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
				continue
			}
			return err
		}
		s.start(ctx, nc)
	}
}

// start serves a connection as a task that is kept until it ends: the task of a connection that panicked is kept, so that Close says so.
func (s *Server) start(ctx context.Context, nc net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	s.wg.Add(1)
	s.tasks[id] = spawn.Go(ctx, "git ssh connection", func(ctx context.Context) error {
		defer s.wg.Done()
		s.handle(ctx, nc)
		s.forget(id)
		return nil
	})
}

func (s *Server) forget(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tasks, id)
}

// Close stops listening, waits for the connections to end (they end when the context given to Serve does, or when their clients
// leave) and reports any that ended badly.
func (s *Server) Close() {
	s.once.Do(func() {
		close(s.done)
		s.mu.Lock()
		if s.ln != nil {
			if err := s.ln.Close(); err != nil {
				s.c.Log.Debug("closing the SSH listener", "error", err)
			}
		}
		s.mu.Unlock()
	})
}

// Wait waits for every connection to end, and returns what a connection that panicked left.
func (s *Server) Wait(ctx context.Context) error {
	ended := spawn.Go(ctx, "git ssh connections wait", func(context.Context) error {
		s.wg.Wait()
		return nil
	})
	if err := ended.Wait(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	tasks := make([]*spawn.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, t)
	}
	s.mu.Unlock()
	var errs []error
	for _, t := range tasks {
		errs = append(errs, t.Wait(ctx))
	}
	return errors.Join(errs...)
}

// ErrNotAccepting is a listener that is not taking connections: Serve has not begun, or Close was called.
var ErrNotAccepting = errors.New("gitssh: the listener is not accepting connections")

// Ready says the listener is accepting connections. It reads the server's own state and opens no connection, so asking it as often as a
// readiness probe does is no sign-in attempt of anyone and counts against nobody's allowance. It does not say whether the listener has room
// for one more: a pod whose connections are all taken is busy, not broken, and a pod that went out of service for it would put its load on
// the others (the same readiness list covers the API and the HTTPS transport). A refusal for want of room is the connection's own, and the
// number of connections is the listener's to report as a metric.
func (s *Server) Ready() error {
	select {
	case <-s.done:
		return ErrNotAccepting
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ErrNotAccepting
	}
	return nil
}

// Addr is the address the listener is on, or nil before Serve.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}
