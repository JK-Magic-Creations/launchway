package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"golang.org/x/sys/unix"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// The packet filter of a holder's network, spoken to the kernel directly, for IPv4 and IPv6. In nft's words, for each:
//
//	table ip launchway {
//		chain out { type filter hook output priority 0; policy accept; ip daddr ADDRESS drop; ...; meta mark set OURS }
//		chain in  { type filter hook input priority 0; policy drop; iifname "lo" accept; ct state established,related accept; meta mark OURS accept }
//	}
//
// "out" keeps the step from the metadata addresses, whatever route or device a socket picks. "in" lets nobody outside open a connection to
// the step or its services, which reach each other on localhost, so that steps are kept apart also where the runtime's own firewall does not
// do it. An ICMP error about a connection of the step's is related to it. For IPv6 "in" also accepts the neighbour's question and answer,
// which are of no connection and without which nothing is sent.
//
// What a step sends to a multicast group or as a broadcast the kernel also gives back to the step's own listeners, as a packet that came in
// on the network's device and not on lo. It is known by the mark that "out" set on it. A packet from outside has no mark, whoever sent it and
// whatever it is addressed to: the kernel clears it when a packet passes into another network namespace.
//
// Only a socket of raw frames passes the filter, which needs a capability a step does not have.

const (
	filterName = "launchway"
	chainOut   = "out"
	chainIn    = "in"
	loopback   = "lo\x00"
	// Where the destination address is in the network header, the destination port in TCP's and the type in ICMPv6's.
	daddr4, daddr6, tcpDport, icmpType = 16, 24, 2, 0
	nested                             = unix.NLA_F_NESTED
	// The kernel's verdicts, and the bits of a connection's state in nft's "ct state".
	verdictDrop, verdictAccept     = 0, 1
	stateEstablished, stateRelated = 1 << 1, 1 << 2
	neighbourAsks, neighbourTells  = 135, 136
	// ours is the mark of what the step's own network namespace sent.
	ours = 0x6c77
)

func filterPackets(addresses []netip.Addr) error {
	for _, family := range []struct {
		number byte
		is     func(netip.Addr) bool
	}{{unix.NFPROTO_IPV4, netip.Addr.Is4}, {unix.NFPROTO_IPV6, netip.Addr.Is6}} {
		of := slices.DeleteFunc(slices.Clone(addresses), func(a netip.Addr) bool { return !family.is(a) })
		batch, answers, tracking := filterOf(family.number, of)
		err := named(netlinkAsk(unix.NETLINK_NETFILTER, batch, answers), tracking)
		if family.number == unix.NFPROTO_IPV6 && errors.Is(err, unix.EAFNOSUPPORT) && noIPv6() {
			continue // Nothing is sent or received there.
		}
		if err != nil {
			return fmt.Errorf("family %d: %w", family.number, err)
		}
	}
	return nil
}

// named says it in words when the kernel refused the rule that needs connection tracking, which is a module of its own that a kernel with
// nftables can be without: the kernel's own answer is "no such file or directory".
func named(err error, tracking uint32) error {
	var r *refusedMessage
	if errors.As(err, &r) && r.seq == tracking {
		return fmt.Errorf("the kernel of this machine has no connection tracking for nftables (its module nft_ct), which the guard needs: %w", err)
	}
	return err
}

// noIPv6 says the kernel has no IPv6 at all, not only no packet filter for it.
func noIPv6() bool {
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_DGRAM, 0)
	if err == nil {
		err = unix.Close(fd)
	}
	return errors.Is(err, unix.EAFNOSUPPORT)
}

// filterOf is the request that makes the table of one family with both its chains, as one change: the kernel takes all of it or none. It
// gives as many answers as answers says, and tracking is the number of the message whose rule needs connection tracking.
func filterOf(family byte, addresses []netip.Addr) (batch []byte, answers int, tracking uint32) {
	seq := uint32(0)
	add := func(message, flags uint16, attributes ...[]byte) {
		seq++
		body := append([]byte{family, 0, 0, 0}, slices.Concat(attributes...)...)
		batch = append(batch, netlinkMessage(unix.NFNL_SUBSYS_NFTABLES<<8|message, flags, seq, body)...)
	}
	mark := func(kind uint16) {
		body := []byte{unix.AF_UNSPEC, 0, 0, unix.NFNL_SUBSYS_NFTABLES}
		msg := netlinkMessage(kind, 0, 0, body)
		binary.NativeEndian.PutUint16(msg[6:], unix.NLM_F_REQUEST)
		batch = append(batch, msg...)
	}
	chain := func(name string, hook, policy uint32) {
		add(unix.NFT_MSG_NEWCHAIN, unix.NLM_F_CREATE, text(unix.NFTA_CHAIN_TABLE, filterName), text(unix.NFTA_CHAIN_NAME, name),
			nest(unix.NFTA_CHAIN_HOOK, number(unix.NFTA_HOOK_HOOKNUM, hook), number(unix.NFTA_HOOK_PRIORITY, 0)),
			number(unix.NFTA_CHAIN_POLICY, policy), text(unix.NFTA_CHAIN_TYPE, "filter"))
	}
	rule := func(chain string, parts ...[]byte) {
		add(unix.NFT_MSG_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_APPEND, text(unix.NFTA_RULE_TABLE, filterName), text(unix.NFTA_RULE_CHAIN, chain),
			nest(unix.NFTA_RULE_EXPRESSIONS, parts...))
	}
	mark(unix.NFNL_MSG_BATCH_BEGIN)
	add(unix.NFT_MSG_NEWTABLE, unix.NLM_F_CREATE, text(unix.NFTA_TABLE_NAME, filterName))
	chain(chainOut, unix.NF_INET_LOCAL_OUT, verdictAccept)
	for _, a := range addresses {
		rule(chainOut, append(toAddress(a), verdict(verdictDrop))...)
	}
	mine := binary.NativeEndian.AppendUint32(nil, ours)
	rule(chainOut, setMark(mine)...)
	chain(chainIn, unix.NF_INET_LOCAL_IN, verdictDrop)
	rule(chainIn, meta(unix.NFT_META_IIFNAME), compare(unix.NFT_CMP_EQ, []byte(loopback)), verdict(verdictAccept))
	rule(chainIn, append(connectionIs(stateEstablished|stateRelated), verdict(verdictAccept))...)
	tracking = seq
	rule(chainIn, meta(unix.NFT_META_MARK), compare(unix.NFT_CMP_EQ, mine), verdict(verdictAccept))
	if family == unix.NFPROTO_IPV6 {
		for _, kind := range []byte{neighbourAsks, neighbourTells} {
			rule(chainIn, meta(unix.NFT_META_L4PROTO), compare(unix.NFT_CMP_EQ, []byte{unix.IPPROTO_ICMPV6}),
				payload(unix.NFT_PAYLOAD_TRANSPORT_HEADER, icmpType, 1), compare(unix.NFT_CMP_EQ, []byte{kind}), verdict(verdictAccept))
		}
	}
	answers = int(seq)
	mark(unix.NFNL_MSG_BATCH_END)
	return batch, answers, tracking
}

