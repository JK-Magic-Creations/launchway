package pipelines

import "github.com/jk-magic-creations/launchway-kernel/kernel/keys"

// DecidePush is decidePush, for the tests of the matching that stand outside the package.
var DecidePush = decidePush

// GrantCovers is Grant.covers, for the tests of what a grant covers; SecretRef is the reference it is asked about.
func GrantCovers(g Grant, ref SecretRef) bool { return g.covers(ref) }

// SecretRef is a secret reference, as the kernel names it.
type SecretRef = keys.SecretRef
