package agent

import (
	"errors"
	"fmt"
)

// ErrTooLarge is matched by the error of a step that asks for more than the operator of the Station allows. The step does not run: it is
// never given less than it asked for.
var ErrTooLarge = errors.New("agent: the step asks for more than this Station allows")

// TooLargeError is an ErrTooLarge that says what is too much, and the flag that allows more.
type TooLargeError struct{ Why string }

func (e *TooLargeError) Error() string { return ErrTooLarge.Error() + ": " + e.Why }

func (*TooLargeError) Is(target error) bool { return target == ErrTooLarge }

const (
	// ServicesMemory is the memory the services of one step may have together unless the operator says otherwise.
	ServicesMemory = 2 << 30
	// ServiceMemory is what a service has that does not say.
	ServiceMemory = 512 << 20
)

// Most is the most one step may ask for on a Station.
type Most struct {
	MemoryBytes int64
	CPUMillis   int64
	// ServicesMemoryBytes is for all the services of the step together; less than zero refuses services.
	ServicesMemoryBytes int64
}

// Admit refuses a step that asks for more, and names the flag of the Station that says so.
func (m Most) Admit(s Step) error {
	if b := s.Size.MemoryLimit(); b > m.MemoryBytes {
		return &TooLargeError{fmt.Sprintf("%d MiB of memory, and the most is %d MiB (--step-memory-max-mib)", b>>20, m.MemoryBytes>>20)}
	}
	if c := s.Size.CPULimit(); c > m.CPUMillis {
		return &TooLargeError{fmt.Sprintf("%v CPUs, and the most is %v (--step-cpus-max)", float64(c)/1000, float64(m.CPUMillis)/1000)}
	}
	if len(s.Services) == 0 {
		return nil
	}
	if m.ServicesMemoryBytes < 0 {
		return &TooLargeError{"it runs no services (--services-memory-mib is 0)"}
	}
	var memory int64
	for _, v := range s.Services {
		if memory += v.Memory(); memory > m.ServicesMemoryBytes {
			return &TooLargeError{fmt.Sprintf("its services have more than %d MiB of memory together (--services-memory-mib); one that does not say has %d MiB",
				m.ServicesMemoryBytes>>20, ServiceMemory>>20)}
		}
		if int64(v.CPUMillis) > m.CPUMillis {
			return &TooLargeError{fmt.Sprintf("%v CPUs for the service %s, and the most is %v (--step-cpus-max)", float64(v.CPUMillis)/1000, v.Name, float64(m.CPUMillis)/1000)}
		}
	}
	return nil
}

// MemoryLimit is the most memory asked for, zero when none was.
func (z Size) MemoryLimit() int64 { return max(z.MemoryBytes, z.MemoryLimitBytes) }

// CPULimit is the most CPU asked for in thousandths, zero when none was.
func (z Size) CPULimit() int64 { return int64(max(z.CPUMillis, z.CPULimitMillis)) }

// Memory is the memory of the service's container.
func (v Service) Memory() int64 {
	if v.MemoryBytes == 0 {
		return ServiceMemory
	}
	return v.MemoryBytes
}
