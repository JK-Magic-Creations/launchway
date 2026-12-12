package expression

import (
	"testing"
)

func TestJoiningListsGivesFlatListsAndIsRefusedWhenTooBig(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{TextBytes: 800}), [][2]string{
		{"[1, 2] + [3]", "[1,2,3]"}, {"[] + []", "[]"}, {"['a'] + tags", `["a","b","a","c"]`}, {"[[1]] + [[2], []]", "[[1],[2],[]]"}, {"nums + nums == [3, 1, 2, 3, 1, 2]", "true"},
		{"lists.range(30) + lists.range(30)", "!longer than the 800"}, {"1 + 2", "3"}, {"'a' + 'b'", "ab"}, {"b'a' + b'b'", `"YWI="`},
		{"timestamp(0) + duration('1s')", `"1970-01-01T00:00:01Z"`}, {"duration('1s') + duration('1s')", `"2s"`}, {"1.5 + 1.5", "3"}, {"1u + 2u", "3"},
		{"dyn([1]) + dyn([2])", "[1,2]"},
	})
}
