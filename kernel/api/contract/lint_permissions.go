package contract

import (
	"slices"
	"strings"
)

// The keys of the contract that say who may call an operation.
const (
	permissionsKey = "x-launchway-permissions"
	permissionKey  = "x-launchway-permission"
	acceptsKey     = "x-launchway-credential"
	bearerKey      = "x-launchway-bearer"
	issuesKey      = "x-launchway-issues-credential"
)

// The kinds of credential a route accepts: an operator's session, a person's, a Station's signed request, or a role replica's. A route accepts one
// kind only, so a credential of another kind is refused as no credential at all.
const (
	CredentialOperator = "operator"
	CredentialPerson   = "person"
	CredentialStation  = "station"
	CredentialRole     = "role"
)

// Where a permission of the catalogue is held: in an Organization, by its members through their roles; in the installation, by its
// operators; or by Stations, which hold it as Stations and no role holds it.
const (
	HeldInOrganization = "organization"
	HeldInInstallation = "installation"
	HeldByStations     = "station"
	HeldByRoles        = "role"
	// StandingLimited says a replica that is pending, or whose key ended within the grace, may call the route when the server allows
	// it for that standing; StandingFull that only an active replica with a key within its life may.
	StandingLimited = "limited"
	StandingFull    = "full"
)

// RoleOwner is the built-in role that holds every permission of an Organization.
const RoleOwner = "owner"

// BuiltInRoles are the roles every Organization has. The list is closed: a permission names the built-in roles that hold it, from
// this list, and a new role is a change to the identity part and to this list together.
func BuiltInRoles() []string {
	return []string{"viewer", "reporter", "developer", "maintainer", RoleOwner, "people_admin", "billing", "auditor"}
}

// Permission is one entry of the catalogue of permissions.
type Permission struct {
	// Name is <resource>.<verb>, such as audit.read.
	Name string
	// Description says what the permission allows.
	Description string
	// Held is where it is held: HeldInOrganization, HeldInInstallation or HeldByStations.
	Held string
	// Roles are the built-in roles that hold it, for one held in an Organization (Owner always among them); none for one held in
	// the installation, which only operators hold, and none for one held by Stations.
	Roles []string
	// Kind is the kind of role server whose replicas hold a permission held by replicas: "any" for one every replica holds, else the
	// role the permission is for.
	Kind string
}

// Permissions returns the catalogue, by name.
func (d *Document) Permissions() []Permission {
	all := getNode(d.root, permissionsKey)
	out := make([]Permission, 0, len(all))
	for _, name := range sortedKeys(all) {
		e := getNode(all, name)
		out = append(out, Permission{Name: name, Description: getString(e, "description"), Held: getString(e, "held"), Roles: getStrings(e, "roles"), Kind: getString(e, "kind")})
	}
	return out
}

// FragmentPermissions returns the names of the permissions a module's fragment declares, by name: none for no fragment.
func FragmentPermissions(fragment []byte) ([]string, error) {
	if len(fragment) == 0 {
		return nil, nil
	}
	tree, err := readTree(fragment)
	if err != nil {
		return nil, err
	}
	return sortedKeys(getNode(tree, permissionsKey)), nil
}

// Permission returns the entry of the catalogue with this name.
func (d *Document) Permission(name string) (Permission, bool) {
	for _, p := range d.Permissions() {
		if p.Name == name {
			return p, true
		}
	}
	return Permission{}, false
}

// catalogue checks each entry of the catalogue: a name in the grammar, a description, where it is held, and the built-in roles that
// hold it: Owner and others of the closed list for one held in an Organization, none for one held in the installation or by
// Stations.
func (l *linter) catalogue() {
	all := getNode(l.doc.root, permissionsKey)
	for _, name := range sortedKeys(all) {
		e, ok := all[name].(node)
		if !ok {
			l.add("", "permissions", "permission %s is an object", name)
			continue
		}
		l.catalogueEntry(name, e)
	}
}

