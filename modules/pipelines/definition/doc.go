// Package definition reads, checks and normalizes a pipeline definition file: the YAML file in a repository
// (.launchway/pipeline.yaml, or a file in .launchway/pipelines/) that says which steps a Flight runs.
//
// Parse turns the text of a file into a Definition, or into every problem it found, each with the file, the
// line and column, the key path and a code. The keys of every mapping are closed lists: an unknown key is an
// error, and a key the format will take later is refused by name instead of being ignored. The package reads
// no repository, runs nothing and resolves nothing: an image is not pulled, a secret is not read, a step is
// not planned. It has no database and no module runtime.
//
// A Definition is the normalized, versioned form the later parts store and send to a Station. Its JSON form
// is stable: the same meaning gives the same bytes. Schema returns the JSON Schema of the file for editors,
// generated from the same key lists the parser reads.
//
// Expressions are CEL, checked through kernel/expression; the package declares the one surface it uses, the
// condition of a step.
package definition
