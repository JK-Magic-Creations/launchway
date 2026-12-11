// Package sink writes text to a stream and remembers the first write error, so a
// command can print freely and judge the result once at the end.
package sink

import (
	"fmt"
	"io"
)

// Sink wraps a writer.
type Sink struct {
	w   io.Writer
	err error
}

// New returns a sink that writes to w.
func New(w io.Writer) *Sink { return &Sink{w: w} }

// Println writes its arguments and a newline, unless an earlier write failed.
func (s *Sink) Println(a ...any) {
	if s.err == nil {
		_, s.err = fmt.Fprintln(s.w, a...)
	}
}

// Printf writes formatted text, unless an earlier write failed.
func (s *Sink) Printf(format string, a ...any) {
	if s.err == nil {
		_, s.err = fmt.Fprintf(s.w, format, a...)
	}
}

// Err returns the first write error, or nil.
func (s *Sink) Err() error { return s.err }
