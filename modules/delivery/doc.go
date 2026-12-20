// Package delivery keeps what an Organization says about where its software is delivered: the tiers it names (with the one fixed
// meaning, production-like or not, that rules key on), its environments in the order a change is promoted through them, and the
// freezes on them. It is built so that an Organization with none of these still works: the built-in tiers exist in the code, and an
// environment is made by a person or by the first thing that names it, when the caller may. Toggles and deployments read an
// environment by name and id; the module keeps no deployment, approval or toggle of its own.
//
// What the product and the API call a tier is called a stage in the names of Go and SQL, because the repository's rule on feature words
// refuses the word tier in a name. The API, the ledger and the documentation say tier.
package delivery
