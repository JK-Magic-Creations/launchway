package gitssh

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// addrOf is the address of the peer of a connection: the socket's, never anything the client wrote.
func addrOf(a net.Addr) netip.Addr {
	host, _, err := net.SplitHostPort(a.String())
	if err != nil {
		host = a.String()
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// sourceKey names a source for the limits that are kept by address: an IPv4 address, or the /64 network of an IPv6 one.
func sourceKey(a netip.Addr) string {
	if !a.IsValid() {
		return "unknown"
	}
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

// errRefused is all a client learns of a key that was not accepted.
var errRefused = errors.New("refused")

// identityKey is where the sign-in leaves who the connection is, in the permissions the handshake returns.
type identityKey struct{}

// admit applies the bound on connections and the ban of an address that keeps failing; the function it returns gives the place back.
func (s *Server) admit(src string) (func(), string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.c.Clock.Now()
	if f := s.fails[src]; f != nil && now.Before(f.until) {
		return nil, "too many failed sign-ins from this address; try again later"
	}
	rate := s.rates[src][:0]
	for _, t := range s.rates[src] {
		if now.Sub(t) < s.c.FailWindow {
			rate = append(rate, t)
		}
	}
	if len(rate) >= s.c.ConnRate {
		s.rates[src] = rate
		return nil, "too many connections from this address in a short time; try again in a minute"
	}
	s.rates[src] = append(rate, now)
	if len(s.rates) > 4096 { // addresses that went quiet are forgotten
		for a, ts := range s.rates {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= s.c.FailWindow {
				delete(s.rates, a)
			}
		}
	}
	if s.conns >= s.c.MaxConns {
		return nil, "this server has too many SSH connections; try again in a minute"
	}
	if s.byAddr[src] >= s.c.MaxPerAddr {
		return nil, "too many connections from this address"
	}
	s.conns++
	s.byAddr[src]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.conns--
		if s.byAddr[src]--; s.byAddr[src] <= 0 {
			delete(s.byAddr, src)
		}
	}, ""
}

// admitKey bounds the connections one key may hold at once.
func (s *Server) admitKey(fingerprint string) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey[fingerprint] >= s.c.MaxPerKey {
		return nil, false
	}
	s.byKey[fingerprint]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.byKey[fingerprint]--; s.byKey[fingerprint] <= 0 {
			delete(s.byKey, fingerprint)
		}
	}, true
}

// failed counts a connection that did not sign in; at the limit the address is refused for a while.
func (s *Server) failed(src string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.c.Clock.Now()
	f := s.fails[src]
	if f == nil {
		f = &failures{}
		s.fails[src] = f
	}
	keep := f.times[:0]
	for _, t := range f.times {
		if now.Sub(t) < s.c.FailWindow {
			keep = append(keep, t)
		}
	}
	f.times = append(keep, now)
	if len(f.times) >= s.c.FailLimit {
		f.until, f.times = now.Add(s.c.BanFor), nil
	}
	if len(s.fails) > 4096 { // addresses that went quiet are forgotten: no ban in force and no failure within the window
		for a, g := range s.fails {
			if now.After(g.until) && (len(g.times) == 0 || now.Sub(g.times[len(g.times)-1]) >= s.c.FailWindow) {
				delete(s.fails, a)
			}
		}
	}
}

// publicKey is the sign-in by a key: the handler says who it is. A refusal is logged with the fingerprint of the key and never the
// key, and says nothing to the client.
func (s *Server) publicKey(parent context.Context, cm ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
	remote := addrOf(cm.RemoteAddr())
	fp := ssh.FingerprintSHA256(key)
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	if cm.User() != User {
		s.c.Log.Info("ssh: key refused", "remote", remote.String(), "fingerprint", fp, "why", "the user name is not "+User)
		return nil, errRefused
	}
	if _, isCert := key.(*ssh.Certificate); isCert {
		s.c.Log.Info("ssh: key refused", "remote", remote.String(), "fingerprint", fp, "why", "certificates are not accepted")
		return nil, errRefused
	}
	id, err := s.c.Handler.Authenticate(ctx, key, remote)
	if err != nil {
		s.c.Log.Info("ssh: key refused", "remote", remote.String(), "fingerprint", fp, "why", err.Error())
		return nil, errRefused
	}
	id.Fingerprint = fp
	return &ssh.Permissions{ExtraData: map[any]any{identityKey{}: id}}, nil
}

