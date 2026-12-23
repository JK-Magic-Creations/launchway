package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"sync"
	"time"
)

// addressOfPeer is the key an address is counted under: "unknown" for none, an IPv6 address as its /64 (the smallest network a
// single customer is given, so that rotating through the addresses of one does not escape the limit), any other as itself. The
// address is the peer of the connection, or, only when the peer is one of Config.TrustedProxies, the one X-Forwarded-For names,
// read from the right past every trusted hop (kernel/forwarded).
func addressOfPeer(addr netip.Addr) string {
	if !addr.IsValid() {
		return "unknown"
	}
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

// flight counts the requests being served, so that the server sheds work it cannot do instead of queueing it: past the cap of
// the server, or of one Organization, a request is answered at once as unavailable with Retry-After.
type flight struct {
	mu        sync.Mutex
	global    int
	byOrg     map[string]int
	maxGlobal int
	maxOrg    int
	// freed is closed, and a new one made, each time a request counted against the server's cap ends.
	freed chan struct{}
}

func newFlight(maxGlobal, maxOrg int) *flight {
	return &flight{byOrg: map[string]int{}, maxGlobal: maxGlobal, maxOrg: maxOrg, freed: make(chan struct{})}
}

// enter counts a request against the cap of the server, and when org is not empty against the cap of the Organization as well.
// The release function undoes exactly what was counted, once.
func (f *flight) enter(org string) (release func(), ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if org == "" {
		if f.global >= f.maxGlobal {
			return func() {}, false
		}
		f.global++
		return f.once(func() {
			f.global--
			close(f.freed)
			f.freed = make(chan struct{})
		}), true
	}
	if f.byOrg[org] >= f.maxOrg {
		return func() {}, false
	}
	f.byOrg[org]++
	return f.once(func() {
		if f.byOrg[org]--; f.byOrg[org] <= 0 {
			delete(f.byOrg, org)
		}
	}), true
}

// room is closed when a place of the server is given back after this call. A refused request gives back no place of the
// server's, so one that waits does not wake itself.
func (f *flight) room() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.freed
}

func (f *flight) once(undo func()) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			undo()
		})
	}
}

// credentialFingerprint names what a request sent as a credential, in 16 hex digits of a hash (never the credential): the key by
// which refused credentials are counted, so that one client that keeps sending a bad one is told apart from the others behind
// the same address. Only the credential used is read: the Authorization header when there is one, else the other headers and
// of the cookies those the Authenticator names as credentials (all of them when it names none), so that a cookie beside a
// credential, which anybody may set or a proxy in front may change, makes it no other. A request with none has the fingerprint
// of nothing, and sent is false.
func credentialFingerprint(r *http.Request, cookies []string) (fingerprint string, sent bool) {
	h := sha256.New()
	add := func(name, v string) {
		sent = true
		_, _ = h.Write([]byte(name + "\x00" + v + "\x00"))
	}
	for _, v := range r.Header.Values("Authorization") {
		add("Authorization", v)
	}
	if !sent {
		for _, name := range []string{"Proxy-Authorization", "X-Api-Key"} {
			for _, v := range r.Header.Values(name) {
				add(name, v)
			}
		}
		if len(cookies) == 0 {
			for _, v := range r.Header.Values("Cookie") {
				add("Cookie", v)
			}
		}
		for _, c := range r.Cookies() {
			if slices.Contains(cookies, c.Name) {
				add(c.Name, c.Value)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), sent
}

// The most bytes of uploads (a member's operations of raw bytes, which the server keeps in its temporary directory while it
// answers) held at once, for the server and for one Organization.
const (
	maxUploadBytes                = 48 << 20
	maxUploadBytesPerOrganization = 32 << 20
)

// byteRoom counts the bytes of the uploads in progress, for the server and for each Organization.
type byteRoom struct {
	mu    sync.Mutex
	total int64
	byOrg map[string]int64
}

func newByteRoom() *byteRoom { return &byteRoom{byOrg: map[string]int64{}} }

// enter takes n bytes for the Organization, or says there is no room for them. What it returns gives them back, once.
func (r *byteRoom) enter(org string, n int64) (release func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.total+n > maxUploadBytes || r.byOrg[org]+n > maxUploadBytesPerOrganization {
		return func() {}, false
	}
	r.total += n
	r.byOrg[org] += n
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.total -= n
		if r.byOrg[org] -= n; r.byOrg[org] <= 0 {
			delete(r.byOrg, org)
		}
	}), true
}

