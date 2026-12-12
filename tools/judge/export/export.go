// Package export is the judge's one door to Git. It does three things, and nothing a judged run could have written
// is ever an input to any of them:
//
//   - it checks that the history of the checkout can be trusted (Source.Check): not shallow, no replace refs, no
//     grafts, nothing uncommitted, a base that is main and an ancestor of HEAD;
//   - it copies the base and the head into a bare repository of the judge's own, made in a directory no run can
//     reach (Open), and from then on reads only that repository;
//   - it writes a fresh tree from Git objects into a new directory (Repo.Export): files only from the objects,
//     through a temporary index, with attributes, filters, hooks and line-ending conversion off.
//
// Every git command runs with a neutral configuration (no system or global file, no attributes file, no hooks, no
// file system monitor, no replace objects, local protocols only) and a stated environment, through kernel/proc.
package export

// Entry is one file of a revision as Git lists it: mode, object type, object name and slash-separated path.
type Entry struct {
	Mode   string
	Type   string
	Object string
	Path   string
}

// Symlink, Submodule and Executable are the modes of the entries the judge treats differently.
const (
	Symlink    = "120000"
	Submodule  = "160000"
	Executable = "100755"
	Regular    = "100644"
)