// deadlineConn moves the connection's deadline with every transfer, so that only a connection that has gone quiet times out.
type deadlineConn struct {
	net.Conn
	s    *Server
	mu   sync.Mutex
	idle time.Duration // zero until the sign-in is over
}

func (d *deadlineConn) arm() {
	d.mu.Lock()
	idle := d.idle
	d.mu.Unlock()
	if idle > 0 {
		d.s.note("setting a deadline", d.SetDeadline(d.s.c.Clock.Now().Add(idle)))
	}
}

func (d *deadlineConn) Read(p []byte) (int, error)  { d.arm(); return d.Conn.Read(p) }
func (d *deadlineConn) Write(p []byte) (int, error) { d.arm(); return d.Conn.Write(p) }

// handle serves one connection from its handshake to its end.
func (s *Server) handle(parent context.Context, nc net.Conn) {
	remote := addrOf(nc.RemoteAddr())
	src := sourceKey(remote)
	release, why := s.admit(src)
	if release == nil {
		s.say(nc, "SSH-2.0-Launchway\r\n"+why+"\r\n")
		s.note("closing a refused connection", nc.Close())
		return
	}
	defer release()
	dc := &deadlineConn{Conn: nc, s: s}
	defer func() { s.note("closing a connection", dc.Close()) }()
	if err := nc.SetDeadline(s.c.Clock.Now().Add(s.c.LoginGrace)); err != nil {
		return
	}
	sconn, chans, reqs, err := ssh.NewServerConn(dc, s.serverConfig(parent))
	if err != nil {
		// A connection that ends before it has signed in counts against its address however it ended, a clean hang-up included: a
		// client that connects and leaves, over and over, costs this server a handshake each time.
		s.failed(src)
		s.c.Log.Debug("ssh: the sign-in did not complete", "remote", remote.String(), "error", err)
		return
	}
	id, known := Identity{}, false
	if sconn.Permissions != nil {
		id, known = sconn.Permissions.ExtraData[identityKey{}].(Identity)
	}
	if !known {
		s.c.Log.Error("ssh: a connection signed in without an identity", "remote", remote.String())
		s.note("closing a connection", sconn.Close())
		return
	}
	releaseKey, ok := s.admitKey(id.Fingerprint)
	if !ok {
		s.c.Log.Info("ssh: too many connections of one key", "remote", remote.String(), "fingerprint", id.Fingerprint)
		s.note("closing a connection", sconn.Close())
		return
	}
	defer releaseKey()
	dc.mu.Lock()
	dc.idle = s.c.IdleTimeout
	dc.mu.Unlock()
	if err = nc.SetDeadline(s.c.Clock.Now().Add(s.c.IdleTimeout)); err != nil {
		return
	}
	s.serveChannels(parent, sconn, chans, reqs, id, remote)
}

// serveChannels serves the channels of a signed-in connection, which lives until its clients leave, the server stops or its longest
// time passes.
func (s *Server) serveChannels(parent context.Context, sconn *ssh.ServerConn, chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request, id Identity, remote netip.Addr) {
	ctx, cancel := context.WithTimeout(parent, s.c.MaxDuration)
	defer cancel()
	closer := spawn.Go(ctx, "git ssh connection closer", func(ctx context.Context) error {
		select {
		case <-s.done:
		case <-ctx.Done():
		}
		return sconn.Close()
	})
	defer func() {
		cancel()
		if err := closer.Wait(ctx); err != nil && !errors.Is(err, net.ErrClosed) && ctx.Err() == nil {
			s.c.Log.Debug("closing a connection", "error", err)
		}
	}()
	s.c.Handler.Used(ctx, id, remote)
	discard := spawn.Go(ctx, "git ssh global requests", func(context.Context) error {
		ssh.DiscardRequests(reqs) // no global request is served: no port forwarding
		return nil
	})
	var wg sync.WaitGroup
	var open atomic.Int32
	tasks := make([]*spawn.Task, 0, 4)
	for nch := range chans {
		if nch.ChannelType() != "session" {
			s.note("rejecting a channel", nch.Reject(ssh.Prohibited, "only Git sessions are allowed"))
			continue
		}
		if int(open.Add(1)) > s.c.MaxSessions {
			open.Add(-1)
			s.note("rejecting a channel", nch.Reject(ssh.ResourceShortage, "too many sessions on this connection"))
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			open.Add(-1)
			continue
		}
		wg.Add(1)
		tasks = append(tasks, spawn.Go(ctx, "git ssh session", func(ctx context.Context) error {
			defer wg.Done()
			defer open.Add(-1)
			s.session(ctx, ch, creqs, id, remote)
			return nil
		}))
	}
	cancel()
	wg.Wait()
	for _, t := range append(tasks, discard) {
		if err := t.Wait(ctx); err != nil && ctx.Err() == nil {
			s.c.Log.Error("a connection's task ended badly", "error", err)
		}
	}
}

