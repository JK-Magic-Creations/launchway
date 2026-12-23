package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// The kernel's numbers for the packet filter (linux/netfilter/nf_tables.h and nfnetlink.h), written here once more so that the test does not
// take them from what it tests.
const (
	batchBegin, batchEnd, nftables         = 0x10, 0x11, 10
	familyIPv4, familyIPv6                 = 2, 10
	newTable, newChain, newRule            = 0, 3, 6
	tableName                              = 1
	chainName, chainHook, chainPolicy      = 3, 4, 5
	hookNumber                             = 1
	ruleChain, ruleExpressions             = 2, 4
	exprName, exprData                     = 1, 2
	payloadBase, payloadOffset, payloadLen = 2, 3, 4
	networkHeader, transportHeader         = 1, 2
	metaSource, metaMark                   = 3, 3
	metaKey, ctKey                         = 2, 2
	cmpOp, cmpData, cmpEqual, cmpNotEqual  = 2, 3, 0, 1
	bitwiseMask, immediateData             = 4, 2
	dataValue, dataVerdict, verdictCode    = 1, 2, 1
	nestedFlag                             = 0x8000
)

// The filter of a family is one change of the kernel's, with the drops of the metadata addresses on the way out and, on the way in, a chain
// that drops all but localhost, answers and, for IPv6, the neighbours' questions and answers.
func TestTheFilterLetsNobodyConnectInAndNothingOutToTheMetadataAddresses(t *testing.T) {
	const (
		established = "ct 0; and 06000000; is not 00000000; accept" // the kernel's bits for established and related
		marks       = "out: put 776c0000; mark"
		marked      = "in: meta 3; is 776c0000; accept"
	)
	for name, c := range map[string]struct {
		family    byte
		addresses []string
		want      []string
	}{
		"IPv4": {familyIPv4, []string{"169.254.169.254", "168.63.129.16"}, []string{
			"table launchway",
			"chain out: hook 3, else accept",
			"out: network 16+4; is a9fea9fe; drop",
			"out: network 16+4; is a83f8110; meta 16; is 06; transport 2+2; is not 0035; drop",
			marks,
			"chain in: hook 1, else drop",
			"in: meta 6; is 6c6f00; accept",
			"in: " + established,
			marked,
		}},
		"IPv6": {familyIPv6, []string{"fd00:ec2::254"}, []string{
			"table launchway",
			"chain out: hook 3, else accept",
			"out: network 24+16; is fd000ec2000000000000000000000254; drop",
			marks,
			"chain in: hook 1, else drop",
			"in: meta 6; is 6c6f00; accept",
			"in: " + established,
			marked,
			"in: meta 16; is 3a; transport 0+1; is 87; accept",
			"in: meta 16; is 3a; transport 0+1; is 88; accept",
		}},
		"no address of the family": {familyIPv4, nil, []string{
			"table launchway",
			"chain out: hook 3, else accept",
			marks,
			"chain in: hook 1, else drop",
			"in: meta 6; is 6c6f00; accept",
			"in: " + established,
			marked,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var addresses []netip.Addr
			for _, a := range c.addresses {
				addresses = append(addresses, netip.MustParseAddr(a))
			}
			batch, answers, tracking := filterOf(c.family, addresses)
			got := inWords(t, c.family, batch)
			if !slices.Equal(got, c.want) || answers != len(c.want) {
				t.Errorf("%d answers for\n%s\nwant\n%s", answers, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
			if n := slices.Index(got, "in: "+established); int(tracking) != n+1 {
				t.Errorf("connection tracking is said to be needed by message %d, and is by %d", tracking, n+1)
			}
		})
	}
}

// Only the refusal of the rule that needs it is said to be a want of connection tracking.
func TestAKernelWithoutConnectionTrackingIsSaidToBeThat(t *testing.T) {
	for seq, says := range map[uint32]bool{6: true, 2: false} {
		err := named(&refusedMessage{seq: seq, err: syscall.ENOENT}, 6)
		if strings.Contains(logged(err), "no connection tracking for nftables (its module nft_ct)") != says || !errors.Is(err, syscall.ENOENT) {
			t.Errorf("a refusal of message %d: %v", seq, err)
		}
	}
	if err := named(nil, 6); err != nil {
		t.Errorf("no refusal: %v", err)
	}
}

// inWords says what a request to the packet filter asks for, a line for each message between its begin and its end, which must be there.
func inWords(t *testing.T, family byte, batch []byte) []string {
	t.Helper()
	messages, err := syscall.ParseNetlinkMessage(batch)
	if err != nil {
		t.Fatal(err)
	}
	last := len(messages) - 1
	if last < 1 || messages[0].Header.Type != batchBegin || messages[last].Header.Type != batchEnd {
		t.Fatalf("%d messages that are not one change", len(messages))
	}
	var out []string
	for _, m := range messages[1:last] {
		if m.Data[0] != family {
			t.Errorf("a message for family %d", m.Data[0])
		}
		a := attributes(m.Data[4:])
		switch m.Header.Type &^ (nftables << 8) {
		case newTable:
			out = append(out, "table "+word(a[tableName]))
		case newChain:
			out = append(out, fmt.Sprintf("chain %s: hook %d, else %s", word(a[chainName]),
				binary.BigEndian.Uint32(attributes(a[chainHook])[hookNumber]), verdictOf(a[chainPolicy])))
		case newRule:
			out = append(out, word(a[ruleChain])+": "+strings.Join(expressions(a[ruleExpressions]), "; "))
		default:
			t.Errorf("a message of kind %d", m.Header.Type)
		}
	}
	return out
}

// expressions are the parts of a rule, each on the one register the filter uses.
func expressions(list []byte) []string {
	var out []string
	each(list, func(_ uint16, element []byte) {
		e := attributes(element)
		data := attributes(e[exprData])
		n := func(kind uint16) uint32 { return binary.BigEndian.Uint32(data[kind]) }
		value := func(kind uint16) []byte { return attributes(data[kind])[dataValue] }
		switch name := word(e[exprName]); name {
		case "payload":
			base := map[uint32]string{networkHeader: "network", transportHeader: "transport"}[n(payloadBase)]
			out = append(out, fmt.Sprintf("%s %d+%d", base, n(payloadOffset), n(payloadLen)))
		case "meta":
			if data[metaSource] != nil && n(metaKey) == metaMark {
				out = append(out, "mark")
				return
			}
			out = append(out, fmt.Sprintf("meta %d", n(metaKey)))
		case "ct":
			out = append(out, fmt.Sprintf("ct %d", n(ctKey)))
		case "bitwise":
			out = append(out, fmt.Sprintf("and %x", ownOrder(value(bitwiseMask))))
		case "cmp":
			is := map[uint32]string{cmpEqual: "is", cmpNotEqual: "is not"}[n(cmpOp)]
			out = append(out, fmt.Sprintf("%s %x", is, value(cmpData)))
		case "immediate":
			if v := value(immediateData); v != nil {
				out = append(out, fmt.Sprintf("put %x", ownOrder(v)))
				return
			}
			out = append(out, verdictOf(attributes(attributes(data[immediateData])[dataVerdict])[verdictCode]))
		default:
			out = append(out, "unknown "+name)
		}
	})
	return out
}

// ownOrder says a number in the kernel's own byte order as the little-endian one.
func ownOrder(raw []byte) []byte {
	return binary.LittleEndian.AppendUint32(nil, binary.NativeEndian.Uint32(raw))
}

func verdictOf(code []byte) string {
	return map[uint32]string{0: "drop", 1: "accept"}[binary.BigEndian.Uint32(code)]
}

func word(raw []byte) string { return string(bytes.TrimSuffix(raw, []byte{0})) }

// attributes are netlink attributes by their kind.
func attributes(raw []byte) map[uint16][]byte {
	out := map[uint16][]byte{}
	each(raw, func(kind uint16, data []byte) { out[kind] = data })
	return out
}

func each(raw []byte, do func(kind uint16, data []byte)) {
	for len(raw) >= syscall.SizeofRtAttr {
		n := int(binary.NativeEndian.Uint16(raw))
		do(binary.NativeEndian.Uint16(raw[2:])&^nestedFlag, raw[syscall.SizeofRtAttr:n])
		raw = raw[min(len(raw), (n+3)&^3):]
	}
}