// roomForUpload takes the room of a member's upload before its body is read, by the length it declares or, without one, the most
// its class allows. A Station's and a role server's bytes are bounded by the work they hold, not here.
func (p *pipe) roomForUpload(context.Context) *Error {
	op := p.rt.op
	if op.Body == nil || !op.Body.Raw || op.Credential == CredentialStation || op.Credential == CredentialRole || p.org.IsZero() {
		return nil
	}
	n := p.r.ContentLength
	if n < 0 {
		n = p.rt.class.MaxBodyBytes
	}
	// An empty body holds nothing, and a connection with no body to read must be given no time to read (setDeadlines).
	if n == 0 || n > p.rt.class.MaxBodyBytes {
		return nil // too large whatever the room: the body's step says so
	}
	release, ok := p.s.uploads.enter(p.org.ID().String(), n)
	if !ok {
		return NewError("unavailable", "Too many uploads are in progress. Try again in a moment.").WithRetryAfter(5)
	}
	p.rq.flight.add(release)
	p.holdsRoom = true
	return nil
}

// A body that holds room must keep coming: each uploadPiece of it within uploadPieceTime, about 50 KiB a second, and all of it
// within the time of its route, so that a sender who stalls does not keep others out.
const (
	uploadPiece     = 512 << 10
	uploadPieceTime = 10 * time.Second
)

// ending notes that a reader said it has nothing more.
type ending struct {
	io.Reader
	over bool
}

func (e *ending) Read(b []byte) (int, error) {
	n, err := e.Reader.Read(b)
	e.over = e.over || errors.Is(err, io.EOF)
	return n, err
}

// pieces copies the body, giving the sender of one that holds room a new time for each piece of it. No time is set once the body is
// in: the server then reads the connection to see whether the caller is still there, and a time set for that read would end the
// request while its handler runs.
func (p *pipe) pieces(ctx context.Context, dst io.Writer, body io.Reader) error {
	if !p.holdsRoom { // empty, or declared larger than the class allows
		_, err := io.Copy(dst, body)
		return err
	}
	end, bounded := ctx.Deadline()
	if bounded {
		end = end.Add(-p.rt.timeout / 4) // as setDeadlines gave the whole body
	}
	in := &ending{Reader: body}
	for got := int64(0); !in.over && (p.r.ContentLength < 0 || got < p.r.ContentLength); {
		if p.rq.readBy != nil {
			// The connection's deadline is in real time, whatever clock the server is given.
			next, ok := deadlineIn(ctx, uploadPieceTime)
			if ok && bounded && end.Before(next) {
				next = end
			}
			if err := p.rq.readBy(next); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
		}
		n, err := io.CopyN(dst, in, uploadPiece)
		got += n
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return err
		}
	}
	return nil
}

// spool is where an upload is kept: a file with no name, so that nothing of it outlives the server.
type spool struct {
	f      *os.File
	failed error
}

func (s *spool) Write(b []byte) (int, error) {
	n, err := s.f.Write(b)
	s.failed = errors.Join(s.failed, err)
	return n, err
}

// keep reads the body of an upload into a file, at most limit bytes and one more, and gives the handler's Upload: its size and the
// SHA-256 of what came in. The file is closed, and with that gone, when the request ends.
func (p *pipe) keep(ctx context.Context, body io.Reader, limit int64) *Error {
	unavailable := func(err error) *Error {
		return NewError("unavailable", "The upload could not be kept. Try again.").WithCause(err).WithRetryAfter(5)
	}
	f, err := os.CreateTemp("", "upload-*")
	if err != nil {
		return unavailable(err)
	}
	p.rq.flight.add(func() {
		if cerr := f.Close(); cerr != nil {
			p.s.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "close an upload", slog.Any("error", cerr))
		}
	})
	if err = os.Remove(f.Name()); err != nil {
		return unavailable(err)
	}
	out, sum := &spool{f: f}, sha256.New()
	var size counter
	err = p.pieces(ctx, io.MultiWriter(out, sum, &size), io.LimitReader(body, limit+1))
	switch {
	case out.failed != nil:
		return unavailable(out.failed)
	case err != nil:
		return unread(err)
	case int64(size) > limit:
		return NewError("payload_too_large", "The body is larger than this route allows.")
	}
	p.upload = &Upload{Size: int64(size), SHA256: hex.EncodeToString(sum.Sum(nil)), content: f}
	return nil
}

// counter counts the bytes written to it.
type counter int64

func (c *counter) Write(b []byte) (int, error) {
	*c += counter(len(b))
	return len(b), nil
}

// unread is the answer for a body that could not be read.
func unread(err error) *Error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return NewError("request_timeout", "The request was not sent in time.")
	}
	return badRequest("The body could not be read.", nil).WithCause(err)
}
