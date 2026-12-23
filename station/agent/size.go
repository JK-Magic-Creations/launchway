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

// Is says that every TooLargeError is an ErrTooLarge.
func (*TooLargeError) Is(target error) bool { return target == ErrTooLarge }

const (
	// ServicesMemory is the memory the services of one step may have together unless the operator says otherwise.
	ServicesMemory = 2 << 30
	// ServiceMemory is what a service has that does not say.
	ServiceMemory = 512 << 20
	// ServiceCPUMillis is the most CPU of a service that does not say.
	ServiceCPUMillis = 500
	// leastCPUMillis is what a step or a service is given at least: with less it would only run into its time limit.
	leastCPUMillis = 50
)

// Most is the most one step may ask for on a Station.
type Most struct {
	MemoryBytes int64
	// CPUMillis is for the step and its services together.
	CPUMillis int64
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
	if asked(s) > m.CPUMillis || m.Share(s, m.CPUMillis).least() < leastCPUMillis {
		return &TooLargeError{fmt.Sprintf("the step and its services ask for %v CPUs together, and the most is %v for all of them, with something left for each that asks for none (--step-cpus-max)",
			float64(asked(s))/1000, float64(m.CPUMillis)/1000)}
	}
	var memory int64
	for _, v := range s.Services {
		if memory += v.Memory(); memory > m.ServicesMemoryBytes {
			return &TooLargeError{fmt.Sprintf("its services have more than %d MiB of memory together (--services-memory-mib); one that does not say has %d MiB",
				m.ServicesMemoryBytes>>20, ServiceMemory>>20)}
		}
	}
	return nil
}

// Share is the most CPU of a step's container and of each of its services, in thousandths. Together they are never more than the Station's most.
type Share struct {
	Step     int64
	Services []int64
}

// asked is the CPU a step and its services name, together.
func asked(s Step) int64 {
	sum := s.Size.CPULimit()
	for _, v := range s.Services {
		sum += int64(v.CPUMillis)
	}
	return sum
}

// Share divides the most a step may use between it and its services. What each names, it gets. The services that name none have ServiceCPUMillis
// each, or less when that would be more than half of what is left for a step that names none either; such a step has the rest, up to standard,
// what the operator gives every step.
func (m Most) Share(s Step, standard int64) Share {
	left := m.CPUMillis - asked(s)
	var silent int64
	for _, v := range s.Services {
		if v.CPUMillis == 0 {
			silent++
		}
	}
	out := Share{Step: s.Size.CPULimit(), Services: make([]int64, 0, len(s.Services))}
	var each int64
	if silent > 0 {
		forThem := left
		if out.Step == 0 {
			forThem = left / 2
		}
		each = min(ServiceCPUMillis, forThem/silent)
	}
	for _, v := range s.Services {
		if v.CPUMillis == 0 {
			out.Services = append(out.Services, each)
			continue
		}
		out.Services = append(out.Services, int64(v.CPUMillis))
	}
	if out.Step == 0 {
		out.Step = min(standard, left-each*silent)
	}
	return out
}

// least is the smallest share.
func (s Share) least() int64 {
	least := s.Step
	for _, v := range s.Services {
		least = min(least, v)
	}
	return least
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