// catalogueEntry checks one entry of the catalogue.
func (l *linter) catalogueEntry(name string, e node) {
	for _, k := range sortedKeys(e) {
		if k != "description" && k != "held" && k != "roles" && k != "kind" {
			l.add("", "permissions", "permission %s has the key %s; an entry has description, held, roles and, for one held by replicas, kind", name, k)
		}
	}
	p := Permission{Name: name, Description: getString(e, "description"), Held: getString(e, "held"), Roles: getStrings(e, "roles"), Kind: getString(e, "kind")}
	if !permissionGrammar().MatchString(name) {
		l.add("", "permissions", "permission %s must be <resource>.<verb> in lower-case words", name)
	}
	if len(p.Description) < 20 {
		l.add("", "permissions", "permission %s needs a description of at least 20 characters", name)
	}
	l.heldBy(name, p, e)
	for _, r := range getList(e, "roles") {
		s, isText := r.(string)
		if !isText || !slices.Contains(BuiltInRoles(), s) {
			l.add("", "permissions", "permission %s names a role that is not one of %s", name, strings.Join(BuiltInRoles(), ", "))
		}
	}
}

// heldBy checks where a permission is held against the roles that hold it: Owner and others for one held in an Organization, no role
// for one held in the installation or by Stations.
func (l *linter) heldBy(name string, p Permission, e node) {
	switch p.Held {
	case HeldInOrganization:
		if !slices.Contains(p.Roles, RoleOwner) {
			l.add("", "permissions", "permission %s is held in an Organization, and Owner holds it", name)
		}
	case HeldInInstallation:
		if len(getList(e, "roles")) != 0 {
			l.add("", "permissions", "permission %s is held in the installation, by operators only, so no role of an Organization holds it", name)
		}
	case HeldByStations:
		if len(getList(e, "roles")) != 0 {
			l.add("", "permissions", "permission %s is held by Stations, so no role of an Organization holds it", name)
		}
	case HeldByRoles:
		if len(getList(e, "roles")) != 0 {
			l.add("", "permissions", "permission %s is held by replicas of role servers, so no role of an Organization holds it", name)
		}
		l.replicaKind(name, p)
	default:
		l.add("", "permissions", "permission %s is held in the %s, in the %s, by Stations (%s) or by replicas of role servers (%s)", name, HeldInOrganization, HeldInInstallation, HeldByStations, HeldByRoles)
	}
}

// The permissions held by replicas of role servers: PermissionReplica for the operations every replica calls, and a permission of the
// name PermissionReplica + "." + kind for those of the replicas of one kind of role server, so a replica of one kind never passes the
// route of another.
const (
	PermissionReplica = "roles.replica"
	// KindAny is the kind of the permission every replica holds.
	KindAny = "any"
)

// replicaKind holds a permission held by replicas to its name and its kind: the kind says whom it is for, and the name carries it.
func (l *linter) replicaKind(name string, p Permission) {
	kind, isKind := strings.CutPrefix(name, PermissionReplica+".")
	switch {
	case name == PermissionReplica && p.Kind != KindAny:
		l.add("", "permissions", "permission %s is held by every replica and says kind: %s", name, KindAny)
	case name != PermissionReplica && !isKind:
		l.add("", "permissions", "a permission held by replicas of role servers is named %s or %s.<kind>", PermissionReplica, PermissionReplica)
	case isKind && p.Kind != kind:
		l.add("", "permissions", "permission %s is for the replicas of one kind of role server and says kind: %s", name, kind)
	}
}

// role holds a route a replica calls to what the server needs to judge it: how far a replica that is pending or whose key ended may
// call it (x-launchway-role-standing: limited or full, so a new route is never reached by a limited replica by being left out), and,
// for one that changes anything, the gate that makes a replay of it do nothing (x-launchway-replay-gate: the name of what refuses a
// second effect in the database), unless the route takes an idempotency key the server stores.
func (l *linter) role(id string, op Operation) {
	if op.Credential != CredentialRole {
		if op.RoleStanding != "" || op.ReplayGate != "" {
			l.add(id, "role", "x-launchway-role-standing and x-launchway-replay-gate are for a route a replica calls")
		}
		return
	}
	if op.RoleStanding != StandingLimited && op.RoleStanding != StandingFull {
		l.add(id, "role", "a route a replica calls says x-launchway-role-standing: %s or %s", StandingLimited, StandingFull)
	}
	if !op.Safe() && op.Idempotency != "required" && op.ReplayGate == "" {
		l.add(id, "role", "a route a replica calls that changes something names x-launchway-replay-gate, the database gate that makes a replay of it do nothing, or requires an idempotency key")
	}
}

