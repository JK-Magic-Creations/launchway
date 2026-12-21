// Package rules holds the pure rules of the vault: what a name of an entry may be, what an entry may hold, and whether a binding
// lets a step use an entry. It reads no database, calls no module and holds no value; a secret is named by a reference
// (kernel/keys.SecretRef) and never carried here. The vault module (modules/vault) and the planner ask these rules, and the Station
// asks the same question again when the value is handed out, so each answer is a fixed code that names what refused and never
// repeats what was asked.
package rules
