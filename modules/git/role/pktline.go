package role

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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
		return nil, readFailed(err, "the body is empty or shorter than one packet header")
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

// Errors of reading a push's list of refs. Each is returned wrapped with errMalformed (see malformed).
var (
	// errRefName is a ref name that Git would read differently, or not at all.
	errRefName = errors.New("role: a ref name is not valid")
	// errObjectID is an object id that is not one of the repository's format.
	errObjectID = errors.New("role: an object id is not valid for this repository")
	// errDuplicateRef is a ref named by two of a push's commands.
	errDuplicateRef = errors.New("role: a ref is named twice")
	// errEmbeddedNUL is a NUL where only the first command's capabilities may follow one.
	errEmbeddedNUL = errors.New("role: a NUL byte outside the capabilities of the first command")
	// errCapability is a capability the client sent that cannot be read, or asks for what this repository is not.
	errCapability = errors.New("role: the capabilities cannot be read")
)

// malformed is a reason a request is not the protocol, which is also errMalformed.
func malformed(reason error, detail string) error {
	if detail == "" {
		return fmt.Errorf("%w: %w", errMalformed, reason)
	}
	return fmt.Errorf("%w: %w: %s", errMalformed, reason, detail)
}

// refNameError is a push that names a ref which is not valid. It is errMalformed and errRefName, and it holds the name so the
// refusal can say which ref it is: a push is never refused without saying which ref.
type refNameError struct{ ref string }

func (*refNameError) Error() string {
	return errMalformed.Error() + ": " + errRefName.Error()
}

// Is makes the error both errMalformed and errRefName.
func (*refNameError) Is(target error) bool { return target == errMalformed || target == errRefName }

// maxCapabilities is the most capabilities a push may list.
const maxCapabilities = 32

// pushRequest is the head of a push: the refs it moves and what the client asked of Git. It is what the server read, checked, and
// will send Git again in its own framing (see encode): Git is never given the bytes of the request's head, only these.
type pushRequest struct {
	format  objectFormat
	updates []RefUpdate
	shallow []string
	// reportStatus says the client asked for the status of each ref, which the notice is made from. sideband says the status comes
	// wrapped in sideband packets, which Git does only for side-band-64k.
	reportStatus bool
	sideband     bool
	// atomic says the client asked that the refs move all together or not at all.
	atomic bool
	// capabilities are the ones the server passes on, in the order it passes them: the rest are not given to Git.
	capabilities []string
}

// readPushRequest reads the refs a push moves, from the start of a receive-pack request: packets up to the first flush, each
// "<old> <new> <ref>" with the client's capabilities after a NUL in the first, and "shallow <id>" lines. It reads no more than
// limit bytes. The pack that follows is left unread.
//
// Git ends a ref name at the first NUL of any command's packet, and reads capabilities after it, so a name that this reader took
// whole and Git cut short would be judged as one ref and updated as another. A NUL is accepted only in the first command, after
// the name, and every name and id is checked against the rules Git applies, in the repository's own object format.
func readPushRequest(r io.Reader, limit int64, f objectFormat) (pushRequest, error) {
	req := pushRequest{format: f}
	seen := map[string]bool{}
	var read int64
	for {
		payload, flush, err := readPacket(r, &read, limit)
		if err != nil {
			return req, err
		}
		if flush {
			return req, nil
		}
		if err = req.addLine(strings.TrimSuffix(string(payload), "\n"), seen); err != nil {
			return req, err
		}
	}
}

// readPacket reads one packet, adding what it read to *read, which is held to limit.
func readPacket(r io.Reader, read *int64, limit int64) (payload []byte, flush bool, err error) {
	var head [4]byte
	if _, err = io.ReadFull(r, head[:]); err != nil {
		return nil, false, readFailed(err, "the list of refs ends before its flush")
	}
	n := pktLen(head[:])
	if n < 0 {
		return nil, false, fmt.Errorf("%w: a packet has no valid length", errMalformed)
	}
	if *read += int64(n); *read > limit {
		return nil, false, errTooManyUpdates
	}
	if n == 0 {
		return nil, true, nil
	}
	payload = make([]byte, n-4)
	if _, err = io.ReadFull(r, payload); err != nil {
		return nil, false, readFailed(err, "a packet is cut short")
	}
	return payload, false, nil
}

// readFailed is the error of a read that did not give a packet: a body that ended is a request that is not the protocol, and
// any other failure (a deadline, a limit, a gzip stream that is not valid) is passed on as it is, so that the reason is not lost.
func readFailed(err error, what string) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %s", errMalformed, what)
	}
	return err
}

// addLine reads one line of the head of a push.
func (req *pushRequest) addLine(line string, seen map[string]bool) error {
	if id, ok := strings.CutPrefix(line, "shallow "); ok {
		if !validObjectID(id, req.format) {
			return malformed(errObjectID, "")
		}
		req.shallow = append(req.shallow, id)
		return nil
	}
	name, caps, hasCaps := strings.Cut(line, "\x00")
	if hasCaps && len(req.updates) > 0 {
		return malformed(errEmbeddedNUL, "")
	}
	u, err := req.format.parseCommand(name)
	if err != nil {
		return err
	}
	if seen[u.Ref] {
		return malformed(errDuplicateRef, "")
	}
	seen[u.Ref] = true
	req.updates = append(req.updates, u)
	if hasCaps {
		return req.readCapabilities(caps)
	}
	return nil
}

