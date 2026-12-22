package access_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// objectsWorld is an item of the kind the world's objects declare, held by a Station under a fence.
type objectsWorld struct {
	*apiWorld
	st    *station
	item  uuid.UUID
	fence int64
}

func newObjectsWorld(t *testing.T) *objectsWorld {
	t.Helper()
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, f.slug, f.pool.ID, []string{"linux"}, 1).Code)
	item := f.enqueue(f.pool.ID, "linux")
	var claimed []stations.Claim
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		claimed, err = f.s.queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.joined.Station}, 1)
		return err
	})
	if len(claimed) != 1 || claimed[0].Item != item {
		t.Fatalf("claimed %v, want the item", claimed)
	}
	return &objectsWorld{apiWorld: f, st: st, item: item, fence: claimed[0].Fence}
}

// bytesAs sends the bytes of a part as the Station, signed for its body, with the digest of the bytes in the header.
func (o *objectsWorld) bytesAs(target string, data []byte, sum string) reply {
	o.t.Helper()
	path, query, _ := strings.Cut(target, "?")
	token, err := stationkey.NewFor(o.st.key, o.st.joined.Organization, o.st.joined.Station, o.st.joined.KeyVersion,
		stationkey.Request{Method: "PUT", Path: path, RawQuery: query, Body: data}, o.w.clk.Now(), time.Minute)
	if err != nil {
		o.t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(o.t.Context(), "PUT", target, bytes.NewReader(data))
	r.RemoteAddr = "203.0.113.20:40000"
	r.Header.Set("Authorization", "Station "+token)
	r.Header.Set("Content-Type", "application/octet-stream")
	if sum != "" {
		r.Header.Set("X-Content-SHA256", sum)
	}
	return o.serve(r)
}

func digestOf(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func (o *objectsWorld) object(name, tail string) string {
	return itemPath(o.slug, o.item, "objects/"+name+"/"+tail)
}

// A part of a log is appended at the offset the object ends at, and the answer says how many bytes it holds; a part at another place is a
// conflict that says where the object ends, one past the limit and one of an object the kind does not declare are refused, and a log is
// ended once with the size it holds.
func TestAStationAppendsToTheLogOfItsItemAndEndsIt(t *testing.T) {
	o := newObjectsWorld(t)
	fence := strconv.FormatInt(o.fence, 10)
	part := []byte("hello ")
	r := o.bytesAs(o.object("log", "parts?fence="+fence+"&offset=0"), part, digestOf(part))
	var got access.StationObjectAppended
	if err := json.Unmarshal(r.body, &got); r.status != 200 || err != nil || got.Received != 6 {
		t.Fatalf("the first part: %d %s", r.status, r.body)
	}
	for name, c := range map[string]struct {
		target string
		data   []byte
		status int
	}{
		"a part at another place":          {o.object("log", "parts?fence="+fence+"&offset=2"), []byte("x"), 409},
		"a part past the limit":            {o.object("log", "parts?fence="+fence+"&offset=6"), make([]byte, 64), 422},
		"an object the kind does not give": {o.object("secrets", "parts?fence="+fence+"&offset=0"), []byte("x"), 404},
		"a part of an object sent whole":   {o.object("artifact", "parts?fence="+fence+"&offset=0"), []byte("x"), 409},
		"another fence":                    {o.object("log", "parts?fence="+strconv.FormatInt(o.fence+1, 10)+"&offset=6"), []byte("x"), 409},
		"no fence":                         {o.object("log", "parts?offset=6"), []byte("x"), 400},
		"an offset that is not a number":   {o.object("log", "parts?fence="+fence+"&offset=-3"), []byte("x"), 400},
		"an item that is not there":        {itemPath(o.slug, uuid.New(), "objects/log/parts?fence="+fence+"&offset=0"), []byte("x"), 409},
	} {
		if r = o.bytesAs(c.target, c.data, digestOf(c.data)); r.status != c.status {
			t.Errorf("%s: %d %s, want %d", name, r.status, r.body, c.status)
		}
	}
	end := o.as(o.st, "PUT", o.object("log", "commit"), access.StationObjectCommit{Fence: o.fence, Size: 6})
	var ended access.StationObjectCommitted
	if err := json.Unmarshal(end.body, &ended); end.status != 200 || err != nil || ended.Size != 6 {
		t.Errorf("the end of the log: %d %s", end.status, end.body)
	}
	if again := o.as(o.st, "PUT", o.object("log", "commit"), access.StationObjectCommit{Fence: o.fence, Size: 7}); again.status != 422 {
		t.Errorf("an end with another size: %d %s", again.status, again.body)
	}
}

// An object is sent whole as the Station is told to: started once, sent in the parts the start says, and ended; a digest that is not
// SHA-256 and a part number that is not one are refused.
func TestAStationSendsAnObjectWholeInTheParts(t *testing.T) {
	o := newObjectsWorld(t)
	fence := strconv.FormatInt(o.fence, 10)
	start := o.as(o.st, "PUT", o.object("artifact", "start"), access.StationObjectStart{Fence: o.fence, Size: 20})
	var session access.StationObjectSession
	if err := json.Unmarshal(start.body, &session); start.status != 200 || err != nil || session.Parts != 3 || session.PartSize != 8 {
		t.Fatalf("the start: %d %s", start.status, start.body)
	}
	if over := o.as(o.st, "PUT", o.object("artifact", "start"), access.StationObjectStart{Fence: o.fence, Size: 65}); over.status != 422 {
		t.Errorf("a start past the limit: %d %s", over.status, over.body)
	}
	for n := 1; n <= session.Parts; n++ {
		part := make([]byte, 8)
		if r := o.bytesAs(o.object("artifact", "parts/"+strconv.Itoa(n)+"?fence="+fence), part, digestOf(part)); r.status != 200 {
			t.Fatalf("part %d: %d %s", n, r.status, r.body)
		}
	}
	o.refusedParts(fence)
	end := o.as(o.st, "PUT", o.object("artifact", "commit"), access.StationObjectCommit{Fence: o.fence, Size: 20, SHA256: strings.Repeat("0", 64)})
	var ended access.StationObjectCommitted
	if err := json.Unmarshal(end.body, &ended); end.status != 200 || err != nil || ended.Size != 20 {
		t.Errorf("the end of the object: %d %s", end.status, end.body)
	}
	if end = o.as(o.st, "PUT", o.object("artifact", "commit"), map[string]any{"fence": o.fence, "size": 20, "sha256": "zz"}); end.status == 200 {
		t.Errorf("a digest that is not hexadecimal was taken: %d %s", end.status, end.body)
	}
}

// refusedParts checks the parts the routes of a whole object refuse: a number that is not one, a part of an object that grows, and a digest
// that is not SHA-256.
func (o *objectsWorld) refusedParts(fence string) {
	o.t.Helper()
	t := o.t
	for name, c := range map[string]struct {
		target string
		status int
	}{
		"a part number that is not one": {o.object("artifact", "parts/x?fence="+fence), 400},
		"part zero":                     {o.object("artifact", "parts/0?fence="+fence), 400},
		"a part of a log":               {o.object("log", "parts/1?fence="+fence), 409},
	} {
		if r := o.bytesAs(c.target, []byte("x"), digestOf([]byte("x"))); r.status != c.status {
			t.Errorf("%s: %d %s, want %d", name, r.status, r.body, c.status)
		}
	}
	if bad := o.as(o.st, "PUT", o.object("artifact", "commit"), map[string]any{"fence": o.fence, "size": 20, "sha256": "not hex"}); bad.status != 400 && bad.status != 422 {
		t.Errorf("a digest that is not SHA-256: %d %s", bad.status, bad.body)
	}
}
