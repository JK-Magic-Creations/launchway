package main

import (
	"errors"
	"net/netip"
	"testing"

	"golang.org/x/sys/unix"
)

// The guard is told what the kernel said: an accepted message is no error, a refused one names the message and the reason, and an
// answer that is neither is not taken for consent. None of the messages here changes anything, whoever runs the test.
func TestWhatTheKernelAnswersIsWhatTheGuardIsTold(t *testing.T) {
	// A control message is acknowledged and nothing else is done with it.
	if err := netlinkAsk(unix.NETLINK_ROUTE, netlinkMessage(unix.NLMSG_NOOP, 0, 7, nil), 1); err != nil {
		t.Errorf("an accepted message: %v", err)
	}
	// The removal of a route that is in no table: refused, for want of the capability or of the route.
	route := make([]byte, unix.SizeofRtMsg)
	route[0], route[1], route[4], route[7] = unix.AF_INET, 32, unix.RT_TABLE_COMPAT, unix.RTN_UNREACHABLE
	body := append(route, attribute(unix.RTA_DST, []byte{192, 0, 2, 1})...)
	err := netlinkAsk(unix.NETLINK_ROUTE, netlinkMessage(unix.RTM_DELROUTE, 0, 9, body), 1)
	var refused *refusedMessage
	if !errors.As(err, &refused) || refused.seq != 9 || !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.ESRCH) {
		t.Errorf("a refused message: %v", err)
	}
	// A question is answered with what was asked for, which is no acknowledgement.
	ask := netlinkMessage(unix.RTM_GETLINK, unix.NLM_F_DUMP, 11, make([]byte, unix.SizeofIfInfomsg))
	if err := netlinkAsk(unix.NETLINK_ROUTE, ask, 1); err == nil || errors.As(err, &refused) {
		t.Errorf("an answer that is no acknowledgement: %v", err)
	}
	// A kind of netlink the kernel does not have.
	if err := netlinkAsk(1<<30, netlinkMessage(unix.NLMSG_NOOP, 0, 1, nil), 1); err == nil {
		t.Error("a netlink protocol there is none of was accepted")
	}
}

// The proof that an address cannot be reached fails where a packet to it can leave.
func TestAnAddressThatCanBeReachedIsNotTakenForBlocked(t *testing.T) {
	here := netip.MustParseAddr("127.0.0.1")
	if err := cannotSend(here, ""); err == nil {
		t.Error("a packet to this machine is said not to leave")
	}
	if err := unreachable(here); err == nil {
		t.Error("this machine's own address is said to be out of reach")
	}
	if err := cannotSend(here, "nosuchdevice0"); err == nil {
		t.Error("a socket of a device there is none of proved that nothing can be sent")
	}
}
