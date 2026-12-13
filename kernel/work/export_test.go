package work

// SkipCheck makes the end check of e pass without looking, as a unit whose read-only mark was changed behind the kernel's back
// once did: the tests of the check at commit use it to show the database refuses what gets past the end check.
func SkipCheck(e *End) { e.readOnly = true }
