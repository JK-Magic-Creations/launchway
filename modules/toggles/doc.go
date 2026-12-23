// Package toggles keeps the feature toggles of an Organization: for each toggle a key, a type, a kind, a salt that fixes its percentage
// buckets and, for a kill switch, the safe value; and for each environment the state the toggle is in there (on or off, prerequisites,
// rules, and what it serves otherwise). The module stores, changes and answers; it never decides a value itself. Every answer is made by
// the evaluator package modules/toggles/eval, which is pure and which the SDKs repeat, so the API and an application agree.
//
// An environment is the delivery module's: the module asks it (the lookup delivery.environment) whether a name is an environment, and
// whether it is production-like, and keeps nothing of it but the name. A change in a production-like environment is made by a holder
// of toggles.protect, through a route that is a decision, except the change that turns a kill switch to its safe value, which any
// manager may make at once. Making, archiving or removing a toggle in a way that can alter what production answers takes the same
// protected step (protect.go).
package toggles
