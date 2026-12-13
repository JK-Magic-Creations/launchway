package operate

// Err is an error of the jobs part. Match it with errors.Is; the text is for people.
type Err string

// Error is the text of the error.
func (e Err) Error() string { return string(e) }

// The errors a caller can meet.
const (
	// ErrWrongOrganization means a scope was given in a transaction bound to another Organization.
	ErrWrongOrganization Err = "jobs: the scope is not the transaction's Organization"
	// ErrHung is what the Observer is told when the run of a singleton showed no progress for Config.Hang.
	ErrHung Err = "jobs: a singleton's run showed no progress"
	// ErrIgnoredStop is what Stop reports to the Observer when work of the cell (a schedule's run or a singleton's) did not end when
	// told to: it is left behind, so the stop is not held up by it.
	ErrIgnoredStop Err = "jobs: cell work ignored the stop"
	// ErrInvalid means an argument the part refuses: an empty or too long name, a payload that is not JSON, a period too short.
	ErrInvalid Err = "jobs: invalid argument"
	// ErrPayloadTooLarge means a payload over MaxPayloadBytes.
	ErrPayloadTooLarge Err = "jobs: the payload is too large"
	// ErrLeaseLost means the lease of a job, a schedule or a singleton is no longer the caller's: it ended or another server
	// took the work. Whatever the caller wrote in the same transaction is rolled back.
	ErrLeaseLost Err = "jobs: the lease was lost"
	// ErrUnknownKind means a kind that is not registered.
	ErrUnknownKind Err = "jobs: the kind is not registered"
	// ErrSealed means a registration after the registry was handed to a queue.
	ErrSealed Err = "jobs: the registry is in use and takes no more registrations"
	// ErrDuplicateName means a name registered twice.
	ErrDuplicateName Err = "jobs: the name is already registered"
	// ErrNoCell means a queue made without a cell.
	ErrNoCell Err = "jobs: a queue needs a cell"
	// ErrNoRegistry means a queue made without a registry.
	ErrNoRegistry Err = "jobs: a queue needs a registry"
	// ErrNoCrypt means a queue made without the key service that seals the arguments and the errors of jobs.
	ErrNoCrypt Err = "jobs: a queue needs a key service to seal what jobs carry"
	// ErrNoUnits means a queue made without the recorder and the end check of the units of work its handlers are given.
	ErrNoUnits Err = "jobs: a queue needs a recorder and an end check for the units of work of jobs"
	// ErrNoClock means a queue made without the clock that measures how long things took.
	ErrNoClock Err = "jobs: a queue needs a clock"
	// ErrNotPeriodic means Subscribe for a kind that has no per-Organization schedule.
	ErrNotPeriodic Err = "jobs: the kind has no schedule of its own for each Organization"
	// ErrStopSchedule is what a handler of a per-Organization schedule returns to end the schedule for its Organization: the
	// job counts as done and no next run is made.
	ErrStopSchedule Err = "jobs: stop the schedule for this Organization"
	// ErrStarted means Start called twice for one queue.
	ErrStarted Err = "jobs: the queue is already started"
)
