package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// netguard is what a holder container runs (station/container, guard.go): in the network it shares with a step it makes the metadata
// addresses unreachable and lets nobody outside connect in, gives up every capability, says so, and waits to be removed.
func netguard(stdout, stderr io.Writer) int {
	if err := block(httpclient.MetadataAddresses()); err != nil {
		return say(stderr, exitFailed, container.GuardVoice+"%v\n", err)
	}
	if err := dropCapabilities(); err != nil {
		return say(stderr, exitFailed, container.GuardVoice+"giving up the capability: %v\n", err)
	}
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, syscall.SIGTERM, syscall.SIGINT)
	if code := say(stdout, exitOK, "%s\n", container.GuardReady); code != exitOK {
		return code
	}
	<-ended
	return exitOK
}

// block sets the packet filter and, for the usual case of a clear "no route", an unreachable route to each address. Then it proves what
// was done for the addresses: a plain socket and one bound to each interface cannot send there.
func block(addresses []netip.Addr) error {
	if err := filterPackets(addresses); err != nil {
		return fmt.Errorf("the packet filter could not be set: %w", err)
	}
	for _, a := range addresses {
		if httpclient.ResolvesNamesToo(a) {
			continue // A route would take the names with it: the filter alone holds it.
		}
		added := addUnreachable(a)
		if err := unreachable(a); err != nil {
			return fmt.Errorf("%s can still be reached: %w", a, errors.Join(err, added))
		}
	}
	return nil
}

// unreachable is nil when nothing can be sent to the address: by a plain socket, and by one bound to an interface, which passes over
// an unreachable route.
func unreachable(a netip.Addr) error {
	devices := []string{""}
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagLoopback == 0 {
			devices = append(devices, i.Name)
		}
	}
	for _, device := range devices {
		if err := cannotSend(a, device); err != nil {
			return fmt.Errorf("from a socket of device %q: %w", device, err)
		}
	}
	return nil
}

// cannotSend is nil when one datagram to the address cannot leave.
func cannotSend(a netip.Addr, device string) (err error) {
	family, to := unix.AF_INET, unix.Sockaddr(nil)
	if a.Is6() {
		family, to = unix.AF_INET6, &unix.SockaddrInet6{Port: 80, Addr: a.As16()}
	} else {
		to = &unix.SockaddrInet4{Port: 80, Addr: a.As4()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM, 0)
	if errors.Is(err, unix.EAFNOSUPPORT) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	if device != "" {
		if err := unix.BindToDevice(fd, device); err != nil {
			return err
		}
	}
	serr := unix.Connect(fd, to)
	if serr == nil {
		_, serr = unix.Write(fd, []byte{0})
	}
	for _, no := range []error{unix.EPERM, unix.ENETUNREACH, unix.EHOSTUNREACH, unix.EADDRNOTAVAIL, unix.ENETDOWN} {
		if errors.Is(serr, no) {
			return nil
		}
	}
	if serr != nil {
		return serr
	}
	return errors.New("a packet left for it")
}

// addUnreachable is "ip route add unreachable ADDRESS", over the kernel's routing socket.
func addUnreachable(a netip.Addr) error {
	raw := a.AsSlice()
	family, bits := byte(unix.AF_INET), byte(8*net.IPv4len)
	if a.Is6() {
		family, bits = unix.AF_INET6, 8*net.IPv6len
	}
	r := make([]byte, unix.SizeofRtMsg)
	r[0], r[1], r[4], r[5], r[6], r[7] = family, bits, unix.RT_TABLE_MAIN, unix.RTPROT_STATIC, unix.RT_SCOPE_UNIVERSE, unix.RTN_UNREACHABLE
	msg := netlinkMessage(unix.RTM_NEWROUTE, unix.NLM_F_CREATE|unix.NLM_F_EXCL, 1, append(r, attribute(unix.RTA_DST, raw)...))
	return netlinkAsk(unix.NETLINK_ROUTE, msg, 1)
}

// netlinkMessage is one request that asks for an answer.
func netlinkMessage(kind, flags uint16, seq uint32, body []byte) []byte {
	msg := make([]byte, unix.SizeofNlMsghdr, unix.SizeofNlMsghdr+len(body))
	o := binary.NativeEndian
	o.PutUint32(msg[0:], uint32((unix.SizeofNlMsghdr+len(body))&math.MaxInt32))
	o.PutUint16(msg[4:], kind)
	o.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_ACK|flags)
	o.PutUint32(msg[8:], seq)
	return append(msg, body...)
}

// attribute is one netlink attribute, padded to four bytes.
func attribute(kind uint16, data []byte) []byte {
	n := unix.SizeofRtAttr + len(data)
	out := make([]byte, (n+3)&^3)
	binary.NativeEndian.PutUint16(out, uint16(n&math.MaxUint16))
	binary.NativeEndian.PutUint16(out[2:], kind)
	copy(out[unix.SizeofRtAttr:], data)
	return out
}

// refusedMessage is the kernel's refusal of one message of a request.
type refusedMessage struct {
	seq uint32
	err error
}

func (r *refusedMessage) Error() string { return r.err.Error() }
func (r *refusedMessage) Unwrap() error { return r.err }

// netlinkAsk sends the messages and reads until the kernel has accepted as many as answers says, or refused one.
func netlinkAsk(protocol int, messages []byte, answers int) (err error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, protocol)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 5}); err != nil {
		return err
	}
	if err := unix.Sendto(fd, messages, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return err
	}
	o := binary.NativeEndian
	buf := make([]byte, 16<<10)
	for answers > 0 {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			return err
		}
		read, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return err
		}
		for _, m := range read {
			if m.Header.Type != unix.NLMSG_ERROR || len(m.Data) < 4 {
				return errors.New("the kernel answered with something else")
			}
			// The kernel says the error number negated, as a signed 32-bit number.
			if code := o.Uint32(m.Data); code != 0 {
				return &refusedMessage{seq: m.Header.Seq, err: unix.Errno(-code)}
			}
			answers--
		}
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
