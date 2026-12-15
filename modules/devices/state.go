package devices

import "slices"

// State is the enrollment state of a device.
type State string

// The enrollment states. A device is made invited; retired is the end.
const (
	// Invited means an enrollment link, code or automatic enrollment entry exists.
	Invited State = "invited"
	// Enrolling means the device has started to enroll and not finished.
	Enrolling State = "enrolling"
	// Enrolled means the device is managed at its control level.
	Enrolled State = "enrolled"
	// Unenrolled means the device left management.
	Unenrolled State = "unenrolled"
	// Lost means the device was reported lost.
	Lost State = "lost"
	// Erased means the device was erased.
	Erased State = "erased"
	// Retired means the device was taken out of service.
	Retired State = "retired"
)

// States are the enrollment states, in the order a device moves through them.
func States() []State {
	return []State{Invited, Enrolling, Enrolled, Unenrolled, Lost, Erased, Retired}
}

func (s State) valid() bool { return slices.Contains(States(), s) }

// steps are the changes of state the machine allows. A device that left management or was erased enrolls again as the same asset,
// through a new invitation or by starting at once; a device reported lost is found again as enrolled; a retired device never
// changes.
func steps(from State) []State {
	switch from {
	case Invited:
		return []State{Enrolling, Retired}
	case Enrolling:
		return []State{Enrolled, Invited, Retired}
	case Enrolled:
		return []State{Unenrolled, Lost, Erased, Retired}
	case Unenrolled, Erased:
		return []State{Invited, Enrolling, Retired}
	case Lost:
		return []State{Enrolled, Erased, Retired}
	}
	return nil
}

// CanChange says whether the machine allows a device to move from one state to another.
func CanChange(from, to State) bool { return slices.Contains(steps(from), to) }

// byHand are the changes a person may make through the API: reporting a device lost or found, and retiring it. The others record
// that the device itself did something (it enrolled, it left management, it was erased), which only the device server may say;
// a person who could say them could make a device count as managed, or as erased, with nothing behind it.
func byHand(from, to State) bool {
	switch {
	case to == Retired:
		return from != Retired
	case from == Enrolled && to == Lost, from == Lost && to == Enrolled:
		return true
	}
	return false
}

// needsReason says whether a change to the state must say why: a loss and a retirement are what an audit asks about.
func needsReason(to State) bool { return to == Lost || to == Retired }
