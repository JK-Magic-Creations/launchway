//go:build runtime

package container_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

const (
	// joins listens on UDP port 5000 for IPv4 and, in a process of its own, for IPv6, joined to the groups of the tests, and answers whoever
	// is heard. A runtime that gives a step no IPv6 has no interface to join on: that half then hears nothing.
	joins = `use Socket qw(:all);
my $six = fork() == 0;
socket(my $s, $six ? AF_INET6 : AF_INET, SOCK_DGRAM, 0) or die "socket: $!";
if ($six) {
  setsockopt($s, IPPROTO_IPV6, IPV6_V6ONLY, 1) or die "only IPv6: $!";
  setsockopt($s, IPPROTO_IPV6, IPV6_JOIN_GROUP, pack_ipv6_mreq(inet_pton(AF_INET6, $_), 0)) for "ff02::1234", "ff05::1234";
  bind($s, pack_sockaddr_in6(5000, inet_pton(AF_INET6, "::"))) or die "bind: $!";
} else {
  setsockopt($s, IPPROTO_IP, IP_ADD_MEMBERSHIP, pack_ip_mreq(inet_aton("239.1.2.3"), INADDR_ANY)) or die "join: $!";
  bind($s, pack_sockaddr_in(5000, INADDR_ANY)) or die "bind: $!";
}
while (1) { my $from = recv($s, my $said, 99, 0); send($s, "heard", 0, $from) if defined $from; }`
	// sends sends to each address it is given until it is answered, for a few seconds, and writes whether it was. A new IPv6 address cannot be
	// sent from for a moment.
	sends = `use Socket qw(:all); $| = 1;
for my $to (@ARGV) {
  my $six = $to =~ /:/; my $heard = "nothing";
  socket(my $s, $six ? AF_INET6 : AF_INET, SOCK_DGRAM, 0) or die "socket: $!";
  setsockopt($s, SOL_SOCKET, SO_BROADCAST, 1); setsockopt($s, SOL_SOCKET, SO_RCVTIMEO, pack("l!l!", 0, 500000));
  setsockopt($s, IPPROTO_IP, IP_MULTICAST_TTL, 8) unless $six;
  my $at = $six ? pack_sockaddr_in6(5000, inet_pton(AF_INET6, $to)) : pack_sockaddr_in(5000, inet_aton($to));
  for (1 .. 8) {
    if (send($s, "hello", 0, $at)) { if (defined recv($s, my $said, 99, 0)) { $heard = $said; last; } }
    else { select(undef, undef, undef, 0.5); }
  }
  print "$to $heard\n";
}`
	// broadcast writes the broadcast address of the step's network.
	broadcast = `use Socket; socket(my $s, AF_INET, SOCK_DGRAM, 0); my $r = pack("a16 x24", "eth0"); ioctl($s, 0x8919, $r) or die $!; print inet_ntoa(unpack("x20 a4", $r));`
)

// quoted is a word of a shell's.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// The processes of one step find each other by multicast and by broadcast, as test clusters do, with the guard and without it. What anybody
// else sends does not reach a step that is guarded: not from another network, where no runtime passes it on, and not from the step's own
// network, where a container stands for the only other one there, the machine.
func TestRealProcessesOfAStepFindEachOtherByMulticast(t *testing.T) {
	for name, guard := range map[string]string{"not guarded": "", "guarded": stationBinary(t)} {
		t.Run(name, func(t *testing.T) { multicast(t, guard) })
	}
}

func multicast(t *testing.T, guard string) {
	t.Helper()
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: 4 * time.Minute, GuardProgram: guard, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := e.Pull(t.Context(), shells["dash"])
	if err != nil {
		t.Fatal(err)
	}
	image := shells["dash"][:strings.LastIndex(shells["dash"], ":")] + "@" + digest // it has perl
	step := hold(t, e, agent.Step{Image: image, Workspace: t.TempDir(),
		Services: []agent.Service{{Name: "cluster", Image: image, Command: []string{"perl", "-e", joins},
			Ready: &agent.Ready{Run: "grep -q :1388 /proc/net/udp && grep -q :1388 /proc/net/udp6", Every: time.Second, Within: 30 * time.Second}}},
		Commands: []string{"b=$(perl -e " + quoted(broadcast) + `); echo "$b"`,
			"grep -q eth0 /proc/net/if_inet6 && six='ff02::1234 ff05::1234' || six=",
			"perl -e " + quoted(sends) + ` 239.1.2.3 255.255.255.255 "$b" $six`, "echo up", until("end")}}, "up\n")
	defer step.end(t)
	all, _, _ := strings.Cut(step.output(), "\n")
	four := []string{"239.1.2.3", "255.255.255.255", all}
	want := all + "\n" + answers(four, "heard")
	// Podman gives a step an address of the link for IPv6, and Docker none.
	if rt == "podman" {
		want += answers([]string{"ff02::1234", "ff05::1234"}, "heard")
	}
	if got := step.output(); got != want+"up\n" {
		t.Errorf("the step wrote %q, want %q", got, want)
	}
	send := append([]string{"perl", "-e", sends}, four...)
	if got := container.On(t, e, image, "bridge", "sleep", "300").Run(t, send...); got != answers(four, "nothing") {
		t.Errorf("a container of another network: %q", got)
	}
	beside := container.On(t, e, image, container.NetworkOf(t, e, step.step), "sleep", "300")
	defer beside.Remove(t) // before the step's end, which removes the network
	heard := "heard"
	if guard != "" {
		heard = "nothing"
	}
	if got := beside.Run(t, send...); got != answers(four, heard) {
		t.Errorf("a container of the step's own network: %q, want each %s", got, heard)
	}
}

// answers is what sends writes when each address had the one answer.
func answers(addresses []string, answer string) string {
	var out strings.Builder
	for _, a := range addresses {
		out.WriteString(a + " " + answer + "\n")
	}
	return out.String()
}