// credential holds x-launchway-credential to its one place: every route outside any Organization that needs authentication names
// the one kind of credential it accepts; a route inside an Organization accepts a person's, or a Station's when it says so; a route
// open to all names none.
func (l *linter) credential(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	_, declared := raw[acceptsKey]
	switch {
	case op.Auth != "required" && declared:
		l.add(id, "credential", "a route open to all accepts no credential")
	case op.Auth != "required":
	case op.Scope == "organization" && op.Credential != CredentialPerson && op.Credential != CredentialStation:
		l.add(id, "credential", "a route inside an Organization accepts a %s's credential, or a %s's when it says %s: %s", CredentialPerson, CredentialStation, acceptsKey, CredentialStation)
	case op.Scope == "organization":
	case op.Credential != CredentialOperator && op.Credential != CredentialPerson && op.Credential != CredentialRole:
		l.add(id, "credential", "a route outside any Organization that needs authentication says %s: %s, %s or %s", acceptsKey, CredentialOperator, CredentialPerson, CredentialRole)
	}
	l.held(id, op)
	l.role(id, op)
}

// bearer holds x-launchway-bearer to where a bearer token may be used: it is the value true, on a route that needs authentication
// and is no step of a ceremony, either a person's route inside an Organization (an API token) or an operator's route outside every
// Organization (a host-issued credential). A person's route that asks for a step-up never accepts one, since a token carries no
// passkey assertion, so no operation that makes a token accepts a token (it is a step-up operation); and the routes of the person's
// own account and of the identity part's sign-in and recovery never do either; nor does one marked x-launchway-issues-credential,
// which hands out a secret, and a credential never makes another.
func (l *linter) bearer(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	l.issuesMark(id, raw)
	v, declared := raw[bearerKey]
	if !declared {
		return
	}
	switch {
	case !isTrue(v):
		l.add(id, "bearer", "%s is the value true, or is left out", bearerKey)
	case op.Auth != "required" || op.Ceremony != "" || op.Class == CeremonyClass:
		l.add(id, "bearer", "only a route that needs authentication and is no step of a ceremony accepts a bearer token")
	case op.Scope == "organization" && op.Credential == CredentialPerson && op.StepUp != 0:
		l.add(id, "bearer", "a person's route that asks for a recent passkey accepts no bearer token: a token carries no passkey")
	case op.IssuesCredential:
		l.add(id, "bearer", "an operation that makes a credential accepts no bearer token: a token never makes one")
	case op.Scope == "organization" && op.Credential == CredentialPerson, op.Scope == "global" && op.Credential == CredentialOperator:
		if ownsIdentity(op.Path) {
			l.add(id, "bearer", "a route of the identity part or of the caller's own account accepts no bearer token")
		}
	default:
		l.add(id, "bearer", "a bearer token is accepted on a person's route inside an Organization or an operator's route outside every Organization, not here")
	}
}

// issuesMark holds x-launchway-issues-credential to the value true.
func (l *linter) issuesMark(id string, raw map[string]any) {
	if v, marked := raw[issuesKey]; marked && !isTrue(v) {
		l.add(id, "bearer", "%s is the value true, or is left out", issuesKey)
	}
}

// held requires the permission an authenticated route needs and holds it to where it is held: a route inside an Organization names
// a permission held in an Organization, and one that accepts a Station's credential names one held by Stations, which no person's
// route may name; an operator's route names one held in the installation; a person's route outside any Organization is the
// person's own account and names none.
func (l *linter) held(id string, op Operation) {
	if op.Auth != "required" {
		return
	}
	want := ""
	switch {
	case op.Scope == "organization" && op.Credential == CredentialStation:
		want = HeldByStations
	case op.Scope == "organization":
		want = HeldInOrganization
	case op.Credential == CredentialOperator:
		want = HeldInInstallation
	case op.Credential == CredentialRole:
		want = HeldByRoles
	}
	if want == "" {
		if op.Permission != "" {
			l.add(id, "permission", "a person's route outside any Organization is their own account and names no permission")
		}
		return
	}
	p, ok := l.doc.Permission(op.Permission)
	switch {
	case op.Permission == "":
		l.add(id, "permission", "the route needs %s, a permission held in the %s", permissionKey, want)
	case !ok:
		l.add(id, "permission", "permission %s is not in the catalogue (%s)", op.Permission, permissionsKey)
	case p.Held != want:
		l.add(id, "permission", "permission %s is held in the %s; this route needs one held in the %s", op.Permission, p.Held, want)
	}
}

// isTrue says whether a value of the document is the boolean true.
func isTrue(v any) bool {
	on, ok := v.(bool)
	return ok && on
}

// ownsIdentity says whether the path is a route of the identity part or of the caller's own account.
func ownsIdentity(path string) bool {
	return strings.HasPrefix(path, "/v1/access/") || path == "/v1/me" || strings.HasPrefix(path, "/v1/me/")
}
