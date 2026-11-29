package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Change records (docs/guide/changes.md): one row per change, made when a Launch goes to an Environment that asks for
// one, with a timeline. Every row belongs to one Base.

// The states of a change.
const (
	ChangeDraft             = "draft"
	ChangeAssess            = "assess"
	ChangeAwaitingClearance = "awaiting_clearance"
	ChangeAwaitingCAB       = "awaiting_cab"
	ChangeScheduled         = "scheduled"
	ChangeImplementing      = "implementing"
	ChangeWatching          = "watching"
	ChangeClosedSuccess     = "closed_success"
	ChangeClosedFailed      = "closed_failed"
	ChangeClosedRolledBack  = "closed_rolled_back"
	ChangeCancelled         = "cancelled"
	ChangeRecorded          = "recorded" // a link a person or a CMDB gave, with no Launch behind it
)

// The types of a change.
const (
	ChangeTypeStandard  = "standard"
	ChangeTypeNormal    = "normal"
	ChangeTypeEmergency = "emergency"
)

// Where a change came from, and who keeps it.
const (
	ChangeSourceLaunch    = "launch"
	ChangeSourceLink      = "link"
	ChangeProviderBuiltin = "builtin"
)

// How a change ended.
const (
	ChangeResultSucceeded   = "succeeded"
	ChangeResultFailed      = "failed"
	ChangeResultRolledBack  = "rolled_back"
	ChangeResultRejected    = "rejected"
	ChangeResultCancelled   = "cancelled"
	ChangeResultAbandoned   = "abandoned"
	ChangeResultCausedIssue = "caused_incident"
)

const changeEventsMax = 500

// ChangeOpen says whether a state is one in which the change is still going on.
func ChangeOpen(state string) bool {
	switch state {
	case ChangeDraft, ChangeAssess, ChangeAwaitingClearance, ChangeAwaitingCAB, ChangeScheduled, ChangeImplementing, ChangeWatching:
		return true
	}
	return false
}

// RiskFact is one rule that fired when a change was scored.
type RiskFact struct {
	Rule   string `json:"rule"`
	Weight int    `json:"weight"`
	Why    string `json:"why,omitempty"`
}

// ChangeFacts are what a change was judged from: the typed context risk rules and templates are written over.
type ChangeFacts struct {
	FilesChanged         int      `json:"files_changed"`
	Paths                []string `json:"paths"`
	Tests                string   `json:"tests"` // passed, failed or none
	TestsFailed          int      `json:"tests_failed"`
	FindingsCritical     int      `json:"findings_critical"`
	FindingsHigh         int      `json:"findings_high"`
	ChangeFailRate       float64  `json:"change_fail_rate_90d"`
	OutsideBusinessHours bool     `json:"outside_business_hours"`
	PlanDestroy          int      `json:"plan_destroy"`
	Kinds                []string `json:"kinds"`
	CleanLaunches        int      `json:"clean_launches"` // the last Launches of this Project here that closed clean, in a row
	KnownRange           bool     `json:"known_range"`    // whether the commit range (files, paths, authors) could be read, whole
	RangeNote            string   `json:"range_note,omitempty"`
}

// ChangeEvidence is what a change carries for an auditor.
type ChangeEvidence struct {
	Facts ChangeFacts `json:"facts"`
	// Mapped are the commit authors known as people, by their verified e-mail; Unmapped the e-mail addresses of those who are not.
	Mapped   []MappedAuthor `json:"mapped_authors,omitempty"`
	Unmapped []string       `json:"unmapped_authors,omitempty"`
	Steps    []StepFact     `json:"steps,omitempty"`
}

