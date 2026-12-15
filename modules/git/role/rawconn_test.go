package role

import (
	"bufio"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func itoa(n int) string { return strconv.Itoa(n) }

// rawConn is a connection to the test server that sends and reads bytes as the test says, the way a real client that stalls does.
type rawConn struct {
	c net.Conn
	r *bufio.Reader
}

func dialRaw(t *testing.T, h *harness) *rawConn {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", strings.TrimPrefix(h.http.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	rc := &rawConn{c: c, r: bufio.NewReader(c)}
	t.Cleanup(func() { closeQuietly(c) })
	return rc
}

// send writes a request line, headers and a body.
func (c *rawConn) send(t *testing.T, line string, header map[string]string, body []byte) {
	t.Helper()
	c.head(t, line, header)
	if _, err := c.c.Write(body); err != nil {
		t.Fatal(err)
	}
}

// head writes a request line and headers only.
func (c *rawConn) head(t *testing.T, line string, header map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(line + "\r\n")
	for k, v := range header {
		b.WriteString(k + ": " + v + "\r\n")
	}
	b.WriteString("\r\n")
	if _, err := c.c.Write([]byte(b.String())); err != nil {
		t.Fatal(err)
	}
}

func (c *rawConn) write(t *testing.T, p []byte) {
	t.Helper()
	if _, err := c.c.Write(p); err != nil {
		t.Fatal(err)
	}
}

func (c *rawConn) close(t *testing.T) {
	t.Helper()
	if err := c.c.Close(); err != nil {
		t.Fatal(err)
	}
}

// status reads the status line of the answer, within a time.
func (c *rawConn) status(t *testing.T, within time.Duration) (int, error) {
	t.Helper()
	if err := c.c.SetReadDeadline(time.Now().Add(within)); err != nil {
		t.Fatal(err)
	}
	line, err := c.r.ReadString('\n')
	if err != nil {
		return 0, err
	}
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0, net.InvalidAddrError(line)
	}
	n, err := strconv.Atoi(parts[1])
	return n, err
}

// closeQuietly closes a connection that a test may have closed already.
func closeQuietly(c net.Conn) {
	if err := c.Close(); err != nil {
		return
	}
}

// listen waits up to a time for the server to say anything, and says whether it did.
func (c *rawConn) listen(t *testing.T, within time.Duration) bool {
	t.Helper()
	if err := c.c.SetReadDeadline(time.Now().Add(within)); err != nil {
		t.Fatal(err)
	}
	var one [1]byte
	_, err := c.c.Read(one[:])
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	return true
}
