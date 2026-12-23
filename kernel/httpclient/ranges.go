package httpclient

import (
	"net/netip"
	"slices"
)

// The ranges of addresses have one owner: this file. A rule of the repository refuses an address or a range written elsewhere.

// notPublic are the ranges no public server is in, besides those netip names (blocked): the shared range of carrier-grade NAT, which
// is inside someone's network; the ranges reserved for protocols, documentation, measurement and the future; and the ranges whose
// IPv6 addresses stand for an IPv4 one, through which a gateway of the network would lead to an address refused here.
func notPublic() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("fec0::/10"),
		netip.MustParsePrefix("::ffff:0:0:0/96"), netip.MustParsePrefix("3fff::/20"), netip.MustParsePrefix("2001:2::/48"), netip.MustParsePrefix("5f00::/16"),
	}
}

// plain is the address a range is asked about: an IPv4 address written in IPv6 as itself, and no zone, since a range holds no
// address that names one and an address would pass every range by naming one.
func plain(addr netip.Addr) netip.Addr { return addr.Unmap().WithZone("") }

// Blocked says whether an address is not a public server's: a client of this package connects to it only when a range allows it,
// and everything that sends to an address a person named refuses it the same way. An IPv4 address written in IPv6 (::ffff:a.b.c.d)
// is judged as the IPv4 address.
func Blocked(addr netip.Addr) bool {
	addr = plain(addr)
	return addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() || addr.IsPrivate() || addr.IsUnspecified() || slices.ContainsFunc(notPublic(), func(p netip.Prefix) bool { return p.Contains(addr) })
}

// Inside says whether an address that is Blocked is one a person may still choose to send to, an in-house network: private
// (RFC 1918), unique local and shared (carrier-grade NAT) addresses. A cloud's metadata addresses, which lie inside those ranges,
// hand out credentials and are never inside; loopback, link-local, reserved and documentation ranges never are.
func Inside(addr netip.Addr) bool {
	addr = plain(addr)
	if addr == netip.MustParseAddr("fd00:ec2::254") || addr == netip.MustParseAddr("100.100.100.200") {
		return false
	}
	return addr.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(addr)
}

// The addresses a cloud answers on with an identity, for the programs that ask for one and those that keep steps from them.
const (
	instanceIPv4 = "169.254.169.254"
	instanceIPv6 = "fd00:ec2::254"
	podIPv4      = "169.254.170.23"
	podIPv6      = "fd00:ec2::23"
	taskIPv4     = "169.254.170.2"
	// azurePlatform is also Azure's resolver.
	azurePlatform = "168.63.129.16"
)

func addresses(written ...string) []netip.Addr {
	out := make([]netip.Addr, len(written))
	for i, a := range written {
		out[i] = netip.MustParseAddr(a)
	}
	return out
}

// MetadataAddresses are where a cloud gives the machine's or the pod's identity, or its settings, to whoever asks from there:
// instance metadata (AWS, and the address Azure and Google use too, and Google's IPv6 one), EKS Pod Identity, ECS task credentials,
// Alibaba Cloud, Azure's platform address, and the IPv6 addresses of the AWS two. Only these: their neighbours hold the cloud's
// resolver and time service.
func MetadataAddresses() []netip.Addr {
	return addresses(instanceIPv4, podIPv4, taskIPv4, "100.100.100.200", azurePlatform, instanceIPv6, podIPv6, "fd20:ce::254")
}

// ResolvesNamesToo says an address of MetadataAddresses is also the cloud's resolver.
func ResolvesNamesToo(a netip.Addr) bool { return a == netip.MustParseAddr(azurePlatform) }

// PodIdentityAddresses are the addresses the credentials endpoint of a pod or a task may have over plain HTTP.
func PodIdentityAddresses() []netip.Addr { return addresses(podIPv4, podIPv6, taskIPv4) }

// InstanceIdentity are the addresses of the machine's own metadata service on AWS.
func InstanceIdentity() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix(instanceIPv4 + "/32"), netip.MustParsePrefix(instanceIPv6 + "/128")}
}

// CellPeers are where another cell of one installation may be: the in-house networks and this machine.
func CellPeers() []netip.Prefix {
	return append(LocalNetworks(), netip.MustParsePrefix("100.64.0.0/10"))
}

// Discarded is an address in the discard prefix (RFC 6666): nobody's, for what must be counted under one address.
func Discarded() netip.Addr { return netip.MustParseAddr("100::1") }

// Only is the range that holds one address and no other, for the one endpoint a program was told of.
func Only(a netip.Addr) netip.Prefix { return netip.PrefixFrom(a, a.BitLen()) }

// LocalNetworks are this machine and the private networks: what a program that only ever calls a server of its own network allows.
func LocalNetworks() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
	}
}

// Everywhere is every address: what a program allows that calls only the server its own user named.
func Everywhere() []netip.Prefix {
	return []netip.Prefix{netip.PrefixFrom(netip.IPv4Unspecified(), 0), netip.PrefixFrom(netip.IPv6Unspecified(), 0)}
}

// HoldsThisMachine says whether a network holds this machine or the link-local addresses, where a cloud's metadata service is: no
// list of another party's networks may name one.
func HoldsThisMachine(p netip.Prefix) bool {
	return slices.ContainsFunc([]string{"127.0.0.0/8", "169.254.0.0/16", "0.0.0.0/8", "::1/128", "::/128", "fe80::/10", "::ffff:0:0/96"},
		func(n string) bool { return p.Overlaps(netip.MustParsePrefix(n)) })
}
