package api

import (
	"testing"
)

// A Range header is one range of bytes, in one of three forms; what is not one is ignored, so the whole file is given, and a range that
// starts after the end is the one that is refused.
func TestARangeHeaderIsReadInItsThreeFormsAndAnythingElseIsIgnored(t *testing.T) {
	for _, c := range []struct {
		header string
		want   ByteRange
	}{
		{"bytes=0-99", ByteRange{Set: true, First: 0, Last: 99}},
		{"bytes=100-", ByteRange{Set: true, First: 100, Last: -1}},
		{"bytes=-50", ByteRange{Set: true, Suffix: 50}},
		{" bytes=5-5 ", ByteRange{Set: true, First: 5, Last: 5}},
		{"", ByteRange{}},
		{"bytes=", ByteRange{}},
		{"bytes=-", ByteRange{}},
		{"bytes=-0", ByteRange{}},
		{"bytes=9-3", ByteRange{}},
		{"bytes=0-1,5-9", ByteRange{}},
		{"items=0-9", ByteRange{}},
		{"bytes=a-b", ByteRange{}},
		{"bytes=0-9999999999999999999", ByteRange{}},
	} {
		if got := parseRange(c.header); got != c.want {
			t.Errorf("%q reads as %+v, want %+v", c.header, got, c.want)
		}
	}
}

// A range names the part of a file it can, is cut at the end of the file, and is not satisfiable when it starts at or after the end.
func TestARangeNamesThePartOfTheFileItCan(t *testing.T) {
	for _, c := range []struct {
		name         string
		r            ByteRange
		total        int64
		start, count int64
		ok           bool
	}{
		{"no range gives the whole file", ByteRange{}, 10, 0, 10, true},
		{"a range inside the file", ByteRange{Set: true, First: 2, Last: 4}, 10, 2, 3, true},
		{"a range that ends after the file is cut", ByteRange{Set: true, First: 8, Last: 99}, 10, 8, 2, true},
		{"a range to the end", ByteRange{Set: true, First: 4, Last: -1}, 10, 4, 6, true},
		{"the last bytes", ByteRange{Set: true, Suffix: 3}, 10, 7, 3, true},
		{"more last bytes than the file has", ByteRange{Set: true, Suffix: 30}, 10, 0, 10, true},
		{"a range that starts at the end", ByteRange{Set: true, First: 10, Last: -1}, 10, 0, 0, false},
		{"the last bytes of an empty file", ByteRange{Set: true, Suffix: 3}, 0, 0, 0, false},
		{"the whole of an empty file", ByteRange{}, 0, 0, 0, true},
	} {
		start, count, ok := c.r.Resolve(c.total)
		if start != c.start || count != c.count || ok != c.ok {
			t.Errorf("%s: %d, %d, %v; want %d, %d, %v", c.name, start, count, ok, c.start, c.count, c.ok)
		}
	}
}
