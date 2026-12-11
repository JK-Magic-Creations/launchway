package data_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The order migrations run in does not depend on the order the caller lists the sources in.
func TestLoadOrdersSourcesByNameWithTheKernelFirst(t *testing.T) {
	named := func(name string) data.Source { return data.Source{Name: name, FS: os.DirFS("testdata/ok")} }
	var want string
	for i, order := range [][]data.Source{
		{data.KernelSource(), named("alpha"), named("beta")},
		{named("beta"), named("alpha"), data.KernelSource()},
		{named("alpha"), data.KernelSource(), named("beta")},
	} {
		files, err := data.Load(order...)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range files {
			names = append(names, f.Source)
		}
		got := strings.Join(names, ",")
		if i == 0 {
			want = got
			if !strings.HasPrefix(got, "kernel,") || !strings.HasSuffix(got, "beta") {
				t.Fatalf("order %s", got)
			}
		}
		if got != want {
			t.Errorf("order %d: %s, want %s", i, got, want)
		}
	}
}