// StepFact is a step that ran before the Launch and what it reported.
type StepFact struct {
	Step   string `json:"step"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Change is a change record.
type Change struct {
	ID              string         `json:"id"`
	ExternalID      string         `json:"external_id,omitempty"`
	Provider        string         `json:"provider"`
	Project         string         `json:"project"`
	Repository      string         `json:"repository,omitempty"` // the Repository that was launched
	ComponentID     string         `json:"component_id,omitempty"`
	Environment     string         `json:"environment,omitempty"`
	Service         string         `json:"service,omitempty"`
	Tier            string         `json:"tier,omitempty"`
	RunID           string         `json:"run_id,omitempty"`
	RunNumber       int            `json:"run_number,omitempty"`
	StepID          string         `json:"step_id,omitempty"`
	DeploymentID    string         `json:"deployment_id,omitempty"`
	Version         string         `json:"version,omitempty"`
	PreviousVersion string         `json:"previous_version,omitempty"`
	CommitSHA       string         `json:"commit,omitempty"`
	Branch          string         `json:"branch,omitempty"`
	Summary         string         `json:"summary,omitempty"`
	Why             string         `json:"why,omitempty"`
	Type            string         `json:"type"`
	Mode            string         `json:"mode"`
	Receipt         bool           `json:"receipt"`
	State           string         `json:"state"`
	RiskScore       int            `json:"risk_score"`
	RiskLevel       string         `json:"risk_level,omitempty"`
	RiskReasons     []RiskFact     `json:"risk_reasons"`
	Starter         string         `json:"starter,omitempty"`
	Authors         []string       `json:"authors"`
	ApprovedBy      string         `json:"approval_note,omitempty"`
	Evidence        ChangeEvidence `json:"evidence"`
	BackOut         string         `json:"back_out,omitempty"`
	Result          string         `json:"result,omitempty"`
	ResultDetail    string         `json:"result_detail,omitempty"`
	RollbackRun     string         `json:"rollback_run,omitempty"`
	Source          string         `json:"source"`
	CreatedBy       string         `json:"created_by,omitempty"`
	CreatedAt       int64          `json:"created_at"`
	UpdatedAt       int64          `json:"updated_at"`
	ClosedAt        int64          `json:"closed_at,omitempty"`
	// EmergencyReason is why a change was declared an emergency; ReviewedBy, ReviewedAt and ReviewNote are the review
	// that must follow it.
	EmergencyReason string `json:"emergency_reason,omitempty"`
	EmergencyBy     string `json:"emergency_by,omitempty"` // the administrator who declared it
	ReviewedBy      string `json:"reviewed_by,omitempty"`
	ReviewedAt      int64  `json:"reviewed_at,omitempty"`
	ReviewNote      string `json:"review_note,omitempty"`
	// Template is the standard change a change matched; Needed is how many Clearances it asks for.
	Template string `json:"template,omitempty"`
	Needed   int    `json:"needed,omitempty"`
}

// ChangeEvent is one entry of a change's timeline.
type ChangeEvent struct {
	Seq    int    `json:"seq"`
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	Actor  string `json:"actor,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// ChangeListFilter narrows a list of changes; empty fields do not.
type ChangeListFilter struct {
	Project      string
	Repositories []string // only changes of these Repositories (nil: any)
	Environment  string
	State        string
	Open         bool  // only changes still going on
	Since        int64 // created at or after
	Until        int64 // created before; 0 means no bound
	Limit        int
}

// Changes is the store of change records. Every method takes the Scope of the Base it is for.
type Changes struct{ env *Env }

// NewChanges returns the change store on the environment.
func NewChanges(env *Env) *Changes { return &Changes{env: env} }

const changeRecordCols = `id, external_id, provider, project, repository, component_id, environment, service, tier, run_id, run_number, step_id, deployment_id,
	version, previous_version, commit_sha, branch, summary, why, change_type, mode, receipt, state, risk_score, risk_level, risk_reasons,
	starter, authors, approved_by, evidence, back_out, result, result_detail, rollback_run, source, created_by, created_at, updated_at, closed_at,
	emergency_reason, emergency_by, reviewed_by, reviewed_at, review_note, template, needed`

func scanChangeRecord(r Row) (Change, error) {
	var c Change
	var receipt int
	var reasons, authors, evidence string
	err := r.Scan(&c.ID, &c.ExternalID, &c.Provider, &c.Project, &c.Repository, &c.ComponentID, &c.Environment, &c.Service, &c.Tier, &c.RunID, &c.RunNumber,
		&c.StepID, &c.DeploymentID, &c.Version, &c.PreviousVersion, &c.CommitSHA, &c.Branch, &c.Summary, &c.Why, &c.Type, &c.Mode, &receipt,
		&c.State, &c.RiskScore, &c.RiskLevel, &reasons, &c.Starter, &authors, &c.ApprovedBy, &evidence, &c.BackOut, &c.Result, &c.ResultDetail,
		&c.RollbackRun, &c.Source, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &c.ClosedAt,
		&c.EmergencyReason, &c.EmergencyBy, &c.ReviewedBy, &c.ReviewedAt, &c.ReviewNote, &c.Template, &c.Needed)
	if err != nil {
		return c, err
	}
	c.Receipt = receipt != 0
	c.RiskReasons, c.Authors = []RiskFact{}, []string{}
	if reasons != "" {
		_ = json.Unmarshal([]byte(reasons), &c.RiskReasons)
	}
	if authors != "" {
		_ = json.Unmarshal([]byte(authors), &c.Authors)
	}
	if evidence != "" {
		_ = json.Unmarshal([]byte(evidence), &c.Evidence)
	}
	if c.RiskReasons == nil {
		c.RiskReasons = []RiskFact{}
	}
	if c.Authors == nil {
		c.Authors = []string{}
	}
	if c.Evidence.Facts.Paths == nil {
		c.Evidence.Facts.Paths = []string{}
	}
	if c.Evidence.Facts.Kinds == nil {
		c.Evidence.Facts.Kinds = []string{}
	}
	return c, nil
}

func jsonOr(v any, empty string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return empty
	}
	return string(b)
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func (c *Change) defaults() {
	if c.Type == "" {
		c.Type = ChangeTypeNormal
	}
	if c.Provider == "" {
		c.Provider = ChangeProviderBuiltin
	}
	if c.Source == "" {
		c.Source = ChangeSourceLaunch
	}
	if c.State == "" {
		c.State = ChangeDraft
	}
	if c.Mode == "" {
		c.Mode = "record"
	}
	if c.UpdatedAt == 0 {
		c.UpdatedAt = c.CreatedAt
	}
}

// Insert adds a change. It reports false, and changes nothing, when a change with that id is already there, so that a
// record made twice (a command tried again, two servers) is made once.
func (s *Changes) Insert(sc Scope, c Change) (bool, error) {
	inserted := false
	err := s.env.Do(sc, true, func(q *Q) error {
		var err error
		inserted, err = insertChangeRecord(q, q.Base(), c)
		return err
	})
	return inserted, err
}

func insertChangeRecord(q Querier, base string, c Change) (bool, error) {
	c.defaults()
	res, err := q.Exec(`INSERT INTO changes(base_id, `+changeRecordCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (base_id, id) DO NOTHING`,
		base, c.ID, c.ExternalID, c.Provider, c.Project, c.Repository, c.ComponentID, c.Environment, c.Service, c.Tier, c.RunID, c.RunNumber, c.StepID,
		c.DeploymentID, c.Version, c.PreviousVersion, c.CommitSHA, c.Branch, c.Summary, c.Why, c.Type, c.Mode, b2i(c.Receipt), c.State,
		c.RiskScore, c.RiskLevel, jsonOr(c.RiskReasons, "[]"), c.Starter, jsonOr(c.Authors, "[]"), c.ApprovedBy, jsonOr(c.Evidence, "{}"),
		c.BackOut, c.Result, c.ResultDetail, c.RollbackRun, c.Source, c.CreatedBy, c.CreatedAt, c.UpdatedAt, c.ClosedAt,
		c.EmergencyReason, c.EmergencyBy, c.ReviewedBy, c.ReviewedAt, c.ReviewNote, c.Template, c.Needed)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// In the transaction of a command. The engine writes a change record in the same transaction as the events that make the
// Launch wait or go, so that there is never a Launch without its record, or a record of a Launch that did not happen. The
// caller holds the transaction (and, on SQLite, the write lock). With several Organizations on PostgreSQL the transaction is
// first bound to the Base, as Do does.
func (s *Changes) bind(sc Scope, tx Querier) error {
	if !sc.Valid() {
		return ErrNotFound
	}
	if s.env.PG {
		_, err := tx.Exec(`SELECT set_config('app.base_id', ?, true)`, string(sc.id))
		return err
	}
	return nil
}

// InsertIn is Insert in the caller's transaction.
func (s *Changes) InsertIn(sc Scope, tx Querier, c Change) (bool, error) {
	if err := s.bind(sc, tx); err != nil {
		return false, err
	}
	return insertChangeRecord(tx, string(sc.id), c)
}

// SetStateIn moves a change to a state in the caller's transaction, if it is in one of the states from.
func (s *Changes) SetStateIn(sc Scope, tx Querier, id, state string, at int64, from ...string) error {
	if err := s.bind(sc, tx); err != nil {
		return err
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(from)), ",")
	args := []any{state, at, string(sc.id), id}
	for _, f := range from {
		args = append(args, f)
	}
	_, err := tx.Exec(`UPDATE changes SET state = ?, updated_at = ? WHERE base_id = ? AND id = ? AND state IN (`+marks+`)`, args...)
	return err
}

// LaunchedIn gives a change the deployment its Launch opened and makes it implementing, in the caller's transaction.
func (s *Changes) LaunchedIn(sc Scope, tx Querier, id, deploymentID string, at int64) error {
	if err := s.bind(sc, tx); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE changes SET deployment_id = ?, state = 'implementing', updated_at = ? WHERE base_id = ? AND id = ? AND state IN ('draft','assess','scheduled','implementing')`,
		deploymentID, at, string(sc.id), id)
	return err
}

// AddEventIn is AddEvent in the caller's transaction.
func (s *Changes) AddEventIn(sc Scope, tx Querier, id string, ev ChangeEvent) error {
	if err := s.bind(sc, tx); err != nil {
		return err
	}
	var seq int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM change_events WHERE base_id = ? AND change_id = ?`, string(sc.id), id).Scan(&seq); err != nil {
		return err
	}
	if seq > changeEventsMax {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO change_events(base_id, change_id, seq, at, kind, actor, detail) VALUES(?,?,?,?,?,?,?)`,
		string(sc.id), id, seq, ev.At, ev.Kind, ev.Actor, clipText(ev.Detail, 2000))
	return err
}

