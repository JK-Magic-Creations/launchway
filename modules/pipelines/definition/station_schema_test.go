package definition

import (
	"errors"
	"testing"
)

// A server that knows version 2 ignores a station, so a definition with one needs a version such a server refuses.
func TestADefinitionWithAStationIsNotReadByAnOlderServer(t *testing.T) {
	for _, src := range []string{
		"station: {pool: cloud}\nsteps:\n  a: {image: registry.example.com/i:1, run: x}\n",
		"steps:\n  a: {image: registry.example.com/i:1, run: x, station: {labels: [gpu]}}\n",
	} {
		r := Parse([]byte(src), Options{File: DefaultPath})
		if r.Err() != nil {
			t.Fatal(r.Err())
		}
		data, err := r.Definition.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decode(data, 2); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("a reader of version 2 reads %s: %v", data, err)
		}
		if _, err := Decode(data); err != nil {
			t.Errorf("this reader: %v", err)
		}
	}
}
