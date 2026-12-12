package expression

import "testing"

func TestSemverParseAndCompare(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"semver.parse('1.2.3')", `{"build":"","major":1,"minor":2,"patch":3,"prerelease":""}`},
		{"semver.parse('v10.0.1-alpha.1.x-y+b.7')", `{"build":"b.7","major":10,"minor":0,"patch":1,"prerelease":"alpha.1.x-y"}`},
		{"semver.parse('1.2')", "!not a version"}, {"semver.parse('1.2.3.4')", "!not a version"}, {"semver.parse('1.02.3')", "!not a version"},
		{"semver.parse('1.2.3-01')", "!not a version"}, {"semver.parse('')", "!not a version"}, {"semver.parse('1.2.3-')", "!not a version"},
		{"semver.parse('99999999999999999999.0.0')", "!too large"}, {"semver.parse(branch)", "!not a version"},
		{"semver.compare('1.0.0', '1.0.0')", "0"}, {"semver.compare('1.0.0', '2.0.0')", "-1"}, {"semver.compare('1.10.0', '1.9.0')", "1"},
		{"semver.compare('1.0.1', '1.0.0')", "1"}, {"semver.compare('1.0.0', '1.0.0-rc.1')", "1"}, {"semver.compare('1.0.0-rc.1', '1.0.0')", "-1"},
		{"semver.compare('1.0.0-alpha', '1.0.0-alpha.1')", "-1"}, {"semver.compare('1.0.0-alpha.1', '1.0.0-alpha.beta')", "-1"},
		{"semver.compare('1.0.0-beta.2', '1.0.0-beta.11')", "-1"}, {"semver.compare('1.0.0-beta', '1.0.0-alpha')", "1"},
		{"semver.compare('1.0.0-1', '1.0.0-a')", "-1"}, {"semver.compare('1.0.0-a', '1.0.0-1')", "1"}, {"semver.compare('1.0.0-12345678901234567890', '1.0.0-2')", "1"},
		{"semver.compare('1.0.0-99999999999999999998', '1.0.0-99999999999999999999')", "-1"}, {"semver.compare('1.0.0+a', '1.0.0+b')", "0"},
		{"semver.compare('x', '1.0.0')", "!not a version"}, {"semver.compare('1.0.0', 'x')", "!not a version"},
	})
}

