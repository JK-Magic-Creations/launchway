package blob

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// ErrStoreNotUsable means the placement names a store that failed its self-check, or has not been checked: no new session is
// made for it, so nothing new is written there.
var ErrStoreNotUsable = errors.New("blob: the store has not passed its self-check")

// StoreReport is what the self-check found about one store, kept with the store while the program runs.
type StoreReport struct {
	ID        string
	CheckedAt time.Time
	Passed    bool
	// Failures are what the store did wrong; a store with any is not used for new writes.
	Failures []string
	// Notes are what could not be checked from here, and why that is acceptable.
	Notes []string
	// ClockSkew is the store's clock less ours, when the store tells its time.
	ClockSkew time.Duration
}

// health is the reports of the stores.
type health struct {
	mu      sync.RWMutex
	reports map[string]StoreReport
}

func (h *health) record(r StoreReport) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reports == nil {
		h.reports = map[string]StoreReport{}
	}
	h.reports[r.ID] = r
}

func (h *health) report(id string) (StoreReport, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	r, ok := h.reports[id]
	return r, ok
}

// StoreReports are the reports of the last self-check, by store id.
func (s *Service) StoreReports() []StoreReport {
	var out []StoreReport
	for _, id := range s.cfg.Stores.IDs() {
		if r, ok := s.health.report(id); ok {
			out = append(out, r)
		}
	}
	return out
}

// usableStore refuses a store that failed its self-check or has not been checked.
func (s *Service) usableStore(id string) error {
	r, ok := s.health.report(id)
	switch {
	case !ok:
		return fmt.Errorf("%w: %q has not been checked (call CheckStores when the program starts)", ErrStoreNotUsable, id)
	case !r.Passed:
		return fmt.Errorf("%w: %q failed: %v", ErrStoreNotUsable, id, r.Failures)
	}
	return nil
}

// CheckStores runs the self-check of every registered store and records the reports. A store that cannot do what the part relies
// on is not used for new writes. It is called when the program starts, and again when an operator wants to see a store again
// (after a change of its bucket settings, say). It returns the reports; the error is only for a context that ended.
//
// A store that carries bytes is checked by doing: a multipart object is written and read back at once (read after write), a
// second multipart upload to the same key must be refused by the store (the create-only conditional write every upload ends in) and
// leave the first object as it was, the object is found by a listing under its prefix when the store lists, deleted and then missing,
// and the store's clock, where it tells it, must be within a tenth of the URL lifetime of ours (a signed URL is judged by the
// store's clock). A store behind an agent or an outside system moves no bytes through here: the operations that move none are
// tried, and that its conditional write is refused is for the system that owns the bytes.
func (s *Service) CheckStores(ctx context.Context) ([]StoreReport, error) {
	var out []StoreReport
	for _, id := range s.cfg.Stores.IDs() {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		spec, _ := s.cfg.Stores.get(id)
		r := StoreReport{ID: id, CheckedAt: s.now()}
		p := &prober{ctx: ctx, to: s.cfg.StoreTimeout, st: spec.Store, report: &r}
		if spec.carries() {
			p.checkCarrying(s.now, s.cfg.GrantTTL)
		} else {
			p.checkRemote()
		}
		r.Passed = len(r.Failures) == 0
		s.health.record(r)
		out = append(out, r)
	}
	return out, nil
}

// prober is the steps of the self-check of one store.
type prober struct {
	ctx    context.Context
	to     time.Duration
	st     store.Store
	report *StoreReport
}

func (p *prober) fail(format string, args ...any) {
	p.report.Failures = append(p.report.Failures, fmt.Sprintf(format, args...))
}

func (p *prober) note(format string, args ...any) {
	p.report.Notes = append(p.report.Notes, fmt.Sprintf(format, args...))
}

func probeKey() (string, error) {
	id, err := store.RandomHex(16)
	if err != nil {
		return "", err
	}
	return store.ProbePrefix + id, nil
}

// upload writes data as the one part of a multipart upload of key and completes it; the error of the completion is returned as it
// came, so that a refusal can be told from a failure.
func (p *prober) upload(key string, data []byte) (uploadID string, parts []store.Part, err error) {
	uploadID, err = storeCall(p.ctx, p.to, func(ctx context.Context) (string, error) { return p.st.CreateUpload(ctx, key) })
	if err != nil {
		return "", nil, fmt.Errorf("starting an upload: %w", err)
	}
	etag, err := storeCall(p.ctx, p.to, func(ctx context.Context) (string, error) {
		return p.st.UploadPart(ctx, key, uploadID, 1, bytes.NewReader(data), int64(len(data)), store.SHA256Hex(data))
	})
	if err != nil {
		return uploadID, nil, fmt.Errorf("writing a part: %w", err)
	}
	return uploadID, []store.Part{{Number: 1, ETag: etag, SHA256: store.SHA256Hex(data)}}, nil
}

func (p *prober) read(key string) ([]byte, error) {
	return storeCall(p.ctx, p.to, func(ctx context.Context) ([]byte, error) {
		r, err := p.st.Open(ctx, key, 0, -1)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, 1<<20))
		return b, errors.Join(err, r.Close())
	})
}

