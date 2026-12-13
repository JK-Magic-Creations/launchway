package data

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// lastWordsLimit bounds what is read from a connection the server has closed: its last messages are a few hundred
// bytes.
const lastWordsLimit = 64 << 10

// keepLastWords wraps the driver's dialer so that the reason a server gives when it ends a connection is not lost.
//
// When the server ends a session (the idle-in-transaction limit, for example) it sends an error message and closes
// its end. Over TCP the client's next write still succeeds, and the driver then reads the server's message. Over a
// Unix socket the next write fails at once with a broken pipe, and the driver reports the failed write: the server's
// message is still waiting to be read. The wrapped connection reads it then, and adds the server's error to the
// write's, so a connection ended by the server is classified the same on either transport. A broken pipe with no
// message from the server stays the plain write error it is.
func keepLastWords(dial pgconn.DialFunc) pgconn.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &lastWordsConn{Conn: c}, nil
	}
}

// lastWordsConn is a connection that reads the server's last message when a write finds the server gone.
type lastWordsConn struct {
	net.Conn
}

// Write writes to the connection; when the peer has closed it, the error also holds the server's last error message,
// if it sent one.
func (c *lastWordsConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if err == nil || !errors.Is(err, syscall.EPIPE) {
		return n, err
	}
	// The peer closed its end: what it sent before is still buffered, and a read returns it and then the end of
	// the stream, without waiting.
	rest, readErr := io.ReadAll(io.LimitReader(c.Conn, lastWordsLimit))
	if readErr != nil && len(rest) == 0 {
		return n, err
	}
	// Bytes that are not a whole message are no reason: the write's own error stands.
	if pgErr, decodeErr := serverError(rest); decodeErr == nil && pgErr != nil {
		return n, errors.Join(err, pgErr)
	}
	return n, err
}

// serverError is the first error message in what the server sent, nil when it sent none, or the error of a message
// that does not decode.
func serverError(b []byte) (*pgconn.PgError, error) {
	for len(b) >= 5 {
		kind := b[0]
		size := int(binary.BigEndian.Uint32(b[1:5]))
		if size < 4 || len(b) < 1+size {
			return nil, nil
		}
		body := b[5 : 1+size]
		if kind == 'E' {
			return errorFields(body)
		}
		b = b[1+size:]
	}
	return nil, nil
}

// errorFields reads the body of an error message: fields of one byte of kind and a text ended by a zero byte, the
// list ended by a zero byte.
func errorFields(body []byte) (*pgconn.PgError, error) {
	e := &pgconn.PgError{}
	for len(body) > 0 && body[0] != 0 {
		end := bytes.IndexByte(body[1:], 0)
		if end < 0 {
			return nil, errors.New("data: an error message from the server that does not decode")
		}
		value := string(body[1 : 1+end])
		switch body[0] {
		case 'S':
			e.Severity = value
		case 'V':
			e.SeverityUnlocalized = value
		case 'C':
			e.Code = value
		case 'M':
			e.Message = value
		case 'D':
			e.Detail = value
		case 'H':
			e.Hint = value
		}
		body = body[2+end:]
	}
	return e, nil
}
