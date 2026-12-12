package expression

// The time zone database is built into the program, so a machine that has none (a minimal container) gives the
// same answers for getHours('Europe/Paris') and the like as one that has.
import (
	_ "time/tzdata" // the zone database, so results never depend on the host
)
