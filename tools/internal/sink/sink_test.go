package sink

import (
	"bytes"
	"errors"
	"testing"
)

type failing struct{ writes int }

func (f *failing) Write([]byte) (int, error) {
	f.writes++
	return 0, errors.New("closed")
}

func TestWrites(t *testing.T) {
	var buf bytes.Buffer
	s := New(&buf)
	s.Println("a", 1)
	s.Printf("%s-%d\n", "b", 2)
	if buf.String() != "a 1\nb-2\n" || s.Err() != nil {
		t.Fatalf("got %q, %v", buf.String(), s.Err())
	}
}

func TestKeepsTheFirstErrorAndStopsWriting(t *testing.T) {
	w := &failing{}
	s := New(w)
	s.Println("x")
	s.Printf("y")
	s.Println("z")
	if s.Err() == nil || w.writes != 1 {
		t.Fatalf("error %v after %d writes, want an error after 1", s.Err(), w.writes)
	}
}
