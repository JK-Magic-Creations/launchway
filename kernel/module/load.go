package module

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// ErrManifest means a manifest, or the set of them, is not one the kernel loads. The error says which module and what.
var ErrManifest = errors.New("module: the manifest is not allowed")

var (
	moduleName  = regexp.MustCompile(`^[a-z][a-z0-9]{1,30}$`)
	jobKindName = regexp.MustCompile(`^[a-z][a-z0-9]*\.[a-z][a-z0-9_-]{0,63}$`)
	settingName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	healthName  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	// migration is the name of a migration file as the data layer's runner reads it: the plain form, the one that runs outside a
	// transaction (.notx.sql) and the index built partition by partition (.partitioned.sql). A test holds the two to one list.
	migration = regexp.MustCompile(`^([0-9]{4})_[a-z][a-z0-9_]*?(\.notx|\.partitioned)?\.sql$`)
)

// reserved are the names a module cannot take: the kernel's own parts, its database schema and the database's own.
func reserved() []string {
	return []string{"api", "blob", "crypt", "data", "jobs", "kernel", "module", "profile", "public", "records", "tenancy", "work",
		"admin", "spawn", "proc", "information_schema", "pg_catalog", "pg_toast", "sqlc", "core",
		// The owners of the kernel's own kinds of job and of entry: a module of the same name could enqueue or record as them.
		"access", "orgs", "organization", "projects", "trail", "stations", "operator", "keys", "events", "observe", "storage", "expression"}
}

// Set is the modules of a server, checked and in the order they start: a module after every module it needs, and modules that
// need nothing of each other in the order of their names, so the order is the same on every server and every start.
type Set struct {
	mods      []Module
	manifests []Manifest
	// cell are the cell's values of the settings, by module and name, in their kept form (Configure).
	cell map[string]map[string]string
	// lookups are the functions modules bound for the lookups they declared, by kind.
	lookups map[string]LookupFunc
	// byKey are the functions modules bound to find the thing of a lookup by its key, by kind.
	byKey map[string]LookupByKeyFunc
	// reports are the functions modules bound for the reports they take, by kind.
	reports map[string]ReportFunc
}

// Load checks the manifests of the modules, one by one and together, and puts them in their order. It refuses (ErrManifest) a
// name that is badly formed, reserved or taken twice; a need that names no module, or needs that make a cycle; a kind of entry, of
// job or of stored object that is not the module's own (by its prefix), declared twice or badly formed; migrations that are not
// a directory of NNNN_name.sql files numbered 0001 upward without a gap; a contract that is not the module's own part, or whose
// operations or names collide with another's when merged; a setting or a health check badly named or named twice; bookkeeping
// outside the module's schema; and a module that keeps data (migrations or kinds of stored object) with no part in deletion.
func Load(mods ...Module) (*Set, error) {
	byName := map[string]Manifest{}
	keep := map[string]Module{}
	for _, m := range mods {
		if m == nil {
			return nil, fmt.Errorf("%w: a module is nil", ErrManifest)
		}
		man := m.Manifest()
		if err := checkManifest(man); err != nil {
			return nil, err
		}
		if _, dup := byName[man.Name]; dup {
			return nil, fmt.Errorf("%w: two modules are named %s", ErrManifest, man.Name)
		}
		byName[man.Name] = man
		keep[man.Name] = m
	}
	order, err := startOrder(byName)
	if err != nil {
		return nil, err
	}
	s := &Set{lookups: map[string]LookupFunc{}, byKey: map[string]LookupByKeyFunc{}, reports: map[string]ReportFunc{}}
	for _, name := range order {
		s.mods = append(s.mods, keep[name])
		s.manifests = append(s.manifests, byName[name])
	}
	if err = s.checkTogether(); err != nil {
		return nil, err
	}
	return s, nil
}

func checkManifest(m Manifest) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: module %s: %s", ErrManifest, m.Name, fmt.Sprintf(format, args...))
	}
	switch {
	case !moduleName.MatchString(m.Name):
		return bad("the name is not 2 to 31 lower-case letters and digits starting with a letter")
	case slices.Contains(reserved(), m.Name):
		return bad("the name is the kernel's")
	case strings.TrimSpace(m.Explain) == "":
		return bad("it says nothing of what it is for (Explain)")
	case (m.Migrations != nil || len(m.Blobs) > 0) && m.Participant == nil:
		return bad("it keeps data of Organizations and has no part in their deletion (Participant)")
	}
	for _, check := range []func(Manifest) error{checkNeeds, checkMigrations, checkRecords, checkJobs, checkSignals, checkLookups, checkReports, checkItems, checkBlobs, checkResources, checkGraph, checkSettings, checkBookkeeping, checkDecisions, checkSealed, checkBlind, checkHealth} {
		if err := check(m); err != nil {
			return fmt.Errorf("%w: module %s: %w", ErrManifest, m.Name, err)
		}
	}
	return nil
}