type execPayload struct{ Command string }
type envPayload struct{ Name, Value string }

// session answers the requests of one channel: the one GIT_PROTOCOL setting, one exec of a Git command, or a login with no command,
// which is greeted. A terminal, an agent, a display, a subsystem, a signal request or anything else is refused.
func (s *Server) session(ctx context.Context, ch ssh.Channel, reqs <-chan *ssh.Request, id Identity, remote netip.Addr) {
	defer func() { s.note("closing a channel", ch.Close()) }()
	protocol := ""
	for req := range reqs {
		switch req.Type {
		case "env":
			var e envPayload
			if ssh.Unmarshal(req.Payload, &e) == nil && e.Name == "GIT_PROTOCOL" && len(e.Value) <= maxProtocol && protocolText.MatchString(e.Value) {
				protocol = e.Value
				s.reply(req, true)
			} else {
				s.reply(req, false)
			}
		case "exec":
			var e execPayload
			if ssh.Unmarshal(req.Payload, &e) != nil {
				s.reply(req, false)
				continue
			}
			s.reply(req, true)
			s.exec(ctx, ch, e.Command, protocol, id, remote)
			return
		case "shell":
			s.reply(req, true)
			s.say(ch, strings.ReplaceAll(s.c.Handler.Greeting(id), "\n", "\r\n")+"\r\n")
			s.exit(ch, 0)
			return
		case "window-change", "signal":
			// harmless and unanswered
		default:
			if req.WantReply {
				s.reply(req, false)
			}
		}
	}
}

// exec runs one command of a session and ends it with its exit status.
func (s *Server) exec(ctx context.Context, ch ssh.Channel, line, protocol string, id Identity, remote netip.Addr) {
	cmd, err := ParseCommand(line)
	if err != nil {
		var refusal *CommandError
		reason := "the command is not accepted"
		if errors.As(err, &refusal) {
			reason = refusal.Reason
		}
		s.say(ch.Stderr(), fmt.Sprintf("Launchway: %s\n", reason))
		s.exit(ch, 1)
		return
	}
	cmd.Protocol = protocol
	status := s.c.Handler.Serve(ctx, Session{Identity: id, Remote: remote, In: ch, Out: ch, Err: ch.Stderr(), Interrupt: func() { s.note("interrupting a command", ch.Close()) }}, cmd)
	s.note("closing the write side of a channel", ch.CloseWrite())
	s.exit(ch, status)
}

func (s *Server) exit(ch ssh.Channel, status int) {
	if status < 0 || status > 255 {
		status = 1
	}
	_, err := ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(status)))
	s.note("sending an exit status", err)
}

// note logs an error of the wire that cannot be acted on (a client that left, a connection that was closed already) at the level of a
// detail: nothing of it is the person's to fix, and it is never the key.
func (s *Server) note(what string, err error) {
	if err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
		s.c.Log.Debug("ssh: "+what, "error", err)
	}
}

// say writes text to a client.
func (s *Server) say(w io.Writer, text string) {
	_, err := io.WriteString(w, text)
	s.note("writing to a client", err)
}

// reply answers a request of a client that asked for an answer.
func (s *Server) reply(req *ssh.Request, ok bool) {
	if req.WantReply {
		s.note("answering a request", req.Reply(ok, nil))
	}
}
