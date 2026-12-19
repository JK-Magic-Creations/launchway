package role

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestPktLenReadsOnlyWhatGitSends(t *testing.T) {
	for in, want := range map[string]int{"0000": 0, "0004": 4, "0006": 6, "fff0": 65520, "FFF0": 65520, "001e": 30, "0001": -1, "0002": -1, "0003": -1,
		"fff1": -1, "zzzz": -1, "+123": -1, "12": -1, "": -1, "00 4": -1} {
		if got := pktLen([]byte(in)); got != want {
			t.Errorf("pktLen(%q) = %d, want %d", in, got, want)
		}
	}
}

func commandPacket(oldID, newID, ref, caps string) string {
	line := oldID + " " + newID + " " + ref
	if caps != "" {
		line += "\x00" + caps
	}
	return pkt(line + "\n")
}

func TestThePushRequestIsReadUpToItsFlushAndTheRestIsLeftAlone(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	input := pkt("shallow "+a+"\n") + commandPacket(strings.Repeat("0", 40), a, "refs/heads/main", "report-status-v2 side-band-64k atomic agent=git/2") +
		commandPacket(a, b, "refs/tags/v1", "") + "0000" + "PACK-bytes-follow"
	r := bytes.NewReader([]byte(input))
	req, err := readPushRequest(r, 1<<20, formatSHA1)
	if err != nil {
		t.Fatal(err)
	}
	want := []RefUpdate{{Ref: "refs/heads/main", Old: strings.Repeat("0", 40), New: a}, {Ref: "refs/tags/v1", Old: a, New: b}}
	if len(req.updates) != 2 || req.updates[0] != want[0] || req.updates[1] != want[1] || len(req.shallow) != 1 {
		t.Fatalf("updates %+v, want %+v", req.updates, want)
	}
	if !req.reportStatus || !req.sideband {
		t.Fatalf("capabilities not read: %+v", req)
	}
	rest := new(bytes.Buffer)
	if _, err = rest.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if rest.String() != "PACK-bytes-follow" {
		t.Fatalf("what is left is %q", rest.String())
	}
	// Git is given the head in the server's own framing, with only the capabilities the server understands.
	wantHead := pkt("shallow "+a) + pkt(strings.Repeat("0", 40)+" "+a+" refs/heads/main\x00report-status-v2 side-band-64k atomic") +
		pkt(a+" "+b+" refs/tags/v1") + "0000"
	if got := string(req.encode()); got != wantHead {
		t.Fatalf("the head sent to Git is\n%q\nwant\n%q", got, wantHead)
	}
}

func TestAPushRequestThatIsNotCommandsOrTooLongIsRefused(t *testing.T) {
	a := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		in  string
		max int64
		is  error
	}{
		"no flush":            {commandPacket(a, a, "refs/heads/x", "report-status"), 1 << 20, errMalformed},
		"a bad length":        {"zzzz", 1 << 20, errMalformed},
		"a cut packet":        {"0020abc", 1 << 20, errMalformed},
		"not a command":       {pkt("hello world\n") + "0000", 1 << 20, errMalformed},
		"a short id":          {pkt("abc def refs/heads/x\n") + "0000", 1 << 20, errMalformed},
		"a signed push":       {pkt("push-cert\x00report-status\n") + "0000", 1 << 20, errMalformed},
		"too many commands":   {manyCommands(100, a) + "0000", 1000, errTooManyUpdates},
		"empty":               {"", 1 << 20, errMalformed},
		"a flush and no refs": {"", 0, errMalformed},
	} {
		if _, err := readPushRequest(strings.NewReader(tc.in), tc.max, formatSHA1); !errors.Is(err, tc.is) {
			t.Errorf("%s: got %v, want %v", name, err, tc.is)
		}
	}
	// A request that names no refs at all is a valid, empty push.
	if req, err := readPushRequest(strings.NewReader("0000"), 1<<20, formatSHA1); err != nil || len(req.updates) != 0 {
		t.Errorf("an empty push gave %+v, %v", req, err)
	}
}

// manyCommands is n commands, each for a ref of its own.
func manyCommands(n int, id string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(commandPacket(id, id, fmt.Sprintf("refs/heads/x%d", i), ""))
	}
	return b.String()
}