func one(sc Scope, s *Changes, what, query string, args ...any) (Change, error) {
	var c Change
	err := s.env.Do(sc, false, func(q *Q) error {
		var err error
		c, err = scanChangeRecord(q.QueryRow(query, append([]any{q.Base()}, args...)...))
		if errors.Is(err, sql.ErrNoRows) {
			return notFound(what)
		}
		return err
	})
	return c, err
}

// Get returns one change.
func (s *Changes) Get(sc Scope, id string) (Change, error) {
	return one(sc, s, "change "+id, `SELECT `+changeRecordCols+` FROM changes WHERE base_id = ? AND id = ?`, id)
}

// ForStep returns the change a deploy step of a run made, or ErrNotFound.
func (s *Changes) ForStep(sc Scope, runID, stepID string) (Change, error) {
	return one(sc, s, "change for "+runID+"/"+stepID, `SELECT `+changeRecordCols+` FROM changes WHERE base_id = ? AND run_id = ? AND step_id = ? AND source = 'launch'
		ORDER BY created_at DESC, id LIMIT 1`, runID, stepID)
}

// ForDeployment returns the change a deployment belongs to, or ErrNotFound.
func (s *Changes) ForDeployment(sc Scope, deploymentID string) (Change, error) {
	return one(sc, s, "change for "+deploymentID, `SELECT `+changeRecordCols+` FROM changes WHERE base_id = ? AND deployment_id = ?
		ORDER BY created_at DESC, id LIMIT 1`, deploymentID)
}

