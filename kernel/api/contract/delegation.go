package contract

import "slices"

const delegationKey = "x-launchway-delegation"

// The areas of a delegation. An operation of AreaGeneral is covered only by a delegation of everything.
const (
	AreaSecrets  = "secrets"
	AreaStations = "stations"
	AreaGeneral  = "general"
)

// DelegationMark is what an operation says about delegations: the area in which one may stand in for a person, or why none may.
type DelegationMark struct {
	Area   string
	Person string
	// Irreversible says that what the operation does cannot be undone, although its safety does not say destructive: a delegation
	// covers it only when its maker said the word.
	Irreversible bool
}

// Delegable says whether a delegation may stand in for the person this operation asks for.
func (o Operation) Delegable() bool { return o.Delegation != nil && o.Delegation.Area != "" }

// delegation holds the mark to one of its two shapes, and an allowed one to an operation of an Organization that changes
// something: nothing else reaches the transaction in which the delegation is read again. That every decision and destructive operation
// of the product says one is held by a test over the real contract.
func (l *linter) delegation(id string, op Operation) {
	m := op.Delegation
	switch {
	case m == nil:
	case (m.Area == "") == (m.Person == ""):
		l.add(id, "delegation", "%s says either area or person, with a reason", delegationKey)
	case m.Area != "" && !slices.Contains([]string{AreaSecrets, AreaStations, AreaGeneral}, m.Area):
		l.add(id, "delegation", "%q is no area of a delegation", m.Area)
	case m.Area != "" && (op.Scope != "organization" || op.Auth != "required" || op.Safe() || op.NoUnit || op.Credential != CredentialPerson):
		l.add(id, "delegation", "a delegation stands in only for a person who changes something in an Organization")
	}
}