// parseCommand reads "<old id> <new id> <ref name>" with the ids in this format and a name that is a valid ref under refs/.
func (f objectFormat) parseCommand(line string) (RefUpdate, error) {
	n := f.hexLen()
	if len(line) < 2*n+3 || line[n] != ' ' || line[2*n+1] != ' ' {
		return RefUpdate{}, fmt.Errorf("%w: a ref update is not \"<old> <new> <ref>\"", errMalformed)
	}
	u := RefUpdate{Old: line[:n], New: line[n+1 : 2*n+1], Ref: line[2*n+2:]}
	if !validObjectID(u.Old, f) || !validObjectID(u.New, f) {
		return RefUpdate{}, malformed(errObjectID, "")
	}
	if !strings.HasPrefix(u.Ref, "refs/") || !validRefName(u.Ref) {
		return RefUpdate{}, &refNameError{ref: u.Ref}
	}
	return u, nil
}

// readCapabilities reads what the client asked of Git, which follows the NUL of the first command. It follows the grammar of
// Git's receive-pack: capabilities are separated by single spaces and are a name, or name=value, and side-band-64k is the only
// sideband it uses. The server passes on the few it understands, and none of the rest.
func (req *pushRequest) readCapabilities(caps string) error {
	tokens := strings.Split(caps, " ")
	if len(tokens) > maxCapabilities {
		return malformed(errCapability, fmt.Sprintf("more than %d capabilities", maxCapabilities))
	}
	asked := map[string]bool{}
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		if err := req.readCapability(tok, asked); err != nil {
			return err
		}
	}
	req.reportStatus = asked["report-status"] || asked["report-status-v2"]
	req.sideband, req.atomic = asked["side-band-64k"], asked["atomic"]
	req.capabilities = nil
	for _, c := range []string{"report-status", "report-status-v2", "side-band-64k", "atomic", "quiet", "object-format=" + string(req.format)} {
		if asked[c] {
			req.capabilities = append(req.capabilities, c)
		}
	}
	return nil
}

// readCapability reads one capability into asked, the ones the server understands by their whole spelling.
func (req *pushRequest) readCapability(tok string, asked map[string]bool) error {
	for i := 0; i < len(tok); i++ {
		if tok[i] <= ' ' || tok[i] == 0x7f {
			return malformed(errCapability, "")
		}
	}
	name, value, _ := strings.Cut(tok, "=")
	switch {
	case tok == "report-status", tok == "report-status-v2", tok == "side-band-64k", tok == "atomic", tok == "quiet":
		asked[tok] = true
	case name == "object-format":
		if value != string(req.format) {
			return malformed(errCapability, fmt.Sprintf("the push is in object format %q and the repository is %q", value, string(req.format)))
		}
		asked[tok] = true
	}
	return nil
}

// encode is the head of the push as the server sends it to Git: the shallow lines, each command and the flush, framed by the
// server, with the capabilities after the first command's name.
func (req pushRequest) encode() []byte {
	var b bytes.Buffer
	put := func(line string) { fmt.Fprintf(&b, "%04x%s", len(line)+4, line) }
	for _, id := range req.shallow {
		put("shallow " + id)
	}
	for i, u := range req.updates {
		line := u.Old + " " + u.New + " " + u.Ref
		if i == 0 && len(req.capabilities) > 0 {
			line += "\x00" + strings.Join(req.capabilities, " ")
		}
		put(line)
	}
	b.WriteString("0000")
	return b.Bytes()
}

// report reads the status Git writes at the end of a push, as it is written: "unpack ok", then "ok <ref>" or "ng <ref> <why>" for
// each ref. It reads the same bytes Git sends the client, and reads them whether or not the client is still there to receive them.
type report struct {
	sideband bool
	outer    pktScanner
	inner    pktScanner
	// unpack is what Git said of the pack, the rest of its "unpack" line, and seen says it said anything.
	unpack string
	seen   bool
	ended  bool
	ok     map[string]bool
	ng     map[string]bool
	// why is what Git said of each ref it refused.
	why map[string]string
}

func newReport(sideband bool) *report {
	return &report{sideband: sideband, ok: map[string]bool{}, ng: map[string]bool{}, why: map[string]string{}}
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
		r.ended = true
		return
	}
	text := strings.TrimSuffix(string(payload), "\n")
	switch {
	case strings.HasPrefix(text, "unpack "):
		r.seen, r.unpack = true, text[len("unpack "):]
	case strings.HasPrefix(text, "ok "):
		r.ok[text[3:]] = true
	case strings.HasPrefix(text, "ng "):
		ref, why, _ := strings.Cut(text[3:], " ")
		r.ng[ref], r.why[ref] = true, clip(why)
	}
}

// result says what the report comes to for the commands the push asked Git to apply. Without an "unpack" line there is no report
// and every command is unknown. A pack that did not unpack refused every command. Otherwise "ok" acknowledges a command (which may
// have been a no-op) and "ng" refuses one; acknowledgment is not independent proof that a ref changed. The report is complete only
// with its terminal flush. Without that flush its state is unknown, even when every command has a status line.
func (r *report) result(asked []RefUpdate) PushResult {
	var res PushResult
	for _, u := range asked {
		switch {
		case !r.seen:
			res.Unknown = append(res.Unknown, u)
		case r.unpack != "ok":
			res.Refused = append(res.Refused, u)
		case r.ok[u.Ref]:
			res.Updates = append(res.Updates, u)
		case r.ng[u.Ref]:
			res.Refused = append(res.Refused, u)
		default:
			res.Unknown = append(res.Unknown, u)
		}
	}
	switch {
	case !r.seen || !r.ended:
		res.State = PushUnknown
	case len(res.Unknown) > 0:
		res.State = PushUnknown
	case len(res.Refused) > 0:
		res.State = PushRefused
	default:
		res.State = PushDone
	}
	return res
}
