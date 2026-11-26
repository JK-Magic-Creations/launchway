package engine

import (
	"bufio"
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
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The bundle of an archived run: one gzip-compressed NDJSON object in the blob store, written when a run is pruned. Each
// line is {"t": kind, "d": data}. The kinds, in order: bundle (the format and the run's ID), run (the run as its page
// shows it), event (one per event of the run's log, which holds its approvals and decisions), decision (what was decided
// about the events that made the run), test (the test summary of a step attempt), audit (the audit entries about the
// run), log (one line of a step's log), truncated (the logs were cut here, see maxBundleLogBytes) and end.

// BundleVersion is the format of a bundle.
const BundleVersion = 1

// maxBundleLogBytes bounds the log text of one bundle; beyond it the bundle says so and stops.
const maxBundleLogBytes = 512 << 20

const bundlePartSize = 8 << 20

type bundleLine struct {
	T string          `json:"t"`
	D json.RawMessage `json:"d"`
}

// bundleKey is where a run's bundle is kept.
func bundleKey(runID string) string { return "history/" + runID + ".ndjson.gz" }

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

// archiveRun writes a run's bundle and index row, unless it has them already, and returns the row.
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
	key := bundleKey(runID)
	pw, err := newPartWriter(ctx, blobs, key)
	if err != nil {
		return store.ArchiveRow{}, err
	}
	sw := &sumWriter{w: pw, h: sha256.New()}
	gz := gzip.NewWriter(sw)
	werr := e.writeBundle(ctx, gz, runID)
	if cerr := gz.Close(); werr == nil {
		werr = cerr
	}
	if err := pw.finish(werr); err != nil {
		return store.ArchiveRow{}, fmt.Errorf("writing the bundle of run %s: %w", runID, err)
	}
	row := store.ArchiveRow{RunID: runID, Project: sum.Project, Number: sum.Number, PipelineFile: sum.PipelineFile, Branch: sum.Branch,
		Tag: sum.Tag, SHA: sum.SHA, Actor: sum.Actor, Event: sum.Event, Status: string(sum.Status), CreatedAt: sum.CreatedAt,
		StartedAt: sum.StartedAt, FinishedAt: sum.FinishedAt, BundleKey: key, BundleDigest: hex.EncodeToString(sw.h.Sum(nil)),
		BundleBytes: sw.n, ArchivedAt: e.now().UnixMilli()}
	unlock := e.writeLock()
	defer unlock()
	return row, store.ArchivePut(ctx, e.Database(), row)
}

// ArchiveRun archives a run now, whatever its age, and returns its index row. The run stays.
func (e *Engine) ArchiveRun(ctx context.Context, runID string) (store.ArchiveRow, error) {
	if !e.knows(schemaHistory) {
		return store.ArchiveRow{}, fmt.Errorf("%w: this database has not been brought to the schema that keeps run history", ErrConflict)
	}
	return e.archiveRun(ctx, runID)
}

