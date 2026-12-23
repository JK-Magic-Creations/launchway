package flight

import (
	"path"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// How long each item of a part took, by the test results of the step. An item is what the author's list printed: a package, a test file, a module or
// a class. It is matched with what the results call the package, the file or the suite of a test. What a package says of itself counts before the sum
// of its tests, as it holds what surrounds them.

// itemTimer adds up the times of the items of a part. A nil one does nothing.
type itemTimer struct {
	index map[string]int // the forms of an item's name, by its place in the list; -1 for a form two items have
	sums  []int64        // by the tests, -1 while none was seen
	whole []int64        // by the packages, -1 while none was seen
	// What the file that is read says, by the place of the item: it counts once the file was read to its end (keep).
	fileSums, fileWhole map[int]int64
	// packages says that file gave the times of packages.
	packages bool
}

// timerOf is a timer for the items of a part, nil when there are none.
func timerOf(part *share) *itemTimer {
	if part == nil || len(part.items) == 0 {
		return nil
	}
	t := &itemTimer{index: map[string]int{}, sums: make([]int64, len(part.items)), whole: make([]int64, len(part.items))}
	for i, item := range part.items {
		t.sums[i], t.whole[i] = -1, -1
		for _, form := range formsOf(item) {
			if at, taken := t.index[form]; taken && at != i {
				t.index[form] = -1
				continue
			}
			t.index[form] = i
		}
	}
	return t
}

// formsOf are the names the results may use for an item: as it is, as a clean path, and as the module a file of tests is in some languages.
func formsOf(item string) []string {
	clean := path.Clean(item)
	forms := []string{item, clean}
	if ext := path.Ext(clean); ext != "" && strings.Contains(clean, "/") {
		forms = append(forms, strings.ReplaceAll(strings.TrimSuffix(clean, ext), "/", "."))
	}
	return forms
}

// find is the place of the item a name of the results stands for. The name may be longer than the item at its front (a path from the root of the
// disk, an import path) and at its end (a class in a module).
func (t *itemTimer) find(name string) (int, bool) {
	if name == "" {
		return 0, false
	}
	name = path.Clean(name)
	for rest, more := name, true; more; _, rest, more = strings.Cut(rest, "/") {
		if i, ok := t.index[rest]; ok {
			return i, i >= 0
		}
	}
	for rest := name; ; {
		dot := strings.LastIndexByte(rest, '.')
		if dot < 0 {
			return 0, false
		}
		if rest = rest[:dot]; strings.Contains(rest, "/") {
			return 0, false // the end of a file's name is no class
		}
		if i, ok := t.index[rest]; ok {
			return i, i >= 0
		}
	}
}

// next begins another file of results, and forgets one that was not kept.
func (t *itemTimer) next() {
	if t != nil {
		t.fileSums, t.fileWhole, t.packages = map[int]int64{}, map[int]int64{}, false
	}
}

// packageTime takes what a file says of a package, before the tests of the file.
func (t *itemTimer) packageTime(p testresults.PackageTime) {
	if t == nil {
		return
	}
	t.packages = true
	if i, ok := t.find(p.Name); ok {
		t.fileWhole[i] += max(p.DurationMs, 0)
	}
}

// test takes the time of a test.
func (t *itemTimer) test(c testresults.Case) {
	if t == nil || t.packages && strings.Contains(c.Name, "/") {
		return // a subtest of Go: its time is in that of the test
	}
	i, ok := t.find(c.File)
	if !ok {
		i, ok = t.find(c.Suite)
	}
	if ok {
		t.fileSums[i] += max(c.DurationMs, 0)
	}
}

// keep adds what the file said, which was read to its end.
func (t *itemTimer) keep() {
	if t == nil {
		return
	}
	for i, ms := range t.fileSums {
		t.sums[i] = max(t.sums[i], 0) + ms
	}
	for i, ms := range t.fileWhole {
		t.whole[i] = max(t.whole[i], 0) + ms
	}
}

// taken is how long each item took, in the order of the list and -1 for one no result names; nil when none is named.
func (t *itemTimer) taken() []int64 {
	if t == nil {
		return nil
	}
	out, named := make([]int64, len(t.sums)), false
	for i := range out {
		if out[i] = t.whole[i]; out[i] < 0 {
			out[i] = t.sums[i]
		}
		named = named || out[i] >= 0
	}
	if !named {
		return nil
	}
	return out
}
