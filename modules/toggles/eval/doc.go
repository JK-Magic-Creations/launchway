// Package eval is the model and the evaluator of feature toggles: what a toggle is, the rules that decide which value an application
// gets for a context, and the checks that a definition is well formed. It is pure: no database, no HTTP, no clock, no randomness,
// and an evaluation changes nothing, so the same ruleset and context give the same answer on every server and in every SDK.
//
// The evaluation protocol in one paragraph. A toggle has a type (boolean, string, number or json) and, in each environment, a state:
// on or off, the value served while off, prerequisites, rules in order, and the value served when no rule matches (the
// fallthrough). Evaluating it for a context (a key that names who or what is asking, and attributes) goes: not found, then off, then
// prerequisites, then the first rule whose clauses all match, then the fallthrough. A rule or the fallthrough serves one value, or a
// percentage rollout: weights, in hundredths of a percent, over values, applied to a bucket (0 to 9999) that is a hash of the
// toggle's salt and the context's bucketing attribute (see Bucket). The same person lands in the same bucket every time, so raising
// a rollout from 5% to 25% keeps the first 5%.
//
// The surface is small. Evaluate answers with a value and a reason; Explain answers the same and also says which rule, which bucket
// and which share decided. Check* functions bound every input (rules, clauses, values, shares, string lengths, segment sizes) and
// return errors that say what to change; they are for the writer of a definition and for whoever loads a ruleset, and evaluation
// itself never panics on data they would have refused: it answers ReasonError with the off value. The shared test vectors in
// sdk/vectors/evaluation.json are the contract that this package and every SDK must pass unchanged.
package eval
