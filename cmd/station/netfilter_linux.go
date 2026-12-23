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

// The packet filter of a holder's network, spoken to the kernel directly: what "nft add rule ip launchway out ip daddr ADDRESS drop"
// does, on the output hook, for IPv4 and IPv6. It holds whatever route or device a socket picks. Only a socket of raw frames passes
// it, which needs a capability a step does not have.

const (
	filterName = "launchway"
	chainName  = "out"
	// Where the destination address is in the network header, and the destination port in TCP's.
	daddr4, daddr6, tcpDport = 16, 24, 2
	nested                   = unix.NLA_F_NESTED
)

func dropPackets(addresses []netip.Addr) error {
	for _, family := range []struct {
		number byte
		is     func(netip.Addr) bool
		offset uint32
	}{{unix.NFPROTO_IPV4, netip.Addr.Is4, daddr4}, {unix.NFPROTO_IPV6, netip.Addr.Is6, daddr6}} {
		ours := slices.DeleteFunc(slices.Clone(addresses), func(a netip.Addr) bool { return !family.is(a) })
		if len(ours) == 0 {
			continue
		}
		err := dropFamily(family.number, family.offset, ours)
		if family.number == unix.NFPROTO_IPV6 && errors.Is(err, unix.EAFNOSUPPORT) {
			continue // A kernel with no IPv6 has nowhere to send it; unreachable asks again.
		}
		if err != nil {
			return fmt.Errorf("family %d: %w", family.number, err)
		}
	}
	return nil
}

// dropFamily makes one table, its output chain and a rule for each address, as one change.
func dropFamily(family byte, offset uint32, addresses []netip.Addr) error {
	var batch []byte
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
	mark(unix.NFNL_MSG_BATCH_BEGIN)
	add(unix.NFT_MSG_NEWTABLE, unix.NLM_F_CREATE, text(unix.NFTA_TABLE_NAME, filterName))
	add(unix.NFT_MSG_NEWCHAIN, unix.NLM_F_CREATE, text(unix.NFTA_CHAIN_TABLE, filterName), text(unix.NFTA_CHAIN_NAME, chainName),
		nest(unix.NFTA_CHAIN_HOOK, number(unix.NFTA_HOOK_HOOKNUM, unix.NF_INET_LOCAL_OUT), number(unix.NFTA_HOOK_PRIORITY, 0)),
		number(unix.NFTA_CHAIN_POLICY, 1), text(unix.NFTA_CHAIN_TYPE, "filter"))
	for _, a := range addresses {
		size := uint32(net.IPv4len)
		if a.Is6() {
			size = net.IPv6len
		}
		match := [][]byte{payload(unix.NFT_PAYLOAD_NETWORK_HEADER, offset, size), compare(unix.NFT_CMP_EQ, a.AsSlice())}
		if httpclient.ResolvesNamesToo(a) {
			// Only what is not a question for a name: TCP to any port but 53.
			match = append(match, expression("meta", number(unix.NFTA_META_DREG, unix.NFT_REG_1), number(unix.NFTA_META_KEY, unix.NFT_META_L4PROTO)),
				compare(unix.NFT_CMP_EQ, []byte{unix.IPPROTO_TCP}),
				payload(unix.NFT_PAYLOAD_TRANSPORT_HEADER, tcpDport, 2), compare(unix.NFT_CMP_NEQ, []byte{0, 53}))
		}
		match = append(match, expression("immediate", number(unix.NFTA_IMMEDIATE_DREG, unix.NFT_REG_VERDICT),
			nest(unix.NFTA_IMMEDIATE_DATA, nest(unix.NFTA_DATA_VERDICT, number(unix.NFTA_VERDICT_CODE, 0))))) // 0 is drop.
		add(unix.NFT_MSG_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_APPEND, text(unix.NFTA_RULE_TABLE, filterName), text(unix.NFTA_RULE_CHAIN, chainName),
			nest(unix.NFTA_RULE_EXPRESSIONS, match...))
	}
	answers := int(seq)
	mark(unix.NFNL_MSG_BATCH_END)
	return netlinkAsk(unix.NETLINK_NETFILTER, batch, answers)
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
