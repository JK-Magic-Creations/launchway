package engine

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The bundle of an archived run: one object in the blob store, written when a run is pruned, made of gzip members laid
// end to end (so it is one valid gzip file): the head (everything but the logs), one member for each step attempt's log
// lines, and a tail. The index row in the database lists the members with where they start, how long they are and
// their SHA-256, so a step's log is read without reading the rest. Each line of a member is {"t": kind, "d": data}. The kinds, in order: bundle (the format and the run's ID), run (the run as its page
// shows it), event (one per event of the run's log, which holds its approvals and decisions), decision (what was decided
// about the events that made the run), test (the test summary of a step attempt), audit (the audit entries about the
// run), log (one line of a step's log), and end.

// BundleVersion is the format of a bundle.
const BundleVersion = 1

// maxBundleLogBytes bounds the log text of one bundle. A Sortie with more is not archived and so not pruned: a bundle
// that left lines out would be a copy that lies.
const maxBundleLogBytes = 512 << 20

// ErrBundleTooLarge says a Sortie's logs are more than a bundle takes.
var ErrBundleTooLarge = errors.New("the Flight's logs are larger than one bundle holds")

const bundlePartSize = 8 << 20

type bundleLine struct {
	T string          `json:"t"`
	D json.RawMessage `json:"d"`
}

// partWriter writes what it is given to a blob store object as a multipart upload.
type partWriter struct {
	ctx   context.Context
	store blobstore.Store
	key   string
	up    string
	buf   []byte
	parts []blobstore.Part
	err   error
}

func newPartWriter(ctx context.Context, s blobstore.Store, key string) (*partWriter, error) {
	up, err := s.CreateUpload(ctx, key)
	if err != nil {
		return nil, err
	}
	return &partWriter{ctx: ctx, store: s, key: key, up: up}, nil
}

func (w *partWriter) flush() error {
	etag, err := w.store.UploadPart(w.ctx, w.key, w.up, len(w.parts)+1, w.buf)
	if err != nil {
		return err
	}
	w.parts = append(w.parts, blobstore.Part{Number: len(w.parts) + 1, ETag: etag})
	w.buf = w.buf[:0]
	return nil
}

func (w *partWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	w.buf = append(w.buf, p...)
	for len(w.buf) >= bundlePartSize {
		etag, err := w.store.UploadPart(w.ctx, w.key, w.up, len(w.parts)+1, w.buf[:bundlePartSize])
		if err != nil {
			w.err = err
			return 0, err
		}
		w.parts = append(w.parts, blobstore.Part{Number: len(w.parts) + 1, ETag: etag})
		w.buf = append(w.buf[:0], w.buf[bundlePartSize:]...)
	}
	return len(p), nil
}

// finish completes the object, or throws the upload away when something went wrong before.
func (w *partWriter) finish(failed error) error {
	if failed == nil && w.err == nil {
		failed = w.flush()
		if failed == nil {
			failed = w.store.CompleteUpload(w.ctx, w.key, w.up, w.parts)
		}
	}
	if failed == nil {
		failed = w.err
	}
	if failed != nil {
		_ = w.store.AbortUpload(context.WithoutCancel(w.ctx), w.key, w.up)
	}
	return failed
}

type sumWriter struct {
	w io.Writer
	h hash.Hash
	n int64
}

func (s *sumWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.h.Write(p[:n])
	s.n += int64(n)
	return n, err
}

// memberIndex is where one gzip member of a bundle is.
type memberIndex struct {
	Kind    string `json:"kind"` // head, logs or tail
	Step    string `json:"step,omitempty"`
	Attempt int    `json:"attempt,omitempty"`
	Offset  int64  `json:"offset"`
	Length  int64  `json:"length"`
	Lines   int    `json:"lines,omitempty"`
	Digest  string `json:"digest"` // SHA-256 of the member's bytes as stored
}

// bundleSink writes a bundle as members, and records them.
type bundleSink struct {
	sw    *sumWriter
	gz    *gzip.Writer
	h     hash.Hash
	enc   *json.Encoder
	cur   memberIndex
	open  bool
	index []memberIndex
}

