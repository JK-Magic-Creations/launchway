package registry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
)

// Many manifests of the largest size at once, of a shape that costs a decoder the most, from enough Organizations and
// credentials to fill all the room there is for them, take the server a bounded amount of memory: each is refused, for what it
// holds or for there being no room for it.
func TestManyLargeManifestsAtOnceTakeABoundedAmountOfMemory(t *testing.T) {
	w := newWorld(t)
	senders := []struct{ who, at string }{{"developer", "acme"}, {"owner", "acme"}, {"stranger", "globex"}, {"both", "globex"}, {"third", "initech"}, {"fourth", "initech"}}
	for _, s := range senders {
		w.pushBlob(s.who, s.at+"/app", "a layer of "+s.who)
	}
	start := `{"schemaVersion":2,"mediaType":"` + manifestType + `","layers":[{}`
	hostile := start + strings.Repeat(",{}", (4<<20-len(start)-2)/3) + "]}"

	const sends = 48
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	peak, watched := before.HeapAlloc, make(chan struct{})
	watching, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		defer close(watched)
		var now runtime.MemStats
		if ended := wait.Every(watching, time.Millisecond, func(context.Context) {
			runtime.ReadMemStats(&now)
			peak = max(peak, now.HeapAlloc)
		}); watching.Err() == nil {
			t.Error("the watch of the memory ended by itself: ", ended)
		}
	}()
	var sent sync.WaitGroup
	answers := make(chan int, sends)
	for n := range sends {
		sent.Add(1)
		go func() {
			defer sent.Done()
			s := senders[n%len(senders)]
			answers <- w.ask(s.who, http.MethodPut, "/v2/"+s.at+"/app/manifests/v1", hostile, "Content-Type", manifestType).Code
		}()
	}
	sent.Wait()
	stop()
	<-watched
	close(answers)
	got := map[int]int{}
	for status := range answers {
		got[status]++
	}
	if got[http.StatusBadRequest] == 0 || got[http.StatusBadRequest]+got[http.StatusTooManyRequests] != sends {
		t.Errorf("the answers: %v", got)
	}
	// The one body the senders share is theirs, not the server's: what is over it is what the server held.
	if held := peak - before.HeapAlloc; held > 128<<20 {
		t.Errorf("the heap grew by %d MiB", held>>20)
	}
}

// slowBody is a body that sends nothing until it is let go.
type slowBody struct {
	began, goOn chan struct{}
	once        sync.Once
	rest        io.Reader
}

func (s *slowBody) Read(p []byte) (int, error) {
	s.once.Do(func() {
		close(s.began)
		<-s.goOn
	})
	return s.rest.Read(p)
}

func newSlowBody(content string) *slowBody {
	return &slowBody{began: make(chan struct{}), goOn: make(chan struct{}), rest: strings.NewReader(content)}
}

// An upload an Owner ends while its bytes are still arriving leaves no object behind that nothing would give back.
func TestAnUploadEndedWhileItsBytesArriveLeavesNothing(t *testing.T) {
	w := newWorld(t)
	content := strings.Repeat("bytes that arrive too late ", 100)
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	body := newSlowBody(content)
	answered := make(chan int)
	go func() {
		answered <- w.send("developer", http.MethodPut, at+"?digest="+digestOf(content), body).Code
	}()
	<-body.began
	id := at[strings.LastIndex(at, "/")+1:]
	w.want(http.StatusNoContent, w.apiAsk("owner", http.MethodDelete, "/v1/organizations/acme/registry/uploads/"+id), "end it")
	close(body.goOn)
	if status := <-answered; status != http.StatusNotFound {
		t.Errorf("the upload that was ended answered %d", status)
	}
	// The collection lets go once the object is made and has been left a day, and blob storage removes it once its week of undo has passed.
	for _, later := range []time.Duration{25 * time.Hour, 25 * time.Hour, 8 * 24 * time.Hour, 25 * time.Hour} {
		w.later(later)
	}
	if after := w.usage(); after.UsedBytes != 0 || after.HeldBytes != 0 {
		t.Errorf("the storage in use after: %+v", after)
	}
}

// An upload is continued by whoever started it; to anyone else who may push there is no such upload.
func TestAnUploadIsContinuedOnlyByWhoeverStartedIt(t *testing.T) {
	w := newWorld(t)
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodPut, http.MethodDelete} {
		w.want(http.StatusNotFound, w.ask("owner", method, at+"?digest="+digestOf("x"), "x"), "another's "+method)
	}
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, "x"), "one's own")
}

// A manifest that names as many contents as one may is taken in time (measured: under five seconds; the bound leaves room for a busy machine).
func TestAManifestOfThousandsOfContentsIsTakenInTime(t *testing.T) {
	w := newWorld(t)
	w.set(registry.SettingMaxDescriptors, "3000")
	layers := make([]string, 2999)
	for i := range layers {
		layers[i] = "the same layer"
	}
	w.pushBlob("developer", "acme/app", "config")
	w.pushBlob("developer", "acme/app", "the same layer")
	began := time.Now()
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", image("config", layers...), "Content-Type", manifestType), "push")
	t.Logf("%d contents in %s", len(layers)+1, time.Since(began))
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
}

// An upload an Owner ends stops counting towards the uploads the Organization may have open at once, at once.
func TestAnUploadAnOwnerEndsNoLongerCountsTowardsTheOpenUploads(t *testing.T) {
	w := newWorld(t, func(c *blob.Config) { c.Grow.MaxOpenUploads = 1 })
	start := func() *httptest.ResponseRecorder {
		return w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", "")
	}
	at := w.want(http.StatusAccepted, start(), "the one upload").Header().Get("Location")
	w.want(http.StatusTooManyRequests, start(), "one too many")
	w.want(http.StatusNoContent, w.apiAsk("owner", http.MethodDelete, "/v1/organizations/acme/registry/uploads/"+at[strings.LastIndex(at, "/")+1:]), "end it")
	w.want(http.StatusAccepted, start(), "another in its place")
}
