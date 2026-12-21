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

// The rules that read statements. A migration may hold only the kinds of statement the check lists, each in its
// checked form; everything else is refused by default (RuleNotAllowed), so a statement nobody thought of is refused
// too.
const (
	RuleInvalidSQL         = "invalid-sql"
	RuleNotAllowed         = "unlisted-statement"
	RuleSchemaQualified    = "schema-qualified"
	RuleOwnSchema          = "own-schema"
	RuleForbiddenType      = "forbidden-type"
	RuleColumnDefault      = "column-default"
	RulePersistence        = "persistence"
	RulePartition          = "partition"
	RuleAlterAction        = "alter-action"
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
	RuleDropIndex          = "drop-index"
	RuleIndexMethod        = "index-method"
	RuleWallForm           = "wall-form"
	RuleWallMark           = "wall-mark"
	RuleSecurityDefiner    = "security-definer"
	RuleCommentTarget      = "comment-target"
	RuleKernelOnly         = "kernel-only"
	RuleUnlistedFunction   = "unlisted-function"
	RuleUnlistedOperator   = "unlisted-operator"
	RuleUnlistedExpression = "unlisted-expression"
	RuleIndexOption        = "index-option"
	RuleIndexOnly          = "index-only"
	RuleIdentifier         = "identifier"
	// RulePartitionedShape holds a .partitioned.sql file to the one index the runner builds partition by partition.
	RulePartitionedShape = "partitioned-shape"
	// RuleExpandTightens and RuleRemovingShape hold a file to its kind (kinds.go): an expanding file tightens nothing an older
	// build writes, and a removing file (NNNN_contract_name.sql) adds nothing and removes or tightens something.
	RuleExpandTightens = "expand-tightens"
	RuleChangeDefault  = "change-default"
	RuleRemovingShape  = "removing-shape"
	// RuleRemovingChecked holds a removing file to what the kernel's start-up check reads of the migrations the database has not
	// applied yet (data.KernelSchema): a trigger it creates is a new one, made by a plain CREATE TRIGGER, and it writes none of the
	// functions of the check at commit.
	RuleRemovingChecked = "removing-checked"
)

// The rules that read the catalogue of the migrated database.
const (
	RulePrimaryKeyUUID      = "primary-key-uuid"
	RuleWalledID            = "walled-id"
	RuleIDColumnUUID        = "id-column-uuid"
	RuleTimeColumn          = "time-column"
	RuleStatusCheck         = "status-check"
	RuleBooleanColumn       = "boolean-column"
	RuleScopeColumn         = "scope-column"
	RuleRowSecurity         = "row-security"
	RulePolicyExact         = "policy-exact"
	RuleScopedForeignKey    = "scoped-foreign-key"
	RuleScopedUniqueIndex   = "scoped-unique-index"
	RuleForeignKeyIndex     = "foreign-key-index"
	RuleScopedIndex         = "scoped-index"
	RuleNaming              = "naming"
	RuleUnvalidated         = "unvalidated-constraint"
	RuleGlobalTableListed   = "global-table-listed"
	RuleGlobalTableNoReason = "global-table-has-scope"
	RuleRelationKind        = "relation-kind"
	RuleUnlistedObject      = "unlisted-object"
	RuleSchemaOwner         = "schema-owner"
)