func TestANameThatGitWouldReadDifferentlyFromTheServerIsRefused(t *testing.T) {
	z, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	first := commandPacket(z, a, "refs/heads/ok", "report-status")
	for name, tc := range map[string]struct {
		in string
		is error
	}{
		// Git ends the name of any command at the first NUL and reads capabilities after it.
		"a NUL in the name of a later command":          {first + commandPacket(z, a, "refs/heads/protected\x00junk", "") + "0000", errEmbeddedNUL},
		"capabilities on a later command":               {first + commandPacket(z, a, "refs/heads/other", "report-status") + "0000", errEmbeddedNUL},
		"a NUL in the name of the first command":        {commandPacket(z, a, "refs/heads/protected\x00x", "report-status") + "0000", errCapability},
		"two NULs in the first command":                 {pkt(z+" "+a+" refs/heads/x\x00report-status\x00atomic\n") + "0000", errCapability},
		"a NUL in a shallow line":                       {pkt("shallow "+a+"\x00report-status\n") + first + "0000", errObjectID},
		"a name that is not a ref":                      {commandPacket(z, a, "HEAD", "report-status") + "0000", errRefName},
		"a name outside refs":                           {commandPacket(z, a, "heads/x", "report-status") + "0000", errRefName},
		"a name with a dot dot":                         {commandPacket(z, a, "refs/heads/a..b", "report-status") + "0000", errRefName},
		"a name with a space in it":                     {pkt(z+" "+a+" refs/heads/a b\x00report-status\n") + "0000", errRefName},
		"a name ending in lock":                         {commandPacket(z, a, "refs/heads/x.lock", "report-status") + "0000", errRefName},
		"a name with a control character":               {commandPacket(z, a, "refs/heads/a\x01b", "report-status") + "0000", errRefName},
		"a name with a newline inside":                  {pkt(z+" "+a+" refs/heads/a\nb\x00report-status\n") + "0000", errRefName},
		"a ref named twice":                             {first + commandPacket(a, z, "refs/heads/ok", "") + "0000", errDuplicateRef},
		"an upper-case id":                              {commandPacket(z, strings.Repeat("A", 40), "refs/heads/x", "report-status") + "0000", errObjectID},
		"a SHA-256 id for a SHA-1 repository":           {commandPacket(strings.Repeat("0", 64), strings.Repeat("a", 64), "refs/heads/x", "report-status") + "0000", errMalformed},
		"an id with a non-hex digit":                    {commandPacket(z, strings.Repeat("g", 40), "refs/heads/x", "report-status") + "0000", errObjectID},
		"an object format that is not the repository's": {commandPacket(z, a, "refs/heads/x", "report-status object-format=sha256") + "0000", errCapability},
		"a control character in a capability":           {commandPacket(z, a, "refs/heads/x", "report-status a\tb") + "0000", errCapability},
	} {
		if _, err := readPushRequest(strings.NewReader(tc.in), 1<<20, formatSHA1); !errors.Is(err, tc.is) {
			t.Errorf("%s: got %v, want %v", name, err, tc.is)
		}
	}
	// The same ids in the other format are read.
	z64, a64 := strings.Repeat("0", 64), strings.Repeat("a", 64)
	req, err := readPushRequest(strings.NewReader(commandPacket(z64, a64, "refs/heads/x", "report-status object-format=sha256")+"0000"), 1<<20, formatSHA256)
	if err != nil || len(req.updates) != 1 || req.updates[0].New != a64 {
		t.Errorf("a SHA-256 push was read as %+v, %v", req, err)
	}
}

func TestOnlySideBand64kMeansSidebandAndOnlyKnownCapabilitiesArePassedOn(t *testing.T) {
	z, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	for _, tc := range []struct {
		caps     string
		sideband bool
		status   bool
		passed   string
	}{
		{"report-status side-band-64k", true, true, "report-status side-band-64k"},
		{"report-status side-band", false, true, "report-status"},
		{"report-status-v2 side-band-64k-x", false, true, "report-status-v2"},
		{"report-status  side-band-64k  agent=x push-options session-id=abc ofs-delta", true, true, "report-status side-band-64k"},
		{"report-status atomic quiet object-format=sha1", false, true, "report-status atomic quiet object-format=sha1"},
		{"side-band-64k", true, false, "side-band-64k"},
		{"report-statusX", false, false, ""},
		{"report-status=1", false, false, ""},
	} {
		req, err := readPushRequest(strings.NewReader(commandPacket(z, a, "refs/heads/x", tc.caps)+"0000"), 1<<20, formatSHA1)
		if err != nil {
			t.Errorf("%q: %v", tc.caps, err)
			continue
		}
		if req.sideband != tc.sideband || req.reportStatus != tc.status || strings.Join(req.capabilities, " ") != tc.passed {
			t.Errorf("%q: sideband %v status %v passed %q; want %v %v %q", tc.caps, req.sideband, req.reportStatus, strings.Join(req.capabilities, " "), tc.sideband, tc.status, tc.passed)
		}
	}
}

