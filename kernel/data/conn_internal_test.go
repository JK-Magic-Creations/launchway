package data

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// closedPeer dials a Unix socket whose server sends last (if any) and closes its end, and returns the client's end
// once the server has closed.
func closedPeer(t *testing.T, last []byte) net.Conn {
	t.Helper()
	dir, err := os.MkdirTemp("", "conn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	path := filepath.Join(dir, "s")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	dial := keepLastWords(func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	})
	client, err := dial(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = server.Write(last); err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(server.Close(), ln.Close()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return client
}

// message is a message of the wire protocol: its kind, its length and its fields, each a kind byte and a text.
func message(kind byte, fields ...string) []byte {
	var body []byte
	for _, f := range fields {
		body = append(append(body, f...), 0)
	}
	body = append(body, 0)
	// The messages here are a few dozen bytes: the length fits the one byte it is written in.
	n := 4 + len(body)
	if n < 0 || n > 255 {
		return nil
	}
	return append([]byte{kind, 0, 0, 0, byte(n)}, body...)
}

func errorMessage(_ *testing.T, code string) []byte {
	notice := message('N', "SNOTICE", "C00000", "Ma notice first")
	return append(notice, message('E', "SFATAL", "VFATAL", "C"+code, "Mterminating connection", "Ddetail", "Hhint", "Xunknown")...)
}

// A write to a connection the server ended carries the server's reason, which classify then names; with no message
// from the server the error stays the plain broken pipe.
func TestAWriteToAnEndedConnectionKeepsTheServersReason(t *testing.T) {
	_, err := closedPeer(t, errorMessage(t, codeIdleInTx)).Write([]byte("Q"))
	var pgErr *pgconn.PgError
	if !errors.Is(err, syscall.EPIPE) || !errors.As(err, &pgErr) || pgErr.Code != codeIdleInTx {
		t.Fatalf("got %v", err)
	}
	if !errors.Is(classify(t.Context(), err), ErrIdleInTransaction) {
		t.Fatalf("classified as %v", classify(t.Context(), err))
	}
	_, err = closedPeer(t, nil).Write([]byte("Q"))
	if !errors.Is(err, syscall.EPIPE) || errors.As(err, &pgErr) {
		t.Fatalf("a broken pipe with no message: %v", err)
	}
	if _, err = closedPeer(t, []byte("not a message")).Write([]byte("Q")); !errors.Is(err, syscall.EPIPE) || errors.As(err, &pgErr) {
		t.Fatalf("a broken pipe after bytes that are no message: %v", err)
	}
}

// Only a whole error message is read as one.
func TestServerError(t *testing.T) {
	whole := errorMessage(t, "57P01")
	if e, err := serverError(whole); err != nil || e == nil || e.Code != "57P01" || e.Severity != "FATAL" || e.Detail != "detail" || e.Hint != "hint" {
		t.Fatalf("got %v %v", e, err)
	}
	for _, b := range [][]byte{nil, whole[:len(whole)-1], {'E', 0, 0, 0, 1}} {
		if e, err := serverError(b); e != nil || err != nil {
			t.Errorf("%q: %v %v", b, e, err)
		}
	}
	if e, err := serverError([]byte{'E', 0, 0, 0, 5, 'x'}); err == nil || e != nil {
		t.Errorf("a message that does not decode: %v %v", e, err)
	}
}
