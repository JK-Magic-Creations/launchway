package cli

import (
	"context"
	"io"
	"log/slog"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
)

// The exit codes.
const (
	exitOK       = 0
	exitRefused  = 1
	exitUsage    = 2
	exitFailure  = 3
	exitNotFound = 4
)

// plain is a slog.Handler that writes one line for a person: "launchway: message", the error after a colon and the other attributes as
// name=value. It writes no time and no level, and it turns every control character into a space, so text that came from a server
// cannot move the cursor or clear the screen.
type plain struct {
	w     io.Writer
	attrs []slog.Attr
}

func (plain) Enabled(context.Context, slog.Level) bool { return true }

func (p plain) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString("launchway: ")
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		if a.Key == "error" {
			b.WriteString(": ")
			b.WriteString(a.Value.String())
			return true
		}
		b.WriteString(" ")
		b.WriteString(a.Key)
		b.WriteString("=")
		b.WriteString(a.Value.String())
		return true
	}
	for _, a := range p.attrs {
		add(a)
	}
	r.Attrs(add)
	line := strings.Map(func(c rune) rune {
		if c == '\n' || c == '\t' || faces.UnsafeRune(c) {
			return ' '
		}
		return c
	}, b.String())
	_, err := io.WriteString(p.w, line+"\n")
	return err
}

func (p plain) WithAttrs(attrs []slog.Attr) slog.Handler {
	return plain{w: p.w, attrs: append(append([]slog.Attr(nil), p.attrs...), attrs...)}
}

func (p plain) WithGroup(string) slog.Handler { return p }

// reporter writes the program's messages to a writer, through the server's scrubber, so no credential is ever written.
func reporter(w io.Writer) *slog.Logger { return slog.New(observe.Scrub(plain{w: w})) }

// capture keeps the message of the last record, so a text can be run through the scrubber.
type capture struct{ text *string }

func (capture) Enabled(context.Context, slog.Level) bool { return true }

func (c capture) Handle(_ context.Context, r slog.Record) error {
	*c.text = r.Message
	return nil
}
func (c capture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c capture) WithGroup(string) slog.Handler      { return c }

// scrubbed returns the text with every credential in it replaced, by the same rule the server's logs use.
func scrubbed(text string) string {
	var out string
	slog.New(observe.Scrub(capture{text: &out})).Info(text)
	return out
}