func TestRefNameRulesAgreeWithGitCheckRefFormat(t *testing.T) {
	h := newHarness(t)
	c := h.client("")
	for _, name := range []string{"refs/heads/main", "refs/heads/a/b", "refs/tags/v1.0", "refs/heads/a.b", "refs/heads/a.", "refs/a./b", "refs/heads/-x",
		"refs/heads/\u00e9", "refs/heads/a@b", "refs/heads/@", "refs/heads/a@{b", "refs/heads/.x", "refs/heads/x.lock", "refs/heads/x.lock/y",
		"refs/heads/a..b", "refs/heads//x", "refs/heads/x/", "/refs/heads/x", "refs/heads/x.", "refs/heads/a b", "refs/heads/a~b", "refs/heads/a^b",
		"refs/heads/a:b", "refs/heads/a?b", "refs/heads/a*b", "refs/heads/a[b", "refs/heads/a\\b", "refs", "HEAD", "@", "refs/heads/a\x7fb", "refs/heads/{a}"} {
		out, err := c.run(t.TempDir(), "check-ref-format", name)
		want := err == nil
		_ = out
		if got := validRefName(name); got != want {
			t.Errorf("validRefName(%q) = %v, git check-ref-format says %v", name, got, want)
		}
	}
}

func sideband(band byte, payload string) string {
	return pkt(string([]byte{band}) + payload)
}

func TestTheReportIsReadWithAndWithoutSidebandAndInAnyPieces(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	asked := []RefUpdate{{Ref: "refs/heads/one", Old: a, New: b}, {Ref: "refs/heads/two", Old: a, New: b}, {Ref: "refs/heads/three", Old: a, New: b}}
	status := pkt("unpack ok\n") + pkt("ok refs/heads/one\n") + pkt("ng refs/heads/two failed to lock\n") + pkt("ok refs/heads/three\n") + "0000"
	plain := status
	wrapped := sideband(2, "Resolving deltas\n") + sideband(1, status) + "0000"
	// The status split inside a packet of its own, and then wrapped in two sideband packets that cut the inner one.
	cut := len(status) / 2
	split := sideband(1, status[:cut]) + sideband(2, "progress\n") + sideband(1, status[cut:]) + "0000"
	for name, tc := range map[string]struct {
		sideband bool
		out      string
	}{"plain": {false, plain}, "sideband": {true, wrapped}, "sideband split mid-packet": {true, split}} {
		for _, piece := range []int{len(tc.out), 7, 1} {
			r := newReport(tc.sideband)
			for i := 0; i < len(tc.out); i += piece {
				r.write([]byte(tc.out[i:min(i+piece, len(tc.out))]))
			}
			res := r.result(asked)
			if len(res.Updates) != 2 || res.Updates[0].Ref != "refs/heads/one" || res.Updates[1].Ref != "refs/heads/three" {
				t.Errorf("%s (pieces of %d): applied %+v, want one and three", name, piece, res.Updates)
			}
			if len(res.Refused) != 1 || res.Refused[0].Ref != "refs/heads/two" || res.State != PushRefused {
				t.Errorf("%s (pieces of %d): refused %+v, state %v; want two and refused", name, piece, res.Refused, res.State)
			}
		}
	}
}