// List lists changes, newest first.
func (s *Changes) List(sc Scope, f ChangeListFilter) ([]Change, error) {
	out := []Change{}
	err := s.env.Do(sc, false, func(q *Q) error {
		where, args := []string{}, []any{q.Base()}
		if f.Project != "" {
			where, args = append(where, "project = ?"), append(args, f.Project)
		}
		if f.Environment != "" {
			where, args = append(where, "environment = ?"), append(args, f.Environment)
		}
		if f.Repositories != nil {
			if len(f.Repositories) == 0 {
				return nil
			}
			marks := strings.TrimSuffix(strings.Repeat("?,", len(f.Repositories)), ",")
			where = append(where, "repository IN ("+marks+")")
			for _, r := range f.Repositories {
				args = append(args, r)
			}
		}
		if f.State != "" {
			where, args = append(where, "state = ?"), append(args, f.State)
		}
		if f.Open {
			where = append(where, "state IN ('draft','assess','awaiting_clearance','awaiting_cab','scheduled','implementing','watching')")
		}
		if f.Since > 0 {
			where, args = append(where, "created_at >= ?"), append(args, f.Since)
		}
		if f.Until > 0 {
			where, args = append(where, "created_at < ?"), append(args, f.Until)
		}
		limit := f.Limit
		if limit <= 0 || limit > 1000 {
			limit = 200
		}
		extra := ""
		if len(where) > 0 {
			extra = " AND " + strings.Join(where, " AND ")
		}
		rows, err := q.Query(`SELECT `+changeRecordCols+` FROM changes WHERE base_id = ?`+extra+` ORDER BY created_at DESC, id LIMIT `+itoa(limit), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanChangeRecord(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// Update reads a change, lets fn change it, and writes it back in one transaction. fn returns an error to refuse; the
// error is returned and nothing is written. UpdatedAt becomes at.
func (s *Changes) Update(sc Scope, id string, at int64, fn func(c *Change) error) (Change, error) {
	var out Change
	err := s.env.Do(sc, true, func(q *Q) error {
		c, err := scanChangeRecord(q.QueryRow(`SELECT `+changeRecordCols+` FROM changes WHERE base_id = ? AND id = ?`, q.Base(), id))
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("change " + id)
		}
		if err != nil {
			return err
		}
		if err := fn(&c); err != nil {
			return err
		}
		c.UpdatedAt = at
		if _, err := q.Exec(`UPDATE changes SET external_id = ?, provider = ?, component_id = ?, deployment_id = ?, version = ?, previous_version = ?,
				commit_sha = ?, summary = ?, why = ?, change_type = ?, mode = ?, receipt = ?, state = ?, risk_score = ?, risk_level = ?, risk_reasons = ?,
				authors = ?, approved_by = ?, evidence = ?, back_out = ?, result = ?, result_detail = ?, rollback_run = ?, updated_at = ?, closed_at = ?,
				emergency_reason = ?, emergency_by = ?, reviewed_by = ?, reviewed_at = ?, review_note = ?, template = ?, needed = ?
			WHERE base_id = ? AND id = ?`,
			c.ExternalID, c.Provider, c.ComponentID, c.DeploymentID, c.Version, c.PreviousVersion, c.CommitSHA, c.Summary, c.Why, c.Type, c.Mode,
			b2i(c.Receipt), c.State, c.RiskScore, c.RiskLevel, jsonOr(c.RiskReasons, "[]"), jsonOr(c.Authors, "[]"), c.ApprovedBy,
			jsonOr(c.Evidence, "{}"), c.BackOut, c.Result, c.ResultDetail, c.RollbackRun, c.UpdatedAt, c.ClosedAt,
			c.EmergencyReason, c.EmergencyBy, c.ReviewedBy, c.ReviewedAt, c.ReviewNote, c.Template, c.Needed, q.Base(), id); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

// AddEvent appends an entry to a change's timeline. A timeline stops growing at a few hundred entries.
func (s *Changes) AddEvent(sc Scope, id string, ev ChangeEvent) error {
	for try := 0; ; try++ {
		err := s.env.Do(sc, true, func(q *Q) error {
			var seq int
			if err := q.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM change_events WHERE base_id = ? AND change_id = ?`, q.Base(), id).Scan(&seq); err != nil {
				return err
			}
			if seq > changeEventsMax {
				return nil
			}
			_, err := q.Exec(`INSERT INTO change_events(base_id, change_id, seq, at, kind, actor, detail) VALUES(?,?,?,?,?,?,?)`,
				q.Base(), id, seq, ev.At, ev.Kind, ev.Actor, clipText(ev.Detail, 2000))
			return err
		})
		if err != nil && IsConflict(err) && try < 3 {
			continue
		}
		return err
	}
}

// Events lists a change's timeline in order.
func (s *Changes) Events(sc Scope, id string) ([]ChangeEvent, error) {
	out := []ChangeEvent{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT seq, at, kind, actor, detail FROM change_events WHERE base_id = ? AND change_id = ? ORDER BY seq`, q.Base(), id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e ChangeEvent
			if err := rows.Scan(&e.Seq, &e.At, &e.Kind, &e.Actor, &e.Detail); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// People counts the people the Base knows: those who have signed in and the local accounts, each once, not counting
// disabled accounts. A Base with one person is a small install, where a change is a receipt (docs/guide/changes.md).
func (s *Changes) People(sc Scope) (int, error) {
	var n int
	err := s.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM (
				SELECT username FROM users WHERE base_id = ?
				UNION
				SELECT username FROM local_accounts WHERE base_id = ? AND disabled = 0) p`, q.Base(), q.Base()).Scan(&n)
	})
	return n, err
}

// FailureCounts is what the change failure rate is worked out from.
type FailureCounts struct {
	Changes int // Launches closed in the period
	Failed  int // of them failed, rolled back, or marked as having caused an incident
}

// Failures counts the changes a Launch made that closed since the time, and how many of them failed: closed failed or
// rolled back, or marked as having caused an incident. It counts one Repository's if one is named, else one Project's,
// else all.
func (s *Changes) Failures(sc Scope, project, repository string, since int64) (FailureCounts, error) {
	var f FailureCounts
	err := s.env.Do(sc, false, func(q *Q) error {
		where, args := ` AND source = 'launch' AND closed_at > 0 AND closed_at >= ?`, []any{q.Base(), since}
		switch {
		case repository != "":
			where, args = where+` AND repository = ?`, append(args, repository)
		case project != "":
			where, args = where+` AND project = ?`, append(args, project)
		}
		return q.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN state IN ('closed_failed','closed_rolled_back') OR result = 'caused_incident' THEN 1 ELSE 0 END), 0)
			FROM changes WHERE base_id = ?`+where, args...).Scan(&f.Changes, &f.Failed)
	})
	return f, err
}

// CleanStreak counts how many of a Repository's last Launches to an Environment closed clean, in a row, newest first, up
// to upTo.
func (s *Changes) CleanStreak(sc Scope, repository, environment string, upTo int) (int, error) {
	n := 0
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT state, result FROM changes WHERE base_id = ? AND source = 'launch' AND repository = ? AND environment = ? AND closed_at > 0
			ORDER BY closed_at DESC, id LIMIT `+itoa(upTo), q.Base(), repository, environment)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var state, result string
			if err := rows.Scan(&state, &result); err != nil {
				return err
			}
			if state != ChangeClosedSuccess || result == ChangeResultCausedIssue {
				return nil
			}
			n++
		}
		return rows.Err()
	})
	return n, err
}

// LastCommit is the commit a service last had launched to an Environment (the one its current deployment wrote), or "".
func (s *Changes) LastCommit(sc Scope, environment, repository, service string) (string, error) {
	var sha string
	err := s.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT d.commit_sha FROM environment_state s JOIN deployments d ON d.id = s.current_deployment
			WHERE s.environment = ? AND s.project = ? AND s.service = ?`, environment, repository, service).Scan(&sha)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		return e
	})
	return sha, err
}

// MappedAuthor is a commit author who is a person the Base knows.
type MappedAuthor struct {
	Email string `json:"email"`
	User  string `json:"user"`
}

// PeopleByEmail says which people the e-mail addresses belong to, by lower-cased address: those whose identity provider vouched
// for the address when they signed in (email_verified true). An address nobody vouched for, and the address of a local account
// (which is not confirmed by anything), names nobody here: it could be anyone's. An address more than one person vouched for names
// none of them, and a non-ASCII address names nobody (lower-casing is not the same in every database).
func (s *Changes) PeopleByEmail(sc Scope, emails []string) (map[string]string, error) {
	out := map[string]string{}
	if len(emails) == 0 {
		return out, nil
	}
	err := s.env.Do(sc, false, func(q *Q) error {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(emails)), ",")
		args := []any{q.Base()}
		for _, e := range emails {
			if !isASCII(e) { // lower-casing differs between Go, PostgreSQL and SQLite for other characters: such an address names nobody
				return nil
			}
			args = append(args, strings.ToLower(e))
		}
		shared := map[string]bool{}
		rows, err := q.Query(`SELECT username, LOWER(email) FROM users WHERE base_id = ? AND email_verified = 1 AND email <> '' AND LOWER(email) IN (`+marks+`) ORDER BY username`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u, e string
			if err := rows.Scan(&u, &e); err != nil {
				return err
			}
			if first, seen := out[e]; !seen {
				out[e] = u
			} else if first != u {
				shared[e] = true
			}
		}
		for e := range shared { // two people vouched for the same address: it names neither
			delete(out, e)
		}
		return rows.Err()
	})
	return out, err
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
