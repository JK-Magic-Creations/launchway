package migcheck

import "testing"

// A query that touches a sealed column holds its entry to the override that types the column. A module's entry takes the surface's name
// for crypt.Sealed and the kernel's entries keep crypt.Sealed; a column left as plain bytes, or typed by the other entry's name, is refused.
func TestTheSealedOverrideIsTheSurfaceNameInAModuleAndCryptInTheKernel(t *testing.T) {
	use := protection{sealed: true}
	for name, tc := range map[string]struct {
		where  string
		goType any
		bad    bool
	}{
		"module with the surface name":        {"modules/probe/queries", moduleSealedGoType, false},
		"module with plain crypt":             {"modules/probe/queries", sealedGoType, true},
		"module with no override":             {"modules/probe/queries", nil, true},
		"module with bytes":                   {"modules/probe/queries", "[]byte", true},
		"kernel with crypt":                   {"kernel/probe/queries", sealedGoType, false},
		"kernel with the surface name":        {"kernel/probe/queries", moduleSealedGoType, true},
		"kernel with no override":             {"kernel/probe/queries", nil, true},
		"a module only by prefix of its name": {"tools/modules/queries", moduleSealedGoType, true},
	} {
		var overrides []sqlcOverride
		if tc.goType != nil {
			overrides = []sqlcOverride{{Column: "*.*.*_sealed", GoType: tc.goType}}
		}
		got := overrideProblems(tc.where, overrides, use)
		if (len(got) > 0) != tc.bad {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