// checkCarrying is the self-check of a store this process moves bytes through.
func (p *prober) checkCarrying(now func() time.Time, grantTTL time.Duration) {
	if err := p.st.Check(p.ctx); err != nil {
		p.fail("the store's own probe: %v", err)
		return
	}
	key, err := probeKey()
	if err != nil {
		p.fail("making a probe key: %v", err)
		return
	}
	defer func() {
		if derr := storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.Delete(ctx, key) }); derr != nil {
			p.fail("deleting the probe object: %v", derr)
		}
	}()
	first := []byte("first write of the self-check of " + key)
	if !p.firstWrite(key, first) {
		return
	}
	p.secondWriteIsRefused(key, first)
	p.listing(key)
	p.clock(now, grantTTL)
}

// firstWrite writes the object by a multipart upload and reads it back; it says whether the rest can go on.
func (p *prober) firstWrite(key string, data []byte) bool {
	id, parts, err := p.upload(key, data)
	if err != nil {
		p.fail("%v", err)
		return false
	}
	listed, err := storeCall(p.ctx, p.to, func(ctx context.Context) ([]store.Part, error) { return p.st.ListParts(ctx, key, id) })
	if err != nil || len(listed) != 1 || listed[0].Size != int64(len(data)) {
		p.fail("the parts of an upload are not listed as they were written: %v, %v", listed, err)
		return false
	}
	if err = storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.CompleteUpload(ctx, key, id, parts) }); err != nil {
		p.fail("completing an upload: %v", err)
		return false
	}
	got, err := p.read(key)
	if err != nil || !bytes.Equal(got, data) {
		p.fail("an object read back at once is not what was written (read after write): %d bytes, %v", len(got), err)
		return false
	}
	return true
}

// secondWriteIsRefused is the create-only conditional write: another upload to a key that holds an object must not replace it.
func (p *prober) secondWriteIsRefused(key string, first []byte) {
	other := []byte("a different second write, which must not land: " + key)
	id, parts, err := p.upload(key, other)
	if err != nil {
		p.fail("%v", err)
		return
	}
	cerr := storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.CompleteUpload(ctx, key, id, parts) })
	switch {
	case cerr == nil:
		p.fail("the store accepted a second write of a key that holds an object (no create-only conditional write: If-None-Match: *)")
	case !errors.Is(cerr, store.ErrExists):
		p.fail("the second write of a key was refused with something other than a failed precondition: %v", cerr)
	}
	if aerr := storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.AbortUpload(ctx, key, id) }); aerr != nil {
		p.fail("aborting an upload: %v", aerr)
	}
	if got, rerr := p.read(key); rerr != nil || !bytes.Equal(got, first) {
		p.fail("the object was changed by the second write: %v", rerr)
	}
}

// listing looks for the probe under its prefix, when the store can list.
func (p *prober) listing(key string) {
	l, ok := p.st.(store.Lister)
	if !ok {
		p.note("the store does not list, so it is not reconciled against the rows")
		return
	}
	page, err := storeCall(p.ctx, p.to, func(ctx context.Context) ([]store.Entry, error) { return l.List(ctx, key, "", 10) })
	if err != nil {
		p.fail("listing under the prefix: %v", err)
		return
	}
	found := false
	for _, e := range page {
		found = found || e.Key == key
	}
	if !found {
		p.fail("a listing under the prefix of a written object does not show it")
	}
}

// clock compares the store's clock with ours.
func (p *prober) clock(now func() time.Time, grantTTL time.Duration) {
	c, ok := p.st.(store.Clocked)
	if !ok {
		p.note("the store does not tell its time, so the skew of its clock against the URL lifetime is not measured")
		return
	}
	at, err := storeCall(p.ctx, p.to, func(ctx context.Context) (time.Time, error) { return c.ServerTime(ctx) })
	if err != nil {
		p.fail("asking the store for its time: %v", err)
		return
	}
	p.report.ClockSkew = at.Sub(now())
	// A tenth of the URL lifetime, at most MaxStoreSkew (the lifetime is at most MaxGrantTTL), which the erasure fence allows for.
	if bound := min(max(grantTTL/10, time.Second), MaxStoreSkew); p.report.ClockSkew > bound || -p.report.ClockSkew > bound {
		p.fail("the store's clock is %v from ours, more than a tenth (%v) of the URL lifetime %v", p.report.ClockSkew, bound, grantTTL)
	}
}

// checkRemote is the self-check of a store behind an agent or an outside system, which moves no bytes through here.
func (p *prober) checkRemote() {
	key, err := probeKey()
	if err != nil {
		p.fail("making a probe key: %v", err)
		return
	}
	id, err := storeCall(p.ctx, p.to, func(ctx context.Context) (string, error) { return p.st.CreateUpload(ctx, key) })
	if err != nil {
		p.fail("starting an upload: %v", err)
		return
	}
	if _, err = storeCall(p.ctx, p.to, func(ctx context.Context) ([]store.Part, error) { return p.st.ListParts(ctx, key, id) }); err != nil {
		p.fail("listing the parts of an upload: %v", err)
	}
	if err = storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.AbortUpload(ctx, key, id) }); err != nil {
		p.fail("aborting an upload: %v", err)
	}
	if _, err = storeCall(p.ctx, p.to, func(ctx context.Context) (int64, error) { return p.st.Stat(ctx, key) }); !errors.Is(err, store.ErrNotFound) {
		p.fail("an object that was never written is not reported missing: %v", err)
	}
	if err = storeDo(p.ctx, p.to, func(ctx context.Context) error { return p.st.Delete(ctx, key) }); err != nil {
		p.fail("deleting a missing object: %v", err)
	}
	p.note("no bytes move through here: that a second write of a key is refused is for the system that holds the bytes")
}