func checkNeeds(m Manifest) error {
	seen := map[string]bool{}
	for _, n := range m.Needs {
		switch {
		case n == m.Name:
			return errors.New("it needs itself")
		case seen[n]:
			return fmt.Errorf("it needs %s twice", n)
		}
		seen[n] = true
	}
	return nil
}

// checkMigrations reads the directory of migrations: NNNN_name.sql files (or NNNN_name.notx.sql, NNNN_name.partitioned.sql),
// numbered from 0001 with no gap and no number twice, and nothing else in it.
func checkMigrations(m Manifest) error {
	if m.Migrations == nil {
		return nil
	}
	if m.Migrations.FS == nil {
		return errors.New("its migrations have no files")
	}
	dir := m.Migrations.Dir
	if dir == "" {
		dir = "migrations"
	}
	list, err := fs.ReadDir(m.Migrations.FS, dir)
	if err != nil {
		return fmt.Errorf("its migrations cannot be read: %w", err)
	}
	if len(list) == 0 {
		return errors.New("its migrations are an empty directory")
	}
	for i, e := range list {
		match := migration.FindStringSubmatch(e.Name())
		if e.IsDir() || match == nil {
			return fmt.Errorf("its migrations hold %s, which is not a NNNN_name.sql, NNNN_name.notx.sql or NNNN_name.partitioned.sql file", e.Name())
		}
		if n, err := strconv.Atoi(match[1]); err != nil || n != i+1 {
			return fmt.Errorf("its migration %s is not number %04d: they are numbered from 0001 with no gap", e.Name(), i+1)
		}
	}
	return nil
}

func checkRecords(m Manifest) error {
	r := entry.NewRegistry()
	if err := r.Declare(m.Name, m.Records...); err != nil {
		return fmt.Errorf("its kinds of entry: %w", err)
	}
	return nil
}

func checkJobs(m Manifest) error {
	seen := map[string]bool{}
	for _, j := range m.Jobs {
		switch {
		case !jobKindName.MatchString(j.Kind) || !strings.HasPrefix(j.Kind, m.Name+"."):
			return fmt.Errorf("the kind of job %q is not its name, a dot and a lower-case name", j.Kind)
		case seen[j.Kind]:
			return fmt.Errorf("the kind of job %s is declared twice", j.Kind)
		case strings.TrimSpace(j.Explain) == "":
			return fmt.Errorf("the kind of job %s says nothing of what it does", j.Kind)
		}
		seen[j.Kind] = true
	}
	if m.PlaceJob != "" && !seen[m.PlaceJob] {
		return fmt.Errorf("the job that places its resources, %q, is not one of its jobs", m.PlaceJob)
	}
	return nil
}

func checkItems(m Manifest) error {
	seen := map[string]bool{}
	for _, it := range m.Items {
		switch {
		case !strings.HasPrefix(it.Kind, m.Name+".") || !stations.ValidKind(it.Kind):
			return fmt.Errorf("the kind of station item %q is not its name, a dot and a lower-case code", it.Kind)
		case seen[it.Kind]:
			return fmt.Errorf("the kind of station item %s is declared twice", it.Kind)
		case strings.TrimSpace(it.Explain) == "":
			return fmt.Errorf("the kind of station item %s says nothing of what a Station does with it", it.Kind)
		case it.OnLost != "" && !strings.HasPrefix(it.OnLost, m.Name+"."):
			return fmt.Errorf("the kind of station item %s names %s as its lost job, which is another module's kind of job", it.Kind, it.OnLost)
		case it.OnLost != "" && !slices.ContainsFunc(m.Jobs, func(j JobKind) bool { return j.Kind == it.OnLost }):
			return fmt.Errorf("the kind of station item %s names %s as its lost job, which the module does not declare in Jobs", it.Kind, it.OnLost)
		}
		if err := checkWrites(m, it); err != nil {
			return err
		}
		seen[it.Kind] = true
	}
	return nil
}

var writeName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// checkWrites checks the objects a Station may write for an item of the kind: a name that is a code and unique, a kind of stored object
// the module declares, and an integer setting of the module that bounds it.
func checkWrites(m Manifest, it ItemKind) error {
	seen := map[string]bool{}
	for _, w := range it.Writes {
		switch {
		case !writeName.MatchString(w.Name):
			return fmt.Errorf("the object %q a Station writes for %s is not a lower-case code", w.Name, it.Kind)
		case seen[w.Name]:
			return fmt.Errorf("the object %s a Station writes for %s is declared twice", w.Name, it.Kind)
		case !slices.ContainsFunc(m.Blobs, func(b blob.KindDecl) bool { return b.Kind == w.BlobKind }):
			return fmt.Errorf("the object %s a Station writes for %s is of kind %q, which the module does not declare in Blobs", w.Name, it.Kind, w.BlobKind)
		case !slices.ContainsFunc(m.Settings, func(s Setting) bool { return s.Name == w.MaxBytesSetting && s.Type == SettingInt }):
			return fmt.Errorf("the object %s a Station writes for %s is bounded by %q, which is not an integer setting of the module", w.Name, it.Kind, w.MaxBytesSetting)
		}
		seen[w.Name] = true
	}
	return nil
}