func TestSemverRanges(t *testing.T) {
	cases := []struct {
		version, rng string
		want         bool
	}{
		{"1.2.3", "1.2.3", true}, {"1.2.4", "=1.2.3", false}, {"1.2.3", ">=1.2.3", true}, {"1.2.2", ">=1.2.3", false}, {"1.2.4", ">1.2.3", true},
		{"1.2.3", ">1.2.3", false}, {"1.2.3", "<=1.2.3", true}, {"1.2.4", "<=1.2.3", false}, {"1.2.2", "<1.2.3", true}, {"1.2.3", "<1.2.3", false},
		{"1.4.0", ">=1.2.0 <2.0.0", true}, {"2.0.0", ">=1.2.0 <2.0.0", false}, {"1.9.9", "1.x", true}, {"2.0.0", "1.x", false}, {"1.2.9", "1.2.x", true},
		{"1.3.0", "1.2", false}, {"1.2.5", "1.2", true}, {"1.2.5", "1", true}, {"3.0.0", "1", false}, {"0.0.0", "*", true}, {"5.5.5", "x", true}, {"5.5.5", "  >=  1.0.0  ", true}, {"1.2.3", ">= 1.2.0", true}, {"1.1.0", ">= 1.2.0", false}, {"1.2.3", "^ 1.2.0", true}, {"1.4.0", ">= 1.2.0 < 2.0.0", true},
		{"1.9.0", "^1.2.3", true}, {"2.0.0", "^1.2.3", false}, {"1.2.2", "^1.2.3", false}, {"0.2.9", "^0.2.3", true}, {"0.3.0", "^0.2.3", false},
		{"0.0.3", "^0.0.3", true}, {"0.0.4", "^0.0.3", false}, {"0.0.5", "^0.0", true}, {"0.1.0", "^0.0", false}, {"0.9.9", "^0", true}, {"1.0.0", "^0", false},
		{"1.0.0", "^*", true}, {"1.2.9", "~1.2.3", true}, {"1.3.0", "~1.2.3", false}, {"1.9.0", "~1", true}, {"2.0.0", "~1", false}, {"7.0.0", "~*", true},
		{"1.2.3", "1.2.3 - 2.0.0", true}, {"2.0.0", "1.2.3 - 2.0.0", true}, {"2.0.1", "1.2.3 - 2.0.0", false}, {"2.3.9", "1.2.3 - 2.3", true}, {"2.4.0", "1.2.3 - 2.3", false},
		{"1.2.9", "~1.2.3 || >=3", true}, {"3.1.0", "~1.2.3 || >=3", true}, {"2.5.0", "~1.2.3 || >=3", false}, {"1.5.0", ">1.2", true}, {"1.2.9", ">1.2", false},
		{"1.2.9", "<=1.2", true}, {"1.3.0", "<=1.2", false}, {"1.0.0", ">*", false}, {"1.0.0", "<*", false}, {"1.0.0", ">=*", true}, {"1.0.0", "v1.0.0", true},
		{"1.5.0-rc.1", "^1.2.0", false}, {"1.5.0-rc.1", ">=1.5.0-rc.0", true}, {"1.5.1-rc.1", ">=1.5.0-rc.0", false}, {"1.5.0-rc.1", "1.5.0-rc.1", true},
	}
	s := newSurface(t, ResultAny, Limits{})
	for _, c := range cases {
		v, err := evalText(t, s, "semver.satisfies('"+c.version+"', '"+c.rng+"')")
		if err != nil {
			t.Errorf("satisfies(%q, %q): %v", c.version, c.rng, err)
			continue
		}
		if got, _ := v.Bool(); got != c.want {
			t.Errorf("satisfies(%q, %q) = %v, want %v", c.version, c.rng, got, c.want)
		}
	}
	evalCases(t, s, [][2]string{
		{"semver.satisfies('1.0.0', '>>1')", "!range"}, {"semver.satisfies('1.0.0', '1.2.3.4')", "!not a version or a range"}, {"semver.satisfies('1.0.0', 'a.b')", "!not a version or a range"},
		{"semver.satisfies('1.0.0', '1.2-rc')", "!not a version or a range"}, {"semver.satisfies('x', '1')", "!not a version"},
		{"semver.satisfies('1.0.0', '" + repeat("1", 300) + "')", "!longer than the 256 allowed"}, {"semver.satisfies('1.0.0', '^1.2.3 - 2')", "!not a version or a range"},
		{"semver.satisfies('1.0.0', '')", "!the range is empty"}, {"semver.satisfies('1.0.0', '1 ||')", "!the range is empty"}, {"semver.satisfies('1.0.0', '|| 1')", "!the range is empty"},
		{"semver.satisfies('1.2.3', '1.2.3-')", "!not a version or a range"}, {"semver.satisfies('1.2.3', '^1.2.3-')", "!not a version or a range"},
		{"semver.satisfies('1.2.3', '1.x.3')", "!not a version or a range"}, {"semver.satisfies('1.2.3', 'x.2.3')", "!not a version or a range"},
		{"semver.satisfies('1.2.3', '01.2.3')", "!not a version or a range"}, {"semver.satisfies('1.2.3', '1.02.3')", "!not a version or a range"},
		{"semver.satisfies('1.2.3', '1.2.3+build')", "!not a version or a range"}, {"semver.satisfies('1.2.3', '1.2.x-rc.1')", "!not a version or a range"},
		{"semver.satisfies('1.2.3', '1.2.3-01')", "!not a version or a range"}, {"semver.satisfies('1.2.3', '>=')", "!not a version or a range"},
		{"semver.satisfies('1.2.3', '1.2.3 -2.0.0')", "!not a version or a range"}, {"semver.satisfies('1.2.3', '>=>1')", "!not a version or a range"},
	})
}
