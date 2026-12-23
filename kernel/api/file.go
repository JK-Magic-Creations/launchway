package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// A file is the answer of an operation of bytes that gives bytes (x-launchway-answer: bytes): a log, an artifact. The handler decides
// in its unit of work, as every handler does, and gives an opener; the server runs the opener once that unit has ended, so no
// transaction is open while bytes flow, and writes the answer itself: a media type of the small list the contract allows
// (contract.AnswerMedia), the length, nosniff (a header every answer has), and, for a file that is not text, an attachment disposition so
// a browser saves it and never shows it.

// ByteRange is what a request asked of a file in its Range header (RFC 9110, one range of bytes). Set is false when it asked for the whole
// file. A range of the form first-last has Last (inclusive) or -1 for "to the end"; a suffix, the last n bytes, has Suffix.
type ByteRange struct {
	Set    bool
	First  int64
	Last   int64
	Suffix int64
}

// Resolve says which bytes of a file of total bytes the range names: where they start and how many. ok is false for a range that starts
// at or after the end (a 416); a range that ends after the end is cut to it. Without a range it is the whole file.
func (r ByteRange) Resolve(total int64) (start, length int64, ok bool) {
	switch {
	case !r.Set:
		return 0, total, true
	case r.Suffix > 0:
		n := min(r.Suffix, total)
		return total - n, n, total > 0
	case r.First >= total:
		return 0, 0, false
	}
	last := total - 1
	if r.Last >= 0 {
		last = min(r.Last, last)
	}
	return r.First, last - r.First + 1, true
}

var rangePattern = regexp.MustCompile(`^bytes=(\d{1,18})?-(\d{1,18})?$`)

// parseRange reads a Range header. A header that is not one range of bytes (another unit, a list of ranges, a malformed one, a range whose
// end is before its start) is ignored, as RFC 9110 allows: the whole file is given.
func parseRange(h string) ByteRange {
	m := rangePattern.FindStringSubmatch(strings.TrimSpace(h))
	if m == nil || (m[1] == "" && m[2] == "") {
		return ByteRange{}
	}
	if m[1] == "" {
		n, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil || n == 0 {
			return ByteRange{}
		}
		return ByteRange{Set: true, Suffix: n}
	}
	first, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return ByteRange{}
	}
	last := int64(-1)
	if m[2] != "" {
		if last, err = strconv.ParseInt(m[2], 10, 64); err != nil || last < first {
			return ByteRange{}
		}
	}
	return ByteRange{Set: true, First: first, Last: last}
}

// FileInfo says what an opener opened: the media type, the name a download is saved as, how long the whole file is and which part of it
// the reader gives, and the few headers of the answer that are the module's own (the size of a log, whether it is complete).
type FileInfo struct {
	// Media is one of contract.AnswerMedia.
	Media string
	// Name, when set, makes the answer an attachment with this file name (a plain name: letters, digits, dot, dash, underscore).
	Name string
	// Total is how long the whole file is: Content-Range and the end of a range are decided by it.
	Total int64
	// Start and Length are the part the reader gives; for the whole file, 0 and Total.
	Start, Length int64
	// Headers are headers of the answer the contract declares for it, by name (X-Log-Size, X-Log-Complete): at most four, names of the
	// form X-..., values of plain visible characters.
	Headers map[string]string
}

// File is the answer of a handler of an operation of bytes: Open runs after the unit of the call has ended, and is given the range the
// request asked for. It returns the reader of the part to give and what it is, or an error that is the call's (not_found, conflict).
type File struct {
	Open func(ctx context.Context, want ByteRange) (io.ReadCloser, FileInfo, error)
}

// HandleOrgFile binds the handler of an operation of an Organization that answers with a file. The handler runs in the unit of its
// module, as HandleOrg's does, and the bytes move after the unit has ended.
func HandleOrgFile[In any](r *Registry, operationID string, fn func(ctx context.Context, call *OrgCall, in In) (File, error)) error {
	run := func(ctx context.Context, oc *OrgCall, body []byte, hasBody bool) (any, error) {
		in, err := decodeInput[In](body, hasBody)
		if err != nil {
			return nil, err
		}
		return fn(ctx, oc, in)
	}
	if err := bind[In, None](r, operationID, "organization", run); err != nil {
		return err
	}
	r.bindings[operationID].file = true
	return nil
}

// opened is a file that was opened and is to be written: the reader, what it is and the status of the answer.
type opened struct {
	rc     io.ReadCloser
	info   FileInfo
	status int
	// ranges says the operation answers parts, and within is the time of a slow file.
	ranges bool
	within time.Duration
}

// Close gives back what the file holds.
func (o *opened) Close() error {
	return o.rc.Close()
}

var (
	headerName   = regexp.MustCompile(`^X-[A-Za-z0-9-]{1,40}$`)
	attachmentRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	errBadFile   = errors.New("the handler of a file gave an answer the contract does not allow")
)

// maxFileHeader is how many extra headers an opener may set on a file.
const maxFileHeader = 4

