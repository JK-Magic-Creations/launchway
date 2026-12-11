// Package migcheck is the migration check: it reads the migrations of the repository and refuses the ones that
// break the conventions of the data layer. It works in two ways, and each rule uses the one that can see its
// subject exactly.
//
// The statements are read with the PostgreSQL parser itself (the parser of the database, built as a library), so a
// rule about how a statement is written (a DROP, an index built without CONCURRENTLY, a NOT NULL added to a table
// that has rows) does not depend on how the text happens to be laid out. A file that is not PostgreSQL does not parse
// and is refused.
//
// The result is read from a real database: the migrations are run in a throwaway PostgreSQL and the catalogue is
// inspected, so a rule about what the schema is (a primary key of type uuid, row-level security enabled and forced,
// a foreign key that carries the Organization) sees the effect of a function that creates tables or a policy that is
// written in a loop, which no reading of the text could.
package migcheck
