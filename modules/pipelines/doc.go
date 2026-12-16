// Package pipelines keeps the records of an Organization's pipelines: where each one reads its definition from, which repository
// address, which credential reference, which branch and which file. The definition itself is read from the repository at the commit
// a Flight runs, by the Station; this module never fetches it.
package pipelines
