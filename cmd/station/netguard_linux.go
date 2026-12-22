package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// netguard is what a holder container runs (station/container, guard.go): it makes the metadata addresses unreachable in the network it
// shares with a step, gives up every capability, says so, and waits to be removed.
func netguard(stdout, stderr io.Writer) int {
	if err := block(metadataAddresses()); err != nil {
		return say(stderr, exitFailed, "launchway-guard: %v\n", err)
	}
	if err := dropCapabilities(); err != nil {
		return say(stderr, exitFailed, "launchway-guard: giving up the capability: %v\n", err)
	}
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, syscall.SIGTERM, syscall.SIGINT)
	if code := say(stdout, exitOK, "%s\n", container.GuardReady); code != exitOK {
		return code
	}
	<-ended
	return exitOK
}

// block adds an unreachable route to each address and then proves it: a connection to it is refused by the routing table.
func block(addresses []netip.Addr) error {
	for _, a := range addresses {
		added := addUnreachable(a)
		if err := unreachable(a); err != nil {
			return fmt.Errorf("%s can still be reached: %w", a, errors.Join(err, added))
		}
	}
	return nil
}

// unreachable is nil when the network has no way to the address.
func unreachable(a netip.Addr) (err error) {
	var family int
	var to unix.Sockaddr
	if a.Is6() {
		family, to = unix.AF_INET6, &unix.SockaddrInet6{Port: 80, Addr: a.As16()}
	} else {
		family, to = unix.AF_INET, &unix.SockaddrInet4{Port: 80, Addr: a.As4()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM, 0)
	if errors.Is(err, unix.EAFNOSUPPORT) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	// Connecting a datagram socket sends nothing: it looks the route up.
	cerr := unix.Connect(fd, to)
	for _, no := range []error{unix.ENETUNREACH, unix.EHOSTUNREACH, unix.EADDRNOTAVAIL} {
		if errors.Is(cerr, no) {
			return nil
		}
	}
	if cerr != nil {
		return cerr
	}
	return errors.New("there is a route to it")
}

// addUnreachable is "ip route add unreachable ADDRESS", over the kernel's routing socket.
func addUnreachable(a netip.Addr) (err error) {
	raw := a.AsSlice()
	family := byte(unix.AF_INET)
	if a.Is6() {
		family = unix.AF_INET6
	}
	const header, route, attribute = unix.SizeofNlMsghdr, unix.SizeofRtMsg, unix.SizeofRtAttr
	msg := make([]byte, header+route+attribute+len(raw))
	o := binary.NativeEndian
	o.PutUint32(msg[0:], uint32(len(msg)))
	o.PutUint16(msg[4:], unix.RTM_NEWROUTE)
	o.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	o.PutUint32(msg[8:], 1)
	r := msg[header:]
	r[0], r[1], r[4], r[5], r[6], r[7] = family, byte(8*len(raw)), unix.RT_TABLE_MAIN, unix.RTPROT_STATIC, unix.RT_SCOPE_UNIVERSE, unix.RTN_UNREACHABLE
	at := r[route:]
	o.PutUint16(at[0:], uint16(attribute+len(raw)))
	o.PutUint16(at[2:], unix.RTA_DST)
	copy(at[attribute:], raw)
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	if err := unix.Sendto(fd, msg, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return err
	}
	answer := make([]byte, 4096)
	n, _, err := unix.Recvfrom(fd, answer, 0)
	if err != nil {
		return err
	}
	if n < header+4 || o.Uint16(answer[4:]) != unix.NLMSG_ERROR {
		return errors.New("the kernel did not answer the route")
	}
	if code := int32(o.Uint32(answer[header:])); code != 0 {
		return unix.Errno(-code)
	}
	return nil
}

// dropCapabilities leaves the process with no capability, on every thread: a process that leaves user 0 for another loses them all,
// and the Go runtime makes these calls on every thread. It needs the two capabilities to change user, which go with the rest.
func dropCapabilities() error {
	const nobody = 65534
	if err := unix.Setresgid(nobody, nobody, nobody); err != nil {
		return err
	}
	return unix.Setresuid(nobody, nobody, nobody)
}
