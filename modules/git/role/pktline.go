package role

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// maxPktLen is the longest packet Git's protocol allows, with its four length bytes.
const maxPktLen = 65520

// errMalformed is wrapped by every refusal of a request that is not the Git protocol.
var errMalformed = errors.New("role: the request is not a Git protocol request")

// errTooManyUpdates is a push whose list of refs is longer than the setting allows.
var errTooManyUpdates = errors.New("role: the push names more refs than the server reads")

// pktLen reads the four hex digits that start a packet. It returns -1 for anything that is not a length Git sends.
func pktLen(head []byte) int {
	if len(head) < 4 {
		return -1
	}
	n, err := strconv.ParseUint(string(head[:4]), 16, 32)
	if err != nil || (n >= 1 && n <= 3) || n > maxPktLen {
		return -1
	}
	return int(n)
}

// checkFirstPacket reads the first four bytes of a request body and checks that they are the length of a packet. It returns a
// reader that holds the four bytes again, followed by the rest.
func checkFirstPacket(r io.Reader) (io.Reader, error) {
	var head [4]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil {
		return nil, fmt.Errorf("%w: the body is empty or shorter than one packet header", errMalformed)
	}
	if pktLen(head[:n]) < 0 {
		return nil, fmt.Errorf("%w: the body does not start with a packet length", errMalformed)
	}
	return io.MultiReader(bytes.NewReader(head[:n]), r), nil
}

// pktScanner cuts a stream into packets as it arrives in pieces. A packet that straddles two pieces is held until it is whole,
// and no packet is longer than maxPktLen, so what it holds is bounded.
type pktScanner struct {
	buf []byte
	bad bool
}

// feed adds a piece and calls fn for each whole packet in it: a payload, or flush set for a flush packet. After a malformed
// length the scanner stops reading, and fn is not called again.
func (s *pktScanner) feed(p []byte, fn func(payload []byte, flush bool)) {
	if s.bad {
		return
	}
	s.buf = append(s.buf, p...)
	for len(s.buf) >= 4 {
		n := pktLen(s.buf)
		if n < 0 {
			s.bad, s.buf = true, nil
			return
		}
		if n == 0 {
			s.buf = s.buf[4:]
			fn(nil, true)
			continue
		}
		if len(s.buf) < n {
			return
		}
		fn(s.buf[4:n], false)
		s.buf = s.buf[n:]
	}
}

// A ref update is "<old id> <new id> <ref>", the ids being 40 hex digits (SHA-1) or 64 (SHA-256).
var commandPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64}) ([0-9a-f]{40}|[0-9a-f]{64}) (\S+)$`)

// pushRequest is the head of a push: the refs it moves and what the client asked of Git.
type pushRequest struct {
	updates []RefUpdate
	// reportStatus says the client asked for the status of each ref, which the notification is made from; sideband says the
	// status comes wrapped in sideband packets.
	reportStatus bool
	sideband     bool
	// head is the bytes read, to be given to Git again ahead of the rest of the body.
	head []byte
}

// readPushRequest reads the refs a push moves, from the start of a receive-pack request: packets up to the first flush, each
// "<old> <new> <ref>" with the client's capabilities after a NUL in the first, and "shallow <id>" lines. It reads no more than max
// bytes. The pack that follows is left unread.
func readPushRequest(r io.Reader, limit int64) (pushRequest, error) {
	var req pushRequest
	var raw bytes.Buffer
	first := true
	for {
		var head [4]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return req, fmt.Errorf("%w: the list of refs ends before its flush", errMalformed)
		}
		raw.Write(head[:])
		n := pktLen(head[:])
		if n < 0 {
			return req, fmt.Errorf("%w: a packet has no valid length", errMalformed)
		}
		if n == 0 {
			break
		}
		if int64(raw.Len())+int64(n) > limit {
			return req, errTooManyUpdates
		}
		payload := make([]byte, n-4)
		if _, err := io.ReadFull(r, payload); err != nil {
			return req, fmt.Errorf("%w: a packet is cut short", errMalformed)
		}
		raw.Write(payload)
		line := strings.TrimSuffix(string(payload), "\n")
		if first {
			line = req.readCapabilities(line)
		}
		if strings.HasPrefix(line, "shallow ") {
			continue
		}
		first = false
		m := commandPattern.FindStringSubmatch(line)
		if m == nil {
			return req, fmt.Errorf("%w: a ref update is not \"<old> <new> <ref>\"", errMalformed)
		}
		req.updates = append(req.updates, RefUpdate{Old: m[1], New: m[2], Ref: m[3]})
	}
	req.head = raw.Bytes()
	return req, nil
}

// readCapabilities reads what the client asked of Git, which follows a NUL in the first line, and returns the line without it.
func (req *pushRequest) readCapabilities(line string) string {
	i := strings.IndexByte(line, 0)
	if i < 0 {
		return line
	}
	for _, c := range strings.Fields(line[i+1:]) {
		switch c {
		case "report-status", "report-status-v2":
			req.reportStatus = true
		case "side-band-64k", "side-band":
			req.sideband = true
		}
	}
	return line[:i]
}

// report reads the status Git writes at the end of a push, as it is written: "unpack ok", then "ok <ref>" or "ng <ref> <why>" for
// each ref. It is the same stream the client reads, so what is reported here is what the client was told.
type report struct {
	sideband bool
	outer    pktScanner
	inner    pktScanner
	unpackOK bool
	ok       map[string]bool
}

func newReport(sideband bool) *report { return &report{sideband: sideband, ok: map[string]bool{}} }

// atBoundary says whether what has been read so far ended on a whole packet.
func (r *report) atBoundary() bool {
	if r.sideband {
		return !r.outer.bad && len(r.outer.buf) == 0
	}
	return false
}

func (r *report) write(p []byte) {
	if !r.sideband {
		r.inner.feed(p, r.line)
		return
	}
	r.outer.feed(p, func(payload []byte, flush bool) {
		// Band 1 carries the status; band 2 is progress and band 3 an error, neither of which is read here.
		if !flush && len(payload) > 1 && payload[0] == 1 {
			r.inner.feed(payload[1:], r.line)
		}
	})
}

func (r *report) line(payload []byte, flush bool) {
	if flush {
		return
	}
	text := strings.TrimSuffix(string(payload), "\n")
	switch {
	case text == "unpack ok":
		r.unpackOK = true
	case strings.HasPrefix(text, "ok "):
		r.ok[text[3:]] = true
	}
}

// applied returns the updates of the push that Git reported as done, in the order they were asked.
func (r *report) applied(asked []RefUpdate) []RefUpdate {
	if !r.unpackOK {
		return nil
	}
	var out []RefUpdate
	for _, u := range asked {
		if r.ok[u.Ref] {
			out = append(out, u)
		}
	}
	return out
}