func (b *bundleSink) begin(kind, step string, attempt int) error {
	if err := b.finish(); err != nil {
		return err
	}
	b.h = sha256.New()
	b.gz = gzip.NewWriter(io.MultiWriter(b.sw, b.h))
	b.enc = json.NewEncoder(b.gz)
	b.cur, b.open = memberIndex{Kind: kind, Step: step, Attempt: attempt, Offset: b.sw.n}, true
	return nil
}

func (b *bundleSink) finish() error {
	if !b.open {
		return nil
	}
	b.open = false
	if err := b.gz.Close(); err != nil {
		return err
	}
	b.cur.Length = b.sw.n - b.cur.Offset
	b.cur.Digest = hex.EncodeToString(b.h.Sum(nil))
	b.index = append(b.index, b.cur)
	return nil
}

func (b *bundleSink) put(kind string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if b.cur.Kind == "logs" {
		b.cur.Lines++
	}
	return b.enc.Encode(bundleLine{T: kind, D: raw})
}

// archiveRun writes a run's bundle and index row, unless it has them already, and returns the row. The object has a key
// of its own each time, so no existing object is overwritten; it is read back and compared with what was written
// before the row says it exists, and a row another server wrote first wins.
func (e *Engine) archiveRun(ctx context.Context, runID string) (store.ArchiveRow, error) {
	if row, ok, err := store.ArchiveGet(ctx, e.Database(), runID); err != nil || ok {
		return row, err
	}
	blobs, err := e.storeOrErr()
	if err != nil {
		return store.ArchiveRow{}, err
	}
	sum, err := e.runSummary(runID)
	if err != nil {
		return store.ArchiveRow{}, err
	}
	key := "history/" + runID + "-" + strings.TrimPrefix(ids.New("b"), "b_") + ".ndjson.gz"
	pw, err := newPartWriter(ctx, blobs, key)
	if err != nil {
		return store.ArchiveRow{}, err
	}
	sink := &bundleSink{sw: &sumWriter{w: pw, h: sha256.New()}}
	werr := e.writeBundle(ctx, sink, runID)
	if werr == nil {
		werr = sink.finish()
	}
	if err := pw.finish(werr); err != nil {
		return store.ArchiveRow{}, fmt.Errorf("writing the bundle of run %s: %w", runID, err)
	}
	digest := hex.EncodeToString(sink.sw.h.Sum(nil))
	discard := func() { _ = blobs.Delete(context.WithoutCancel(ctx), key) }
	if err := verifyObject(ctx, blobs, key, sink.sw.n, digest); err != nil {
		discard()
		return store.ArchiveRow{}, fmt.Errorf("the bundle of run %s did not read back as written: %w", runID, err)
	}
	idx, _ := json.Marshal(sink.index)
	row := store.ArchiveRow{RunID: runID, Project: sum.Project, Number: sum.Number, PipelineFile: sum.PipelineFile, Branch: sum.Branch,
		Tag: sum.Tag, SHA: sum.SHA, Actor: sum.Actor, Event: sum.Event, Status: string(sum.Status), CreatedAt: sum.CreatedAt,
		StartedAt: sum.StartedAt, FinishedAt: sum.FinishedAt, BundleKey: key, BundleDigest: digest,
		BundleBytes: sink.sw.n, BundleIndex: string(idx), ArchivedAt: e.now().UnixMilli()}
	unlock := e.writeLock()
	defer unlock()
	if err := store.ArchivePut(ctx, e.Database(), row); err != nil {
		discard()
		return store.ArchiveRow{}, err
	}
	won, _, err := store.ArchiveGet(ctx, e.Database(), runID)
	if err != nil {
		return row, err
	}
	if won.BundleKey != key { // another server archived the Sortie first: keep its bundle, drop this one
		discard()
		return won, nil
	}
	return row, nil
}

