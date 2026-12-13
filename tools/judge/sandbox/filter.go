package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
)

// ErrNoFilter is an architecture for which the sandbox has no filter of system calls: it refuses to run there.
var ErrNoFilter = errors.New("the sandbox has no filter of system calls for this architecture")

// callTable holds, for one architecture, the system calls a command in the sandbox never needs and that would reach
// past it: mounts and the new mount interface, namespaces, tracing or reading another process, the kernel's keyrings,
// programs loaded into the kernel, its modules and a start of another kernel. Each fails with EPERM.
type callTable struct {
	arch  uint32 // the AUDIT_ARCH value the kernel reports
	calls map[string]uint32
	// x32 marks the x86-64 table, where a number with bit 30 set is the x32 interface of the same calls: all refused.
	x32 bool
}

// newMountCalls are the calls of the new mount interface, which have one number on every architecture.
func newMountCalls() map[string]uint32 {
	return map[string]uint32{"open_tree": 428, "move_mount": 429, "fsopen": 430, "fsconfig": 431, "fsmount": 432, "fspick": 433, "mount_setattr": 442}
}

func tables() map[string]callTable {
	return map[string]callTable{
		"amd64": {arch: 0xc000003e, x32: true, calls: map[string]uint32{
			"mount": 165, "umount2": 166, "pivot_root": 155, "unshare": 272, "setns": 308, "ptrace": 101,
			"process_vm_readv": 310, "process_vm_writev": 311, "keyctl": 250, "add_key": 248, "request_key": 249,
			"bpf": 321, "perf_event_open": 298, "userfaultfd": 323, "kexec_load": 246, "kexec_file_load": 320,
			"init_module": 175, "finit_module": 313, "delete_module": 176, "open_by_handle_at": 304,
		}},
		"arm64": {arch: 0xc00000b7, calls: map[string]uint32{
			"mount": 40, "umount2": 39, "pivot_root": 41, "unshare": 97, "setns": 268, "ptrace": 117,
			"process_vm_readv": 270, "process_vm_writev": 271, "keyctl": 219, "add_key": 217, "request_key": 218,
			"bpf": 280, "perf_event_open": 241, "userfaultfd": 282, "kexec_load": 104, "kexec_file_load": 294,
			"init_module": 105, "finit_module": 273, "delete_module": 106, "open_by_handle_at": 265,
		}},
	}
}

// Classic BPF, as seccomp runs it: the instruction codes and the return values used here.
const (
	ldAbsW    = 0x20 // BPF_LD | BPF_W | BPF_ABS
	jeqK      = 0x15 // BPF_JMP | BPF_JEQ | BPF_K
	jgeK      = 0x35 // BPF_JMP | BPF_JGE | BPF_K
	retK      = 0x06 // BPF_RET | BPF_K
	retAllow  = 0x7fff0000
	retEPERM  = 0x00050000 | 1 // SECCOMP_RET_ERRNO | EPERM
	offNr     = 0              // seccomp_data.nr
	offArch   = 4              // seccomp_data.arch
	x32Bit    = 0x40000000
	maxFilter = 255 // a jump reaches at most this far
)

type instruction struct {
	code   uint16
	jt, jf uint8
	k      uint32
}

// Filter is the program of the filter for an architecture (GOARCH), as `bwrap --seccomp` reads it: every call of
// the architecture's table, any call of another architecture, and on x86-64 any call of the x32 interface, fail with
// EPERM; every other call is allowed.
func Filter(goarch string) ([]byte, error) {
	table, ok := tables()[goarch]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNoFilter, goarch)
	}
	var numbers []uint32
	for _, nr := range table.calls {
		numbers = append(numbers, nr)
	}
	for _, nr := range newMountCalls() {
		numbers = append(numbers, nr)
	}
	prog := []instruction{{code: ldAbsW, k: offArch}, {code: jeqK, k: table.arch}, {code: ldAbsW, k: offNr}}
	if table.x32 {
		prog = append(prog, instruction{code: jgeK, k: x32Bit})
	}
	for _, nr := range numbers {
		prog = append(prog, instruction{code: jeqK, k: nr})
	}
	prog = append(prog, instruction{code: retK, k: retAllow}, instruction{code: retK, k: retEPERM})
	deny := len(prog) - 1
	if deny > maxFilter {
		return nil, fmt.Errorf("%w: the program is too long", ErrNoFilter)
	}
	// The architecture's check jumps to the denial when it differs; every other test jumps there when it matches.
	prog[1].jf = uint8(deny - 2)
	for i := 3; i < deny-1; i++ {
		prog[i].jt = uint8(deny - i - 1)
	}
	out := make([]byte, 0, 8*len(prog))
	for _, in := range prog {
		out = binary.LittleEndian.AppendUint16(out, in.code)
		out = append(out, in.jt, in.jf)
		out = binary.LittleEndian.AppendUint32(out, in.k)
	}
	return out, nil
}

// filterFile is the filter for this machine, in a pipe whose read end the sandbox program gets as a descriptor.
func filterFile() (*os.File, error) {
	prog, err := Filter(runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	_, err = w.Write(prog) // a few hundred bytes: far below what a pipe holds
	if err = errors.Join(err, w.Close()); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}
