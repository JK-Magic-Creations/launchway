package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"strings"
)

// Redacted is what a secret is replaced with in a log line.
const Redacted = "[redacted]"

// hiddenShape is the shape of the text of a credential the platform makes: "lw", a letter for its kind, an underscore and what
// follows (an API token, a person's recovery code, an invitation), in either case. A host or recovery code ("lwc_") is typed, so it
// is also read with the spaces, tabs and dashes between its groups of four: up to 96 characters of it, which holds the longest.
// Anything that has the shape is a secret, wherever it was written.
const hiddenShape = `(?i)(?:lwc_(?:[ \t-]?[a-z0-9_]){8,96}|lw[a-z]_[a-z0-9_-]{8,})`

// secretName says whether an attribute of the name given carries a credential whatever its value: it is one of the names of the headers that hold one.
func secretName(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	return false
}

// scrubber is a slog.Handler that hides every secret from the lines the handler it wraps writes.
type scrubber struct {
	next slog.Handler
	re   *regexp.Regexp
}

// Scrub wraps a handler so that no line it writes holds a credential: the value of an attribute named authorization, cookie or
// set-cookie is replaced by Redacted, and so is any text in any value (and in the message) that looks like the text of one of the
// platform's credentials, inside groups as well. It is the last step before a line leaves the process, so a place that logs a request's
// header or an error that quotes a token cannot show it.
func Scrub(h slog.Handler) slog.Handler {
	return &scrubber{next: h, re: regexp.MustCompile(hiddenShape)}
}

func (s *scrubber) Enabled(ctx context.Context, l slog.Level) bool { return s.next.Enabled(ctx, l) }

func (s *scrubber) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, s.re.ReplaceAllString(r.Message, Redacted), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(s.attr(a))
		return true
	})
	return s.next.Handle(ctx, clean)
}

func (s *scrubber) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = s.attr(a)
	}
	return &scrubber{next: s.next.WithAttrs(clean), re: s.re}
}

func (s *scrubber) WithGroup(name string) slog.Handler {
	return &scrubber{next: s.next.WithGroup(name), re: s.re}
}

// attr is the attribute with its secrets hidden.
func (s *scrubber) attr(a slog.Attr) slog.Attr {
	if secretName(a.Key) {
		return slog.String(a.Key, Redacted)
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, s.re.ReplaceAllString(v.String(), Redacted))
	case slog.KindGroup:
		group := v.Group()
		clean := make([]any, len(group))
		for i, g := range group {
			clean[i] = s.attr(g)
		}
		return slog.Group(a.Key, clean...)
	case slog.KindAny:
		// An error is written as its text, which may quote a credential, and so is a value that prints itself; any other value is not
		// text. An error is wrapped, so that its text is hidden when it is written and its chain is kept.
		switch t := v.Any().(type) {
		case http.Header:
			return slog.Any(a.Key, s.fields(t))
		case map[string][]string:
			return slog.Any(a.Key, s.fields(t))
		case map[string]string:
			clean := make(map[string]string, len(t))
			for k, e := range t {
				clean[k] = s.text(k, e)
			}
			return slog.Any(a.Key, clean)
		case error:
			return slog.Any(a.Key, hiddenError{err: t, re: s.re})
		}
		if text, found := s.printed(v.Any()); found {
			return slog.String(a.Key, text)
		}
	}
	return slog.Attr{Key: a.Key, Value: v}
}

// fields is a set of named lists of texts (the headers of a request, say) with the credentials in it hidden.
func (s *scrubber) fields(in map[string][]string) map[string][]string {
	clean := make(map[string][]string, len(in))
	for k, list := range in {
		out := make([]string, len(list))
		for i, e := range list {
			out[i] = s.text(k, e)
		}
		clean[k] = out
	}
	return clean
}

// text is the value of the field named, with a credential in it hidden.
func (s *scrubber) text(name, value string) string {
	if secretName(name) {
		return Redacted
	}
	return s.re.ReplaceAllString(value, Redacted)
}

// hiddenError is an error whose text has the credentials in it hidden when it is written. It unwraps to the error it wraps, so a
// handler that looks into the chain sees the same errors.
type hiddenError struct {
	err error
	re  *regexp.Regexp
}

func (e hiddenError) Error() string { return e.re.ReplaceAllString(e.err.Error(), Redacted) }

func (e hiddenError) Unwrap() error { return e.err }

// nilPointer says whether v is a nil pointer, whose String method may not be called: the handler writes such a value as it would
// without Scrub.
func nilPointer(v any) bool {
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}

// printed is the text of a value that holds a credential, as the value is written (its JSON when it marshals itself, else its text
// with the field names), with the credential hidden; and false when the value holds none, so the handler writes it as it would
// without Scrub, a structure as a structure.
func (s *scrubber) printed(v any) (string, bool) {
	if nilPointer(v) {
		return "", false
	}
	text := fmt.Sprintf("%+v", v)
	if m, ok := v.(json.Marshaler); ok {
		if b, err := m.MarshalJSON(); err == nil {
			text += " " + string(b)
		}
	}
	if !s.re.MatchString(text) {
		return "", false
	}
	return s.re.ReplaceAllString(text, Redacted), true
}