// toAddress matches what is sent to a metadata address.
func toAddress(a netip.Addr) [][]byte {
	offset, size := uint32(daddr4), uint32(net.IPv4len)
	if a.Is6() {
		offset, size = daddr6, net.IPv6len
	}
	match := [][]byte{payload(unix.NFT_PAYLOAD_NETWORK_HEADER, offset, size), compare(unix.NFT_CMP_EQ, a.AsSlice())}
	if httpclient.ResolvesNamesToo(a) {
		// Only what is not a question for a name: TCP to any port but 53.
		match = append(match, meta(unix.NFT_META_L4PROTO), compare(unix.NFT_CMP_EQ, []byte{unix.IPPROTO_TCP}),
			payload(unix.NFT_PAYLOAD_TRANSPORT_HEADER, tcpDport, 2), compare(unix.NFT_CMP_NEQ, []byte{0, 53}))
	}
	return match
}

// connectionIs matches a packet whose connection is in one of the states, which the kernel keeps in its own byte order.
func connectionIs(states uint32) [][]byte {
	none := make([]byte, 4)
	return [][]byte{
		expression("ct", number(unix.NFTA_CT_DREG, unix.NFT_REG_1), number(unix.NFTA_CT_KEY, unix.NFT_CT_STATE)),
		expression("bitwise", number(unix.NFTA_BITWISE_SREG, unix.NFT_REG_1), number(unix.NFTA_BITWISE_DREG, unix.NFT_REG_1), number(unix.NFTA_BITWISE_LEN, 4),
			nest(unix.NFTA_BITWISE_MASK, attribute(unix.NFTA_DATA_VALUE, binary.NativeEndian.AppendUint32(nil, states))),
			nest(unix.NFTA_BITWISE_XOR, attribute(unix.NFTA_DATA_VALUE, none))),
		compare(unix.NFT_CMP_NEQ, none),
	}
}

func verdict(code uint32) []byte {
	return expression("immediate", number(unix.NFTA_IMMEDIATE_DREG, unix.NFT_REG_VERDICT),
		nest(unix.NFTA_IMMEDIATE_DATA, nest(unix.NFTA_DATA_VERDICT, number(unix.NFTA_VERDICT_CODE, code))))
}

// setMark puts the mark on a packet and lets it go on. The kernel keeps a mark in its own byte order.
func setMark(mark []byte) [][]byte {
	return [][]byte{
		expression("immediate", number(unix.NFTA_IMMEDIATE_DREG, unix.NFT_REG_1), nest(unix.NFTA_IMMEDIATE_DATA, attribute(unix.NFTA_DATA_VALUE, mark))),
		expression("meta", number(unix.NFTA_META_KEY, unix.NFT_META_MARK), number(unix.NFTA_META_SREG, unix.NFT_REG_1)),
	}
}

func meta(key uint32) []byte {
	return expression("meta", number(unix.NFTA_META_DREG, unix.NFT_REG_1), number(unix.NFTA_META_KEY, key))
}

func text(kind uint16, s string) []byte { return attribute(kind, append([]byte(s), 0)) }

// number is an attribute of the filter's numbers, which are big-endian.
func number(kind uint16, n uint32) []byte {
	return attribute(kind, binary.BigEndian.AppendUint32(nil, n))
}

func nest(kind uint16, attributes ...[]byte) []byte {
	return attribute(kind|nested, slices.Concat(attributes...))
}

func expression(name string, data ...[]byte) []byte {
	return nest(unix.NFTA_LIST_ELEM, text(unix.NFTA_EXPR_NAME, name), nest(unix.NFTA_EXPR_DATA, data...))
}

func payload(base, offset, length uint32) []byte {
	return expression("payload", number(unix.NFTA_PAYLOAD_DREG, unix.NFT_REG_1), number(unix.NFTA_PAYLOAD_BASE, base),
		number(unix.NFTA_PAYLOAD_OFFSET, offset), number(unix.NFTA_PAYLOAD_LEN, length))
}

func compare(how uint32, with []byte) []byte {
	return expression("cmp", number(unix.NFTA_CMP_SREG, unix.NFT_REG_1), number(unix.NFTA_CMP_OP, how),
		nest(unix.NFTA_CMP_DATA, attribute(unix.NFTA_DATA_VALUE, with)))
}
