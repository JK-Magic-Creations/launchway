// Package wall is the suite every module must pass: it proves, for a module's own tables and queries, that one
// Organization can neither see nor change another's rows.
//
// A module author gives the suite three things: the module's migrations, the generated New of its queries, and a Seed
// function that writes a few rows through the module's own insert queries. The suite does the rest on its own:
//
//   - it reads the catalogue and finds every table of the module, and refuses one that has no org_id column or is not walled;
//   - it makes two Organizations, A and B, and runs Seed for each, and refuses a table that Seed left empty (the suite cannot
//     prove anything about a table it has no rows in);
//   - it shows that a transaction bound to no Organization sees no row of any of the tables;
//   - it finds every method of the generated queries by reflection, so a query added later is covered without anyone
//     remembering to list it, and runs each one bound to A with B's ids, B's text and B's Organization id (and with A's
//     Organization id and B's row ids, the shape of a forged id), and fails if any result holds a value that belongs to B;
//   - it takes a copy of B's rows before and after each of those runs and fails if they changed, which is how a write that
//     leaked shows.
//
// Reflection that calls a method by a computed name is banned everywhere in the repository except here (quality/rules.json,
// rule reflection), because this is the one place that has to call queries it was not told the names of.
//
// Limits: the suite looks for B's ids and text in what a query returns, so a number computed from B's rows (a count that
// includes them) is not seen in a result; the check that every table is walled is what rules that case out. The suite calls
// each query with plain values it makes up; a query that needs a particular shape (a text that must be one of a list)
// is given a Tune function that sets the field.
package wall
