package role

import (
	"bytes"
	"errors"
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
	body := "shallow " + a
	input := pkt(body+"\n") + commandPacket(strings.Repeat("0", 40), a, "refs/heads/main", "report-status-v2 side-band-64k atomic agent=git/2") +
		commandPacket(a, b, "refs/tags/v1", "") + "0000" + "PACK-bytes-follow"
	r := bytes.NewReader([]byte(input))
	req, err := readPushRequest(r, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	want := []RefUpdate{{Ref: "refs/heads/main", Old: strings.Repeat("0", 40), New: a}, {Ref: "refs/tags/v1", Old: a, New: b}}
	if len(req.updates) != 2 || req.updates[0] != want[0] || req.updates[1] != want[1] {
		t.Fatalf("updates %+v, want %+v", req.updates, want)
	}
	if !req.reportStatus || !req.sideband {
		t.Fatalf("capabilities not read: %+v", req)
	}
	rest := new(bytes.Buffer)
	if _, err = rest.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if rest.String() != "PACK-bytes-follow" || string(req.head)+rest.String() != input {
		t.Fatalf("what was read and what is left do not make the input: head %q rest %q", req.head, rest.String())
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
		"too many commands":   {strings.Repeat(commandPacket(a, a, "refs/heads/x", ""), 100) + "0000", 1000, errTooManyUpdates},
		"empty":               {"", 1 << 20, errMalformed},
		"a flush and no refs": {"", 0, errMalformed},
	} {
		if _, err := readPushRequest(strings.NewReader(tc.in), tc.max); !errors.Is(err, tc.is) {
			t.Errorf("%s: got %v, want %v", name, err, tc.is)
		}
	}
	// A request that names no refs at all is a valid, empty push.
	if req, err := readPushRequest(strings.NewReader("0000"), 1<<20); err != nil || len(req.updates) != 0 {
		t.Errorf("an empty push gave %+v, %v", req, err)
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
			got := r.applied(asked)
			if len(got) != 2 || got[0].Ref != "refs/heads/one" || got[1].Ref != "refs/heads/three" {
				t.Errorf("%s (pieces of %d): applied %+v, want one and three", name, piece, got)
			}
			if tc.sideband && !r.atBoundary() {
				t.Errorf("%s: the report does not end on a packet boundary", name)
			}
		}
	}
	// A push whose pack could not be unpacked applied nothing, whatever else the report says.
	r := newReport(false)
	r.write([]byte(pkt("unpack error\n") + pkt("ng refs/heads/one unpacker error\n") + "0000"))
	if got := r.applied(asked); len(got) != 0 {
		t.Errorf("a failed unpack applied %+v", got)
	}
	// Garbage stops the reading and never panics.
	r = newReport(true)
	r.write([]byte("garbage that is not packets"))
	r.write([]byte(sideband(1, pkt("unpack ok\n"))))
	if got := r.applied(asked); len(got) != 0 {
		t.Errorf("a stream that was not packets applied %+v", got)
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