func checkBlobs(m Manifest) error {
	for _, b := range m.Blobs {
		if !strings.HasPrefix(b.Kind, m.Name+"-") {
			return fmt.Errorf("the kind of stored object %q does not start with its name and a dash", b.Kind)
		}
	}
	if err := blob.CheckKinds(m.Blobs); err != nil {
		return fmt.Errorf("its kinds of stored object: %w", err)
	}
	return nil
}

func checkResources(m Manifest) error {
	if err := projects.CheckKinds(m.Resources); err != nil {
		return fmt.Errorf("its kinds of resource: %w", err)
	}
	return nil
}

func checkSettings(m Manifest) error {
	seen := map[string]bool{}
	for _, s := range m.Settings {
		switch {
		case !settingName.MatchString(s.Name):
			return fmt.Errorf("the setting %q is not a lower-case name", s.Name)
		case seen[s.Name]:
			return fmt.Errorf("the setting %s is declared twice", s.Name)
		case strings.TrimSpace(s.Explain) == "":
			return fmt.Errorf("the setting %s says nothing of what it changes", s.Name)
		}
		if err := checkSetting(s); err != nil {
			return err
		}
		seen[s.Name] = true
	}
	return nil
}

// checkDecisions holds the permissions a module calls decisions to those its own contract declares.
func checkDecisions(m Manifest) error {
	if len(m.Decisions) == 0 {
		return nil
	}
	doc, err := contract.Merge(api.CoreContract(), contract.Fragment{Name: m.Name, Data: m.Contract})
	if err != nil {
		return err
	}
	for _, d := range m.Decisions {
		if !slices.ContainsFunc(doc.Permissions(), func(p contract.Permission) bool { return p.Name == d }) || !strings.HasPrefix(d, m.Name+".") {
			return fmt.Errorf("%s is no permission of the module's own contract", d)
		}
	}
	return nil
}

// isDecision says whether a module of the set declares the permission as one whose use is a decision (Manifest.Decisions).
func (s *Set) isDecision(permission string) bool {
	return slices.ContainsFunc(s.manifests, func(m Manifest) bool { return slices.Contains(m.Decisions, permission) })
}

// asks says whether the module of the name declares that it asks for the permission (Manifest.Asks).
func (s *Set) asks(name, permission string) bool {
	return slices.ContainsFunc(s.manifests, func(m Manifest) bool { return m.Name == name && slices.Contains(m.Asks, permission) })
}

// loaded says whether the permission is, by its name, one of a module of the set. A module may ask for a permission of one that is not here,
// which nobody holds then.
func (s *Set) loaded(permission string) bool {
	return slices.ContainsFunc(s.manifests, func(m Manifest) bool { return strings.HasPrefix(permission, m.Name+".") })
}

// checkAsks holds the marks of the operations and the questions of the modules to one answer of what a decision is: an operation that names a
// permission of Decisions is marked decision, and a permission that a module asks for and that guards an operation marked decision is in
// Decisions.
func (s *Set) checkAsks(doc *contract.Document) error {
	guards := map[string]string{} // a permission, and an operation marked decision that names it
	for _, op := range doc.Operations() {
		if op.Safety == contract.SafetyDecision {
			guards[op.Permission] = op.ID
		} else if s.isDecision(op.Permission) {
			return fmt.Errorf("%w: the operation %s names %s, whose use is a decision, and is marked %s", ErrManifest, op.ID, op.Permission, op.Safety)
		}
	}
	for _, m := range s.manifests {
		for _, p := range m.Asks {
			if _, known := doc.Permission(p); !known && s.loaded(p) {
				return fmt.Errorf("%w: module %s asks for %s, which the contract of its module does not declare", ErrManifest, m.Name, p)
			}
			if op, decides := guards[p]; decides && !s.isDecision(p) {
				return fmt.Errorf("%w: module %s asks for %s inside its work, which guards the decision %s and is not among the Decisions of its module", ErrManifest, m.Name, p, op)
			}
		}
	}
	return nil
}