// verifyObject reads an object back and compares its size and SHA-256.
func verifyObject(ctx context.Context, blobs blobstore.Store, key string, size int64, digest string) error {
	got, err := blobs.Stat(ctx, key)
	if err != nil {
		return err
	}
	if got != size {
		return fmt.Errorf("it has %d bytes, not %d", got, size)
	}
	body, err := blobs.Open(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	defer body.Close()
	h := sha256.New()
	if _, err := io.Copy(h, body); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("its SHA-256 differs")
	}
	return nil
}

// ArchiveRun archives a run now, whatever its age, and returns its index row. The run stays.
func (e *Engine) ArchiveRun(ctx context.Context, runID string) (store.ArchiveRow, error) {
	if !e.knows(schemaHistory) {
		return store.ArchiveRow{}, fmt.Errorf("%w: this database has not been brought to the schema that keeps run history", ErrConflict)
	}
	return e.archiveRun(ctx, runID)
}

func (e *Engine) writeBundle(ctx context.Context, b *bundleSink, runID string) error {
	if err := b.begin("head", "", 0); err != nil {
		return err
	}
	if err := b.put("bundle", map[string]any{"version": BundleVersion, "run_id": runID, "archived_at": e.now().UnixMilli()}); err != nil {
		return err
	}
	var project string
	var number int
	if d, err := e.GetRun(runID); err == nil {
		project, number = d.Project, d.Number
		if err := b.put("run", d); err != nil {
			return err
		}
	} else if errors.Is(err, ErrNotFound) {
		sum, err := e.runSummary(runID)
		if err != nil {
			return err
		}
		project, number = sum.Project, sum.Number
		if err := b.put("run", sum); err != nil {
			return err
		}
	} else {
		return err
	}
	if evs, err := e.Events(runID); err == nil {
		for _, ev := range evs {
			if err := b.put("event", ev); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	decisions, err := store.RunDecisions(ctx, e.Database(), project, number)
	if err != nil {
		return err
	}
	for _, d := range decisions {
		if err := b.put("decision", d); err != nil {
			return err
		}
	}
	tests, err := store.RunTestReports(ctx, e.Database(), runID)
	if err != nil {
		return err
	}
	for _, t := range tests {
		if err := b.put("test", t); err != nil {
			return err
		}
	}
	audits, err := store.RunAuditEntries(ctx, e.Database(), runID)
	if err != nil {
		return err
	}
	for _, a := range audits {
		if err := b.put("audit", a); err != nil {
			return err
		}
	}
	size, lastStep, lastAttempt := 0, "", -1
	err = store.EachRunLog(ctx, e.Database(), runID, func(l store.BundleLog) error {
		if size += len(l.Text); size > maxBundleLogBytes {
			return ErrBundleTooLarge
		}
		if l.Step != lastStep || l.Attempt != lastAttempt {
			lastStep, lastAttempt = l.Step, l.Attempt
			if err := b.begin("logs", l.Step, l.Attempt); err != nil {
				return err
			}
		}
		return b.put("log", l)
	})
	if err != nil {
		return err
	}
	if err := b.begin("tail", "", 0); err != nil {
		return err
	}
	return b.put("end", map[string]any{"members": len(b.index) + 1})
}

// ---- reading a bundle ----

// readMember reads one member of an archived bundle, checks its SHA-256 and returns its lines.
func (e *Engine) readMember(ctx context.Context, row store.ArchiveRow, m memberIndex, fn func(kind string, data json.RawMessage) error) error {
	blobs, err := e.storeOrErr()
	if err != nil {
		return err
	}
	if m.Length > maxMemberBytes {
		return fmt.Errorf("a part of the bundle of run %s is larger than %d MiB and is read only by downloading the bundle", row.RunID, maxMemberBytes>>20)
	}
	body, err := blobs.Open(ctx, row.BundleKey, m.Offset, m.Length)
	if errors.Is(err, blobstore.ErrNotFound) {
		return fmt.Errorf("%w: the bundle of run %s is not in the blob store any more", ErrNotFound, row.RunID)
	}
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, m.Length+1))
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(data); int64(len(data)) != m.Length || hex.EncodeToString(sum[:]) != m.Digest {
		return fmt.Errorf("the bundle of run %s does not match its recorded digest: it was changed or damaged", row.RunID)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()
	return eachLine(gz, fn)
}

// maxMemberBytes bounds what one request reads of a bundle into memory.
const maxMemberBytes = 64 << 20

func eachLine(r io.Reader, fn func(kind string, data json.RawMessage) error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var bl bundleLine
			if jerr := json.Unmarshal(line, &bl); jerr != nil {
				return fmt.Errorf("a line of the bundle is not understood: %w", jerr)
			}
			if ferr := fn(bl.T, bl.D); ferr != nil {
				return ferr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func indexOf(row store.ArchiveRow) ([]memberIndex, error) {
	var idx []memberIndex
	if err := json.Unmarshal([]byte(row.BundleIndex), &idx); err != nil || len(idx) == 0 {
		return nil, fmt.Errorf("the bundle of run %s has no index: download it instead", row.RunID)
	}
	return idx, nil
}

// ArchivedRun is an archived run as its page shows it: everything of the bundle but the log lines, which are read by
// step (ArchivedLogs).
type ArchivedRun struct {
	Index     store.ArchiveRow       `json:"index"`
	Run       json.RawMessage        `json:"run"`
	Events    []json.RawMessage      `json:"events"`
	Decisions []json.RawMessage      `json:"decisions"`
	Tests     []json.RawMessage      `json:"tests"`
	Audit     []json.RawMessage      `json:"audit"`
	LogLines  map[string]map[int]int `json:"log_lines"` // step, attempt, number of lines
}

// ArchiveEntry returns the index row of an archived run.
func (e *Engine) ArchiveEntry(ctx context.Context, runID string) (store.ArchiveRow, error) {
	if !e.knows(schemaHistory) {
		return store.ArchiveRow{}, fmt.Errorf("%w: run %s", ErrNotFound, runID)
	}
	row, ok, err := store.ArchiveGet(ctx, e.Database(), runID)
	if err != nil {
		return row, err
	}
	if !ok {
		return row, fmt.Errorf("%w: no archived run %s", ErrNotFound, runID)
	}
	return row, nil
}

// auditEdge is what a reader who may not read the Logbook sees of an entry: where it is in the chain.
type auditEdge struct {
	ID       int64  `json:"id"`
	Seq      int64  `json:"seq,omitempty"`
	PrevHash string `json:"prev_hash,omitempty"`
	Hash     string `json:"hash,omitempty"`
}

// redactAudit shows an audit entry as its place in the chain only.
func redactAudit(d json.RawMessage) json.RawMessage {
	var a store.AuditRow
	if json.Unmarshal(d, &a) != nil {
		return json.RawMessage(`{}`)
	}
	b, _ := json.Marshal(auditEdge{ID: a.ID, Seq: a.Seq, PrevHash: a.PrevHash, Hash: a.Hash})
	return b
}

// OpenArchivedRun reads an archived run from the head of its bundle, and the number of log lines of each step from the
// index. Without audit, the Logbook entries about the Sortie are shown as their IDs and hashes only.
func (e *Engine) OpenArchivedRun(ctx context.Context, runID string, audit bool) (*ArchivedRun, error) {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return nil, err
	}
	idx, err := indexOf(row)
	if err != nil {
		return nil, err
	}
	out := &ArchivedRun{Index: row, Events: []json.RawMessage{}, Decisions: []json.RawMessage{}, Tests: []json.RawMessage{},
		Audit: []json.RawMessage{}, LogLines: map[string]map[int]int{}}
	for _, m := range idx {
		if m.Kind == "logs" {
			if out.LogLines[m.Step] == nil {
				out.LogLines[m.Step] = map[int]int{}
			}
			out.LogLines[m.Step][m.Attempt] = m.Lines
		}
	}
	err = e.readMember(ctx, row, idx[0], func(kind string, d json.RawMessage) error {
		switch kind {
		case "run":
			out.Run = d
		case "event":
			out.Events = append(out.Events, d)
		case "decision":
			out.Decisions = append(out.Decisions, d)
		case "test":
			out.Tests = append(out.Tests, d)
		case "audit":
			if !audit {
				d = redactAudit(d)
			}
			out.Audit = append(out.Audit, d)
		}
		return nil
	})
	return out, err
}

// ArchivedLogs returns up to limit log lines of one step attempt of an archived run (attempt 0: the last one), after
// the sequence number after, and only those that contain search when it is set (ignoring case), and the attempt. It
// reads only that attempt's part of the bundle.
func (e *Engine) ArchivedLogs(ctx context.Context, runID, step string, attempt, after, limit int, search string) ([]LogLine, int, error) {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return nil, 0, err
	}
	idx, err := indexOf(row)
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 10000 {
		limit = 5000
	}
	var member *memberIndex
	for i, m := range idx {
		if m.Kind == "logs" && m.Step == step && ((attempt == 0 && (member == nil || m.Attempt > member.Attempt)) || m.Attempt == attempt) {
			member = &idx[i]
		}
	}
	if member == nil {
		return []LogLine{}, attempt, nil
	}
	search = strings.ToLower(search)
	out := []LogLine{}
	err = e.readMember(ctx, row, *member, func(kind string, d json.RawMessage) error {
		if kind != "log" || len(out) >= limit {
			return nil
		}
		var l store.BundleLog
		if err := json.Unmarshal(d, &l); err != nil {
			return err
		}
		if int(l.Seq) <= after || (search != "" && !strings.Contains(strings.ToLower(l.Text), search)) {
			return nil
		}
		out = append(out, LogLine{Seq: int(l.Seq), At: l.At, Stream: l.Stream, Text: l.Text})
		return nil
	})
	return out, member.Attempt, err
}

// verifyingReader checks the SHA-256 of what is read through it when it reaches the end.
type verifyingReader struct {
	r      io.Reader
	h      hash.Hash
	digest string
}

func (v *verifyingReader) Read(p []byte) (int, error) {
	n, err := v.r.Read(p)
	v.h.Write(p[:n])
	if errors.Is(err, io.EOF) && hex.EncodeToString(v.h.Sum(nil)) != v.digest {
		return n, errors.New("the bundle does not match its recorded digest: it was changed or damaged")
	}
	return n, err
}

// CopyBundle writes an archived run's bundle to w: the compressed object as stored when raw (which holds the Logbook
// entries as they are, so only for a reader of the Logbook), else its NDJSON lines, with the Logbook entries cut to
// their IDs and hashes unless audit. The object's SHA-256 is checked as it is read.
func (e *Engine) CopyBundle(ctx context.Context, runID string, raw, audit bool, w func(row store.ArchiveRow) (io.Writer, error)) error {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return err
	}
	if raw && !audit {
		return fmt.Errorf("%w: the stored file holds the audit log entries about the Flight; ask for the lines instead", ErrInvalid)
	}
	blobs, err := e.storeOrErr()
	if err != nil {
		return err
	}
	body, err := blobs.Open(ctx, row.BundleKey, 0, -1)
	if err != nil {
		return err
	}
	defer body.Close()
	src := &verifyingReader{r: body, h: sha256.New(), digest: row.BundleDigest}
	out, err := w(row)
	if err != nil {
		return err
	}
	if raw {
		_, err = io.Copy(out, src)
		return err
	}
	gz, err := gzip.NewReader(src)
	if err != nil {
		return err
	}
	defer gz.Close()
	if audit {
		_, err = io.Copy(out, gz)
		return err
	}
	enc := json.NewEncoder(out)
	return eachLine(gz, func(kind string, d json.RawMessage) error {
		if kind == "audit" {
			d = redactAudit(d)
		}
		return enc.Encode(bundleLine{T: kind, D: d})
	})
}

// SearchArchive lists archived runs, newest first.
func (e *Engine) SearchArchive(ctx context.Context, f store.ArchiveFilter) ([]store.ArchiveRow, error) {
	if !e.knows(schemaHistory) {
		return []store.ArchiveRow{}, nil
	}
	return store.ArchiveSearch(ctx, e.Database(), f)
}