// refusedInfo says what is wrong with what an opener said, or "": the media type is one the contract allows, the part is inside the file, and
// the name and the headers are plain.
func refusedInfo(info FileInfo) string {
	switch {
	case !containsString(contract.AnswerMedia(), info.Media):
		return "the media type " + info.Media
	case info.Total < 0 || info.Start < 0 || info.Length < 0 || info.Start+info.Length > info.Total:
		return "the part is not inside the file"
	case info.Name != "" && !attachmentRe.MatchString(info.Name):
		return "the name of the file"
	case len(info.Headers) > maxFileHeader:
		return "too many headers"
	}
	for name, value := range info.Headers {
		if !headerName.MatchString(name) || !safeHeader(value) {
			return "the header " + name
		}
	}
	return ""
}

// openFile runs the opener of a file under the request's context and checks what it says before any byte is written.
func (p *pipe) openFile(ctx context.Context, f File) (*opened, error) {
	rc, info, err := f.Open(ctx, parseRange(p.r.Header.Get("Range")))
	if err != nil {
		return nil, err
	}
	o := &opened{rc: rc, info: info, status: http.StatusOK, within: p.rt.bind.within}
	if why := refusedInfo(info); why != "" {
		return nil, internal().WithCause(errors.Join(errBadFile, errors.New(why), o.Close()))
	}
	_, o.ranges = p.rt.op.Responses[http.StatusPartialContent]
	// A part with bytes in it is a 206; an empty one (a read at the end of a growing file) is a 200 that holds nothing.
	if o.ranges && info.Length > 0 && (info.Start != 0 || info.Length != info.Total) {
		o.status = http.StatusPartialContent
	}
	return o, nil
}

// NotSatisfiable is the refusal of a range that starts at or after the end of a file of total bytes (416); the answer says how long the
// file is, in Content-Range.
func NotSatisfiable(total int64) *Error {
	e := NewError("range_not_satisfiable", "The file has no bytes at that place.")
	e.rangeTotal = total + 1
	return e
}

// sendFile writes the answer of a file: the headers, then the bytes of the part, then it closes the reader. Once the status is written
// nothing can change it, so a read that fails halfway ends the connection and the length the client was promised is never met.
func (s *Server) sendFile(w http.ResponseWriter, rq *reqState, o *opened) *response {
	defer func() {
		if err := o.Close(); err != nil {
			rq.writeFailed = true
		}
	}()
	h := w.Header()
	h.Set("X-Request-Id", rq.id)
	setFixedHeaders(h, rq, s.doc.ResponseHeaders())
	h.Set("Content-Type", o.info.Media)
	if o.info.Media == "text/plain" {
		h.Set("Content-Type", "text/plain; charset=utf-8")
	}
	if o.ranges {
		h.Set("Accept-Ranges", "bytes")
	}
	h.Set("Content-Length", strconv.FormatInt(o.info.Length, 10))
	if o.status == http.StatusPartialContent {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", o.info.Start, o.info.Start+o.info.Length-1, o.info.Total))
	}
	if o.info.Name != "" {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": o.info.Name}))
	}
	for name, value := range o.info.Headers {
		h.Set(name, value)
	}
	w.WriteHeader(o.status)
	resp := &response{status: o.status, streamed: true, sent: o.info.Length}
	if rq.method == http.MethodHead {
		return resp
	}
	n, err := s.copyFile(w, o)
	resp.sent = n
	if err != nil || n != o.info.Length {
		rq.writeFailed = true
	}
	return resp
}

// The writing of a file that may take longer than its route: each piece of it must be taken within pieceTime, about 50 KiB a
// second, and no route is given more than maxSlowFileTime.
const (
	piece           = 512 << 10
	pieceTime       = 10 * time.Second
	maxSlowFileTime = 10 * time.Minute
)

// HandleOrgSlowFile is HandleOrgFile for a file that is made when it is opened and may take longer to make and send than the time of
// its route's class: the route is given within instead, and the answer is written as long as the client keeps taking it.
func HandleOrgSlowFile[In any](r *Registry, operationID string, within time.Duration, fn func(ctx context.Context, call *OrgCall, in In) (File, error)) error {
	if within <= 0 || within > maxSlowFileTime {
		return fmt.Errorf("%w: operation %s asks %s for a slow file, and the server gives at most %s", ErrRegistry, operationID, within, maxSlowFileTime)
	}
	if err := HandleOrgFile(r, operationID, fn); err != nil {
		return err
	}
	r.bindings[operationID].within = within
	return nil
}

// copyFile writes the bytes of the part. A file with a time of its own moves the connection's time forward a piece at a time, so that
// a client that takes nothing is let go and one that takes slowly is served, to the end of that time.
func (s *Server) copyFile(w http.ResponseWriter, o *opened) (int64, error) {
	body := io.LimitReader(o.rc, o.info.Length)
	if o.within == 0 {
		return io.Copy(w, body)
	}
	rc := http.NewResponseController(w)
	end := s.cfg.Clock.Now().Add(o.within)
	var sent int64
	for sent < o.info.Length {
		deadline := s.cfg.Clock.Now().Add(pieceTime)
		if end.Before(deadline) {
			deadline = end
		}
		if err := rc.SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return sent, err
		}
		n, err := io.CopyN(w, body, piece)
		sent += n
		if errors.Is(err, io.EOF) {
			return sent, nil
		}
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}
