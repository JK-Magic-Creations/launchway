// Package flight is the Station's half of running a Flight of a pipeline. Two handlers are registered for the items the pipelines module
// queues: the plan handler reads the definition file of a Flight at its ref and reports the text and the commit; the step handler runs
// one attempt of a step, in a container or a pod, and reports how it ended. Both report to the module's own routes through
// client.Module, never to the generic finish of an item.
//
// The wire types here mirror the module's contract, since a Station may not import a module. A secret is a reference on the wire; its
// value is read on the Station, through the Station's one store layer and its ceiling, kept in memory and in the masker and in the
// container's environment, and never written to a flag, a log line or an error.
//
// Not here yet, and no stand-in for it: the step's log goes to the Station's own file (the agent's step handler) until the server takes
// logs (FP6), and artifacts a step lists are not collected until the server takes bytes (FP2).
package flight
