package migcheck

import "fmt"

// Finding is one thing a rule refuses: which rule, where, and what to do instead.
type Finding struct {
	Rule    string
	Where   string
	Message string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s: [%s] %s", f.Where, f.Rule, f.Message)
}

// The rules that read statements, by the name each finding and each self-test fixture carries.
const (
	RuleInvalidSQL         = "invalid-sql"
	RuleSchemaQualified    = "schema-qualified"
	RuleForbiddenType      = "forbidden-type"
	RuleDrop               = "drop"
	RuleRename             = "rename"
	RuleAlterType          = "alter-type"
	RuleSetNotNull         = "set-not-null"
	RuleAddColumnNotNull   = "add-column-not-null"
	RuleVolatileDefault    = "volatile-default"
	RuleConstraintNotValid = "constraint-not-valid"
	RuleUniqueUsingIndex   = "unique-using-index"
	RuleIndexConcurrently  = "index-concurrently"
	RuleConcurrentlyNoTx   = "concurrently-needs-notx"
	RuleNoTxShape          = "notx-shape"
	RuleSessionSetting     = "session-setting"
	RuleBulkDML            = "bulk-dml"
	RuleHeavyStatement     = "heavy-statement"
	RuleTransactionControl = "transaction-control"
	RuleOpaqueStatement    = "opaque-statement"
)

// The rules that read the catalogue of the migrated database.
const (
	RulePrimaryKeyUUID      = "primary-key-uuid"
	RuleIDColumnUUID        = "id-column-uuid"
	RuleTimeColumn          = "time-column"
	RuleStatusCheck         = "status-check"
	RuleBooleanColumn       = "boolean-column"
	RuleScopeColumn         = "scope-column"
	RuleRowSecurity         = "row-security"
	RuleScopedForeignKey    = "scoped-foreign-key"
	RuleScopedUniqueIndex   = "scoped-unique-index"
	RuleForeignKeyIndex     = "foreign-key-index"
	RuleNaming              = "naming"
	RuleUnvalidated         = "unvalidated-constraint"
	RuleGlobalTableListed   = "global-table-listed"
	RuleGlobalTableNoReason = "global-table-has-scope"
)

// StatementRules and CatalogueRules list every rule, so a test can demand a fixture for each.
var (
	StatementRules = []string{RuleInvalidSQL, RuleSchemaQualified, RuleForbiddenType, RuleDrop, RuleRename, RuleAlterType,
		RuleSetNotNull, RuleAddColumnNotNull, RuleVolatileDefault, RuleConstraintNotValid, RuleUniqueUsingIndex,
		RuleIndexConcurrently, RuleConcurrentlyNoTx, RuleNoTxShape, RuleSessionSetting, RuleBulkDML, RuleHeavyStatement,
		RuleTransactionControl, RuleOpaqueStatement}
	CatalogueRules = []string{RulePrimaryKeyUUID, RuleIDColumnUUID, RuleTimeColumn, RuleStatusCheck, RuleBooleanColumn,
		RuleScopeColumn, RuleRowSecurity, RuleScopedForeignKey, RuleScopedUniqueIndex, RuleForeignKeyIndex, RuleNaming,
		RuleUnvalidated, RuleGlobalTableListed, RuleGlobalTableNoReason}
)
