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
	"unsafe"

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
			return fmt.Errorf("%s can still be reached (%w), adding its route: %v", a, err, added)
		}
	}
	return nil
}

// unreachable is nil when the network has no way to the address.
func unreachable(a netip.Addr) (err error) {
	var family int
	var to syscall.Sockaddr
	if a.Is6() {
		family, to = syscall.AF_INET6, &syscall.SockaddrInet6{Port: 80, Addr: a.As16()}
	} else {
		family, to = syscall.AF_INET, &syscall.SockaddrInet4{Port: 80, Addr: a.As4()}
	}
	fd, err := syscall.Socket(family, syscall.SOCK_DGRAM, 0)
	if errors.Is(err, syscall.EAFNOSUPPORT) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.Close(fd)) }()
	// Connecting a datagram socket sends nothing: it looks the route up.
	cerr := syscall.Connect(fd, to)
	for _, no := range []error{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.EADDRNOTAVAIL} {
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
	family := byte(syscall.AF_INET)
	if a.Is6() {
		family = syscall.AF_INET6
	}
	const header, route, attribute = syscall.SizeofNlMsghdr, syscall.SizeofRtMsg, syscall.SizeofRtAttr
	msg := make([]byte, header+route+attribute+len(raw))
	o := binary.NativeEndian
	o.PutUint32(msg[0:], uint32(len(msg)))
	o.PutUint16(msg[4:], syscall.RTM_NEWROUTE)
	o.PutUint16(msg[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_CREATE|syscall.NLM_F_EXCL|syscall.NLM_F_ACK)
	o.PutUint32(msg[8:], 1)
	r := msg[header:]
	r[0], r[1], r[4], r[5], r[6], r[7] = family, byte(8*len(raw)), syscall.RT_TABLE_MAIN, syscall.RTPROT_STATIC, syscall.RT_SCOPE_UNIVERSE, syscall.RTN_UNREACHABLE
	at := r[route:]
	o.PutUint16(at[0:], uint16(attribute+len(raw)))
	o.PutUint16(at[2:], syscall.RTA_DST)
	copy(at[attribute:], raw)
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.Close(fd)) }()
	if err := syscall.Sendto(fd, msg, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	answer := make([]byte, 4096)
	n, _, err := syscall.Recvfrom(fd, answer, 0)
	if err != nil {
		return err
	}
	if n < header+4 || o.Uint16(answer[4:]) != syscall.NLMSG_ERROR {
		return errors.New("the kernel did not answer the route")
	}
	if code := int32(o.Uint32(answer[header:])); code != 0 {
		return syscall.Errno(-code)
	}
	return nil
}

// dropCapabilities leaves the process with none, on every thread. It needs a static program, as the Station's releases are.
func dropCapabilities() error {
	header := struct {
		version uint32
		pid     int32
	}{version: 0x20080522}
	var none [2]struct{ effective, permitted, inheritable uint32 }
	_, _, errno := syscall.AllThreadsSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&none[0])), 0)
	if errno != 0 {
		return errno
	}
	return nil
}
