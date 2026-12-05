package store

// Every PostgreSQL advisory lock of the server is named here, and nowhere else: the numbers are one key space for the whole
// database, so a number chosen in two places is one lock. internal/archtest refuses a pg_advisory call with a literal number
// outside this file, and locks_test.go refuses two names with one number.
//
// Two forms exist and cannot overlap: the one-number (bigint) form, for the fixed locks below, and the two-number form, whose first
// number is a class: LockClassKeyed for locks keyed by text (LockKeys; a name chosen by a tenant is hashed into the second number of
// the class, so it can never equal a fixed lock), and LockClassOnline for the steps of online migrations (the second number is the
// migration's number times a hundred plus the step's place in it). The classes differ from each other and from the class the database
// adapter's session lock uses.
const (
	LockMigrate          = 7123401 // servers starting together take turns at the schema (session lock)
	LockContractIdentity = 7123402
	LockAudit            = 7123403 // the audit chain's tail (transaction lock): stored evidence, so its number never changes
	LockPrune            = 7123404 // the reaper (session lock)
	LockChain            = 7123405 // the audit chain's checker (session lock)
	LockContractPulls    = 7123406
	LockContractGitRest  = 7123407
	LockContractRunners  = 7123408
	LockContractWork     = 7123409
	LockContractSettings = 7123410 // was 7123403, which is the audit's
	LockContractGit      = 7123411 // was 7123404, which is the reaper's
	LockContractGitRules = 7123412 // was 7123405, which is the audit checker's
	LockScaling          = 7123413 // the one server that changes Station counts (session lock); was 7123403, which is the audit's
	// LockScalingLegacy is what servers before LockScaling used for the scaling leader. A server that takes the leadership
	// first looks that the old number is free (see Leader), so a rolling upgrade has one leader and not two. Remove it, and
	// the look, once no server older than the change that introduced LockScaling may run against the database (the lowest
	// schema a build may run against has been raised past it).
	LockScalingLegacy = 7123403
)

// LockClassKeyed is the first number of every lock keyed by text (LockKeys). It is not the class pgsession uses (0x4C574442).
const LockClassKeyed = 0x4C575F4B // "LW_K"

// LockClassOnline is the first number of the locks of online migration steps (internal/store/online): the second is the migration's
// number times a hundred plus the step's place in it. A session lock, held for as long as the step runs, so that a second server
// cannot start the same DDL even if it took the job's lease (a clock, a pause, a partition).
const LockClassOnline = 0x4C575F4F // "LW_O"

// LockClassTestServer is the first number of the test database helpers' own two-number locks (internal/testdb, which may not
// import this package, so its constant is checked against this one by internal/archtest). Test support only: the server never
// takes a lock of this class.
const LockClassTestServer = 19543

// FixedLocks lists the fixed locks by name, for the tests that check them.
var FixedLocks = map[string]int{
	"LockMigrate": LockMigrate, "LockContractIdentity": LockContractIdentity, "LockAudit": LockAudit, "LockPrune": LockPrune,
	"LockChain": LockChain, "LockContractPulls": LockContractPulls, "LockContractGitRest": LockContractGitRest,
	"LockContractRunners": LockContractRunners, "LockContractWork": LockContractWork, "LockContractSettings": LockContractSettings,
	"LockContractGit": LockContractGit, "LockContractGitRules": LockContractGitRules, "LockScaling": LockScaling,
}
