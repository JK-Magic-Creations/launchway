package git

import (
	"bytes"
)

// capture keeps the bytes written to it. Past limit, a capture that fails returns an error, which stops the command that writes to it,
// and one that does not fail drops the rest. Either way memory stays bounded.
type capture struct {
	limit int
	fail  bool
	buf   bytes.Buffer
}

// Write keeps p, or the part of it that fits.
func (c *capture) Write(p []byte) (int, error) {
	room := c.limit - c.buf.Len()
	if len(p) <= room {
		c.buf.Write(p)
		return len(p), nil
	}
	if c.fail {
		return 0, ErrOutputTooLarge
	}
	c.buf.Write(p[:max(room, 0)])
	return len(p), nil
}