// The rules that read the declarations of what each table and column holds (docs/classification.md).
const (
	RuleClassGrammar       = "class-grammar"
	RuleClassTarget        = "class-target"
	RuleClassDuplicate     = "class-duplicate"
	RuleClassChange        = "class-change"
	RuleClassMissing       = "class-missing"
	RuleClassTable         = "class-table"
	RuleClassAttributes    = "class-attributes"
	RuleEncryptionRequired = "encryption-required"
	RuleSealedType         = "sealed-type"
	RuleRefType            = "ref-type"
	RuleBlindShape         = "blind-shape"
	RuleWrappedTable       = "wrapped-table"
	RuleBlobStore          = "blob-store"
	RuleSealedIndex        = "sealed-index"
	RuleKeyClass           = "key-class"
	RuleOperationalDerived = "operational-derived"
	// RuleSealedDeclared holds a column a module's manifest declares as sealed to the migrations: it must exist, as class secret with
	// enc=sealed (CheckSealedDeclarations). It reads the manifests as well as the files, so it is not one of ClassRules.
	RuleSealedDeclared = "sealed-declared"
	// RuleSealedUndeclared holds a module's table to its manifest the other way: a column of a table outside the kernel's schema that is
	// class secret with enc=sealed, or is named *_sealed, and that no manifest declares (CheckSealedUndeclared).
	RuleSealedUndeclared = "sealed-undeclared"
	// RuleBlindDeclared holds a column a module's manifest declares as a blind index to the migrations: it must exist, as enc=blind over a
	// sealed column the manifest declares (CheckBlindDeclarations). It reads the manifests as well as the files, so it is not one of ClassRules.
	RuleBlindDeclared = "blind-declared"
	// RuleBlindUndeclared holds a module's table to its manifest the other way: a column of a table outside the kernel's schema that is
	// enc=blind, or is named *_bidx, and that no manifest declares (CheckBlindUndeclared).
	RuleBlindUndeclared = "blind-undeclared"
	// RuleClassCatalogue is the rule of the migrated database: what it holds of the classification is what the files declare.
	RuleClassCatalogue = "class-catalogue"
)

// The rules that read the query files sqlc turns into Go.
const (
	RuleQueryShape    = "query-shape"
	RuleQueryOperator = "query-operator"
	RuleQueryLayout   = "query-layout"
	RuleQueryRelation = "query-relation"
	RuleQueryKind     = "query-kind"
	RuleQueryCall     = "query-call"
	// The rules of what a query may do with a classified column.
	RuleSealedQuery     = "sealed-query"
	RuleSealedOverride  = "sealed-override"
	RuleOperationalFlow = "operational-flow"
)

// StatementRules lists every rule that reads statements, so a test can demand a fixture for each.
func StatementRules() []string {
	return []string{RuleInvalidSQL, RuleNotAllowed, RuleSchemaQualified, RuleOwnSchema, RuleForbiddenType, RuleColumnDefault,
		RulePersistence, RulePartition, RuleAlterAction, RuleDrop, RuleRename, RuleAlterType, RuleSetNotNull, RuleAddColumnNotNull,
		RuleVolatileDefault, RuleConstraintNotValid, RuleUniqueUsingIndex, RuleIndexConcurrently, RuleConcurrentlyNoTx,
		RuleNoTxShape, RuleDropIndex, RuleIndexMethod, RuleWallForm, RuleSecurityDefiner, RuleCommentTarget, RuleKernelOnly,
		RuleUnlistedFunction, RuleUnlistedOperator, RuleUnlistedExpression, RuleIndexOption, RuleIndexOnly, RuleIdentifier,
		RuleExpandTightens, RuleRemovingShape, RuleChangeDefault, RulePartitionedShape, RuleRemovingChecked}
}

// CatalogueRules lists every rule that reads the catalogue.
func CatalogueRules() []string {
	return []string{RulePrimaryKeyUUID, RuleWalledID, RuleIDColumnUUID, RuleTimeColumn, RuleStatusCheck, RuleBooleanColumn, RuleScopeColumn,
		RuleRowSecurity, RulePolicyExact, RuleWallMark, RuleScopedForeignKey, RuleScopedUniqueIndex, RuleScopedIndex, RuleForeignKeyIndex, RuleNaming,
		RuleUnvalidated, RuleGlobalTableListed, RuleGlobalTableNoReason, RuleRelationKind, RuleUnlistedObject, RuleSchemaOwner}
}

// QueryRules lists every rule that reads query files.
func QueryRules() []string {
	return []string{RuleQueryShape, RuleQueryKind, RuleQueryCall, RuleQueryOperator, RuleQueryRelation, RuleQueryLayout, RuleSealedQuery, RuleSealedOverride, RuleOperationalFlow}
}

// ClassRules lists every rule that reads declarations.
func ClassRules() []string {
	return []string{RuleClassGrammar, RuleClassTarget, RuleClassDuplicate, RuleClassChange, RuleClassMissing, RuleClassTable, RuleClassAttributes,
		RuleEncryptionRequired, RuleSealedType, RuleRefType, RuleBlindShape, RuleWrappedTable, RuleBlobStore, RuleSealedIndex, RuleKeyClass, RuleOperationalDerived}
}