// checkBookkeeping holds a module's bookkeeping to its own schema and to tables it can have: a module with no migrations has none.
func checkBookkeeping(m Manifest) error {
	seen := map[string]bool{}
	for _, b := range m.Bookkeeping {
		switch {
		case m.Migrations == nil:
			return fmt.Errorf("it declares %s bookkeeping and has no tables", b.Table)
		case !strings.HasPrefix(b.Table, m.Name+".") || strings.Count(b.Table, ".") != 1:
			return fmt.Errorf("the bookkeeping table %q is not one of its own schema", b.Table)
		case seen[b.Table]:
			return fmt.Errorf("the bookkeeping table %s is declared twice", b.Table)
		case strings.TrimSpace(b.Reason) == "":
			return fmt.Errorf("the bookkeeping table %s has no reason", b.Table)
		}
		seen[b.Table] = true
	}
	return nil
}

func checkHealth(m Manifest) error {
	seen := map[string]bool{}
	for _, h := range m.Health {
		if !healthName.MatchString(h) || seen[h] {
			return fmt.Errorf("the health check %q is badly named or named twice", h)
		}
		seen[h] = true
	}
	return nil
}

// startOrder puts the modules in the order they start: each after what it needs, and otherwise by name. A need of a module that is
// not there, or a cycle, is refused.
func startOrder(byName map[string]Manifest) ([]string, error) {
	names := make([]string, 0, len(byName))
	for n, m := range byName {
		names = append(names, n)
		for _, need := range m.Needs {
			if _, ok := byName[need]; !ok {
				return nil, fmt.Errorf("%w: module %s needs %s, which is not loaded", ErrManifest, n, need)
			}
		}
	}
	slices.Sort(names)
	var order []string
	placed := map[string]bool{}
	for len(order) < len(names) {
		progressed := false
		for _, n := range names {
			if placed[n] {
				continue
			}
			ready := true
			for _, need := range byName[n].Needs {
				ready = ready && placed[need]
			}
			if ready {
				order = append(order, n)
				placed[n] = true
				progressed = true
				break
			}
		}
		if !progressed {
			return nil, fmt.Errorf("%w: the needs of the modules make a cycle", ErrManifest)
		}
	}
	return order, nil
}

// checkTogether checks what only the whole set can say: the kinds of entry are declared once across modules (each module's own
// prefix already keeps them apart), and the contract parts merge with the core's and each other's without a collision.
func (s *Set) checkTogether() error {
	r := entry.NewRegistry()
	for _, m := range s.manifests {
		if err := r.Declare(m.Name, m.Records...); err != nil {
			return fmt.Errorf("%w: module %s: %w", ErrManifest, m.Name, err)
		}
	}
	if err := s.checkSubscriptions(); err != nil {
		return err
	}
	if err := s.checkGraphEnds(KernelGraph()); err != nil {
		return err
	}
	doc, err := contract.Merge(api.CoreContract(), s.Fragments()...)
	if err != nil {
		return fmt.Errorf("%w: the contract: %w", ErrManifest, err)
	}
	if err = s.checkAsks(doc); err != nil {
		return err
	}
	owner := map[string]string{}
	for _, m := range s.manifests {
		for _, it := range m.Items {
			if other, dup := owner[it.Kind]; dup {
				return fmt.Errorf("%w: the kind of station item %s is declared by module %s and by module %s", ErrManifest, it.Kind, other, m.Name)
			}
			owner[it.Kind] = m.Name
		}
	}
	return nil
}

// ItemKinds are the kinds of station item the modules declare, each with the name of its module (for the queue's ModuleKinds).
func (s *Set) ItemKinds() map[string]string {
	out := map[string]string{}
	for _, m := range s.manifests {
		for _, it := range m.Items {
			out[it.Kind] = m.Name
		}
	}
	return out
}

// LostHandlers maps each kind of station item that names a lost job (ItemKind.OnLost) to that job's kind: the kernel hands an item of
// the kind that a claim failed as lost to the job, and no other.
func (s *Set) LostHandlers() map[string]string {
	out := map[string]string{}
	for _, m := range s.manifests {
		for _, it := range m.Items {
			if it.OnLost != "" {
				out[it.Kind] = it.OnLost
			}
		}
	}
	return out
}

// Fragments are the modules' parts of the contract, in the start order, for the API part to merge with its core.
func (s *Set) Fragments() []contract.Fragment {
	var out []contract.Fragment
	for _, m := range s.manifests {
		if len(m.Contract) > 0 {
			out = append(out, contract.Fragment{Name: m.Name, Data: m.Contract})
		}
	}
	return out
}

// Names are the modules' names in the start order.
func (s *Set) Names() []string {
	out := make([]string, 0, len(s.manifests))
	for _, m := range s.manifests {
		out = append(out, m.Name)
	}
	return out
}

// Manifests are the modules' manifests in the start order.
func (s *Set) Manifests() []Manifest { return slices.Clone(s.manifests) }
