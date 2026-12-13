package sandbox_test

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// run runs a filter over one call, as the kernel would: it returns the filter's answer.
func run(t *testing.T, prog []byte, arch, nr uint32) uint32 {
	t.Helper()
	var acc uint32
	for pc := 0; pc*8 < len(prog); pc++ {
		in := prog[pc*8 : pc*8+8]
		code, jt, jf, k := binary.LittleEndian.Uint16(in), in[2], in[3], binary.LittleEndian.Uint32(in[4:])
		switch code {
		case 0x20:
			acc = map[uint32]uint32{0: nr, 4: arch}[k]
		case 0x15, 0x35:
			if code == 0x15 && acc == k || code == 0x35 && acc >= k {
				pc += int(jt)
			} else {
				pc += int(jf)
			}
		case 0x06:
			return k
		default:
			t.Fatalf("instruction %#x at %d", code, pc)
		}
	}
	t.Fatal("the filter ended without an answer")
	return 0
}

const (
	allow = 0x7fff0000
	eperm = 0x00050001
)

func TestTheFilterDeniesWhatReachesPastTheSandbox(t *testing.T) {
	for goarch, c := range map[string]struct {
		arch                        uint32
		mount, ptrace, read, fsopen uint32
	}{
		"amd64": {0xc000003e, 165, 101, 0, 430},
		"arm64": {0xc00000b7, 40, 117, 63, 430},
	} {
		prog, err := sandbox.Filter(goarch)
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]struct {
			arch, nr, answer uint32
		}{
			"mount":   {c.arch, c.mount, eperm},
			"ptrace":  {c.arch, c.ptrace, eperm},
			"fsopen":  {c.arch, c.fsopen, eperm},
			"read":    {c.arch, c.read, allow},
			"another": {0x40000003, c.read, eperm}, // i386: another architecture
		} {
			if got := run(t, prog, want.arch, want.nr); got != want.answer {
				t.Errorf("%s %s: %#x, want %#x", goarch, name, got, want.answer)
			}
		}
	}
	amd, err := sandbox.Filter("amd64")
	if err != nil {
		t.Fatal(err)
	}
	if got := run(t, amd, 0xc000003e, 0x40000000); got != eperm {
		t.Errorf("an x32 call: %#x", got)
	}
	if _, err := sandbox.Filter("mips"); !errors.Is(err, sandbox.ErrNoFilter) {
		t.Errorf("an architecture with no table: %v", err)
	}
}
