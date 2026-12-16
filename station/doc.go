// Package station is the tree of the Station program: the program a customer runs on their own machines to take work from the server.
// Its packages are station/state (its identity on disk), station/client (the requests it makes to the server), station/agent (the
// loop that claims, renews and finishes work, and the handlers it runs), station/container and station/kubernetes (the executors that
// run a step in a container runtime or in a Kubernetes cluster), and cmd/station, the command that wires them.
//
// The tree imports the standard library, github.com/google/uuid, kernel/access/stationkey and the kernel's home packages for
// goroutines, time, waiting, HTTP and invariants, and nothing else. The Kubernetes client modules (k8s.io/client-go, k8s.io/api,
// k8s.io/apimachinery) are imported by station/kubernetes alone. TestEveryImportOfTheStationProgramIsAllowed reads every file.
// Nothing under kernel/ or modules/ imports it (the rule station-door in quality/rules.json).
package station