func TestAReportSaysProcessSuccessPerRefRefusalOrUnknownCommitState(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	asked := []RefUpdate{{Ref: "refs/heads/one", Old: a, New: b}, {Ref: "refs/heads/two", Old: a, New: b}}
	for name, tc := range map[string]struct {
		out     string
		state   PushState
		updated int
		refused int
		unknown int
	}{
		"every command acknowledged":         {pkt("unpack ok\n") + pkt("ok refs/heads/one\n") + pkt("ok refs/heads/two\n") + "0000", PushDone, 2, 0, 0},
		"every status but no terminal flush": {pkt("unpack ok\n") + pkt("ok refs/heads/one\n") + pkt("ok refs/heads/two\n"), PushUnknown, 2, 0, 0},
		"one ref refused":                    {pkt("unpack ok\n") + pkt("ok refs/heads/one\n") + pkt("ng refs/heads/two hook declined\n") + "0000", PushRefused, 1, 1, 0},
		"a pack that did not unpack":         {pkt("unpack index-pack abnormal exit\n") + pkt("ng refs/heads/one unpacker error\n") + "0000", PushRefused, 0, 2, 0},
		"a report cut after the first ref":   {pkt("unpack ok\n") + pkt("ok refs/heads/one\n"), PushUnknown, 1, 0, 1},
		"a report cut after the unpack line": {pkt("unpack ok\n"), PushUnknown, 0, 0, 2},
		"no report at all":                   {"", PushUnknown, 0, 0, 2},
		"garbage in place of a report":       {"this is not packets at all", PushUnknown, 0, 0, 2},
		"a refusal and then a cut":           {pkt("unpack ok\n") + pkt("ng refs/heads/one failed\n"), PushUnknown, 0, 1, 1},
	} {
		r := newReport(false)
		r.write([]byte(tc.out))
		res := r.result(asked)
		if res.State != tc.state || len(res.Updates) != tc.updated || len(res.Refused) != tc.refused || len(res.Unknown) != tc.unknown {
			t.Errorf("%s: state %v with %d updated, %d refused, %d unknown; want %v %d %d %d", name, res.State, len(res.Updates), len(res.Refused), len(res.Unknown),
				tc.state, tc.updated, tc.refused, tc.unknown)
		}
	}
}

func TestAnAcknowledgedNoOpDeletionIsACommandNotAConfirmedChange(t *testing.T) {
	// Git acknowledges deleting a ref that did not exist. Its "ok" line is an acknowledgment of this command, not evidence that a ref moved.
	u := RefUpdate{Ref: "refs/heads/already-gone", Old: zeroID, New: zeroID}
	r := newReport(false)
	r.write([]byte(pkt("unpack ok\n") + pkt("ok "+u.Ref+"\n") + "0000"))
	res := r.result([]RefUpdate{u})
	if res.State != PushDone || len(res.Updates) != 1 || res.Updates[0] != u {
		t.Fatalf("an acknowledged no-op deletion came to %+v, want the command acknowledged with a complete report", res)
	}
}

func TestTheFirstPacketOfAFetchIsChecked(t *testing.T) {
	for in, ok := range map[string]bool{"0014command=ls-refs\n": true, "0000": true, "0011want abc\n": true, "hello": false, "": false, "00": false, "0002": false} {
		r, err := checkFirstPacket(strings.NewReader(in))
		if (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if err == nil {
			var b bytes.Buffer
			if _, rerr := b.ReadFrom(r); rerr != nil {
				t.Errorf("%q: %v", in, rerr)
			}
			if b.String() != in {
				t.Errorf("%q came back as %q", in, b.String())
			}
		}
	}
}

func TestTheOperationsAndRefUpdatesSayWhatTheyAre(t *testing.T) {
	if Read.String() != "read" || Write.String() != "write" || Operation(0).String() != "unknown" {
		t.Error("an operation's name")
	}
	z, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	if !(RefUpdate{Old: z, New: a}).Created() || (RefUpdate{Old: a, New: a}).Created() || !(RefUpdate{Old: a, New: z}).Deleted() || (RefUpdate{}).Deleted() {
		t.Error("created and deleted")
	}
	if !(RefUpdate{Old: strings.Repeat("0", 64)}).Created() {
		t.Error("a zero SHA-256 id is not zero")
	}
	if got := sizeText(2 << 30); got != "2 GiB" {
		t.Errorf("sizeText = %q", got)
	}
	if got := sizeText(1500); got != "1500 bytes" {
		t.Errorf("sizeText = %q", got)
	}
}

// A push that names a ref that is not valid is refused naming that ref, so the person pushing sees which one it was, and a name cut
// at the end of the answer cannot be made long enough to fill it.
func TestAPushRefusedForARefNamesThatRef(t *testing.T) {
	z, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	for name, ref := range map[string]string{"a short one": "refs/heads/a..b", "a long one": "refs/heads/" + strings.Repeat("x", 400) + "..y"} {
		_, err := readPushRequest(strings.NewReader(commandPacket(z, a, ref, "report-status")+"0000"), 1<<20, formatSHA1)
		shown := refShown(err)
		if name == "a short one" && !strings.Contains(shown, strconv.Quote(ref)) {
			t.Errorf("%s: the refusal is %q and does not name %q", name, shown, ref)
		}
		if len(shown) > 200 {
			t.Errorf("%s: the refusal names the ref in %d bytes", name, len(shown))
		}
	}
}