func (e *Engine) writeBundle(ctx context.Context, w io.Writer, runID string) error {
	enc := json.NewEncoder(w)
	put := func(kind string, v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return enc.Encode(bundleLine{T: kind, D: raw})
	}
	if err := put("bundle", map[string]any{"version": BundleVersion, "run_id": runID, "archived_at": e.now().UnixMilli()}); err != nil {
		return err
	}
	var project string
	var number int
	if d, err := e.GetRun(runID); err == nil {
		project, number = d.Project, d.Number
		if err := put("run", d); err != nil {
			return err
		}
	} else if errors.Is(err, ErrNotFound) {
		sum, err := e.runSummary(runID)
		if err != nil {
			return err
		}
		project, number = sum.Project, sum.Number
		if err := put("run", sum); err != nil {
			return err
		}
	} else {
		return err
	}
	if evs, err := e.Events(runID); err == nil {
		for _, ev := range evs {
			if err := put("event", ev); err != nil {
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
		if err := put("decision", d); err != nil {
			return err
		}
	}
	tests, err := store.RunTestReports(ctx, e.Database(), runID)
	if err != nil {
		return err
	}
	for _, t := range tests {
		if err := put("test", t); err != nil {
			return err
		}
	}
	audits, err := store.RunAuditEntries(ctx, e.Database(), runID)
	if err != nil {
		return err
	}
	for _, a := range audits {
		if err := put("audit", a); err != nil {
			return err
		}
	}
	lines, size := 0, 0
	errFull := errors.New("full")
	err = store.EachRunLog(ctx, e.Database(), runID, func(l store.BundleLog) error {
		if size += len(l.Text); size > maxBundleLogBytes {
			return errFull
		}
		lines++
		return put("log", l)
	})
	if errors.Is(err, errFull) {
		if err = put("truncated", map[string]any{"lines": lines}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return put("end", map[string]any{"logs": lines})
}

// ---- reading a bundle ----

type bundleReader struct {
	body io.Closer
	gz   *gzip.Reader
	sc   *bufio.Reader
}

func (r *bundleReader) Close() error {
	r.gz.Close()
	return r.body.Close()
}

// openBundle opens the decompressed lines of an archived run's bundle.
func (e *Engine) openBundle(ctx context.Context, row store.ArchiveRow) (*bundleReader, error) {
	blobs, err := e.storeOrErr()
	if err != nil {
		return nil, err
	}
	body, err := blobs.Open(ctx, row.BundleKey, 0, -1)
	if errors.Is(err, blobstore.ErrNotFound) {
		return nil, fmt.Errorf("%w: the bundle of run %s is not in the blob store any more", ErrNotFound, row.RunID)
	}
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(body)
	if err != nil {
		body.Close()
		return nil, fmt.Errorf("reading the bundle of run %s: %w", row.RunID, err)
	}
	return &bundleReader{body: body, gz: gz, sc: bufio.NewReaderSize(gz, 1<<20)}, nil
}

// eachLine calls fn for each line of the bundle until it returns false or the bundle ends.
func (r *bundleReader) eachLine(fn func(kind string, data json.RawMessage) (bool, error)) error {
	for {
		line, err := r.sc.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var bl bundleLine
			if jerr := json.Unmarshal(line, &bl); jerr != nil {
				return fmt.Errorf("a line of the bundle is not understood: %w", jerr)
			}
			if more, ferr := fn(bl.T, bl.D); ferr != nil || !more {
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
	Truncated bool                   `json:"logs_truncated"`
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

// OpenArchivedRun reads an archived run from its bundle.
func (e *Engine) OpenArchivedRun(ctx context.Context, runID string) (*ArchivedRun, error) {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return nil, err
	}
	br, err := e.openBundle(ctx, row)
	if err != nil {
		return nil, err
	}
	defer br.Close()
	out := &ArchivedRun{Index: row, Events: []json.RawMessage{}, Decisions: []json.RawMessage{}, Tests: []json.RawMessage{},
		Audit: []json.RawMessage{}, LogLines: map[string]map[int]int{}}
	err = br.eachLine(func(kind string, d json.RawMessage) (bool, error) {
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
			out.Audit = append(out.Audit, d)
		case "truncated":
			out.Truncated = true
		case "log":
			var l struct {
				Step    string `json:"step"`
				Attempt int    `json:"attempt"`
			}
			if err := json.Unmarshal(d, &l); err != nil {
				return false, err
			}
			if out.LogLines[l.Step] == nil {
				out.LogLines[l.Step] = map[int]int{}
			}
			out.LogLines[l.Step][l.Attempt]++
		}
		return true, nil
	})
	return out, err
}

// ArchivedLogs returns up to limit log lines of one step attempt of an archived run (attempt 0: the last one), after
// the sequence number after, and only those that contain search when it is set (ignoring case), and the attempt.
func (e *Engine) ArchivedLogs(ctx context.Context, runID, step string, attempt, after, limit int, search string) ([]LogLine, int, error) {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 10000 {
		limit = 5000
	}
	br, err := e.openBundle(ctx, row)
	if err != nil {
		return nil, 0, err
	}
	defer br.Close()
	search = strings.ToLower(search)
	byAttempt := map[int][]LogLine{}
	err = br.eachLine(func(kind string, d json.RawMessage) (bool, error) {
		if kind != "log" {
			return true, nil
		}
		var l store.BundleLog
		if err := json.Unmarshal(d, &l); err != nil {
			return false, err
		}
		if l.Step != step || (attempt != 0 && l.Attempt != attempt) || int(l.Seq) <= after {
			return true, nil
		}
		if search != "" && !strings.Contains(strings.ToLower(l.Text), search) {
			return true, nil
		}
		if len(byAttempt[l.Attempt]) < limit {
			byAttempt[l.Attempt] = append(byAttempt[l.Attempt], LogLine{Seq: int(l.Seq), At: l.At, Stream: l.Stream, Text: l.Text})
		}
		return true, nil
	})
	if err != nil {
		return nil, 0, err
	}
	last := 0
	for a := range byAttempt {
		last = max(last, a)
	}
	if attempt == 0 {
		attempt = last
	}
	out := byAttempt[attempt]
	if out == nil {
		out = []LogLine{}
	}
	return out, attempt, nil
}

// CopyBundle writes an archived run's bundle to w: the compressed object as stored when raw, else its NDJSON lines.
// It returns the index row, which has the digest of the compressed object.
func (e *Engine) CopyBundle(ctx context.Context, runID string, raw bool, w func(row store.ArchiveRow) (io.Writer, error)) error {
	row, err := e.ArchiveEntry(ctx, runID)
	if err != nil {
		return err
	}
	out, err := w(row)
	if err != nil {
		return err
	}
	if raw {
		blobs, err := e.storeOrErr()
		if err != nil {
			return err
		}
		body, err := blobs.Open(ctx, row.BundleKey, 0, -1)
		if err != nil {
			return err
		}
		defer body.Close()
		_, err = io.Copy(out, body)
		return err
	}
	br, err := e.openBundle(ctx, row)
	if err != nil {
		return err
	}
	defer br.Close()
	_, err = io.Copy(out, br.gz)
	return err
}

// SearchArchive lists archived runs, newest first.
func (e *Engine) SearchArchive(ctx context.Context, f store.ArchiveFilter) ([]store.ArchiveRow, error) {
	if !e.knows(schemaHistory) {
		return []store.ArchiveRow{}, nil
	}
	return store.ArchiveSearch(ctx, e.Database(), f)
}
