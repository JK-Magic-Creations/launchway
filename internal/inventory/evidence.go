package inventory

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// Emit hands one row to a section.
type Emit func(v any) error

// Section is one file of an evidence pack: a name and what makes its rows. Rows are made as they are written, so a
// pack of a busy Project is never held in memory.
type Section struct {
	Name string
	Rows func(emit Emit) error
}

// Pack is an evidence pack: what an auditor asks of one Project over a period.
type Pack struct {
	Project     string
	From, To    int64
	GeneratedAt int64
	GeneratedBy string
	// Visible says what the caller could see: a pack holds only what its caller may read.
	Visible  string
	Sections []Section
	// AuditVerify checks the audit trail's hash chain when the pack is written; its answer is a file of the pack.
	AuditVerify func() (json.RawMessage, error)
	// MaxRows is the most rows one section writes (default 1,000,000). A section that reaches it stops and the manifest
	// says so: the pack never claims to be whole when it is not.
	MaxRows int
}

// Add makes a section of rows that are already known.
func (p *Pack) Add(name string, rows ...any) {
	p.Sections = append(p.Sections, Section{Name: name, Rows: func(emit Emit) error {
		for _, r := range rows {
			if err := emit(r); err != nil {
				return err
			}
		}
		return nil
	}})
}

var errCap = errors.New("section is at its row limit")

// ManifestFile is one line of the manifest: a file, how many rows it holds, its SHA-256, and whether it stopped at a limit.
type ManifestFile struct {
	Name      string `json:"name"`
	Rows      int    `json:"rows"`
	SHA256    string `json:"sha256"`
	Truncated bool   `json:"truncated"`
}

// Manifest is the last file of a pack. It comes last because what it counts and hashes is only known once the rows
// have been written.
type Manifest struct {
	Project     string         `json:"project"`
	From        int64          `json:"from"`
	To          int64          `json:"to"`
	GeneratedAt int64          `json:"generated_at"`
	GeneratedBy string         `json:"generated_by"`
	Visible     string         `json:"visible,omitempty"`
	Complete    bool           `json:"complete"` // false when any section stopped at a limit or failed
	Files       []ManifestFile `json:"files"`
	Errors      []string       `json:"errors,omitempty"`
}

// run writes every section through put(name) (a writer for one file) and returns the manifest.
func (p *Pack) run(put func(name string) (io.Writer, error), finish func() error) (Manifest, error) {
	m := Manifest{Project: p.Project, From: p.From, To: p.To, GeneratedAt: p.GeneratedAt, GeneratedBy: p.GeneratedBy, Visible: p.Visible, Complete: true}
	limit := p.MaxRows
	if limit <= 0 {
		limit = 1_000_000
	}
	for _, s := range p.Sections {
		w, err := put(s.Name + ".ndjson")
		if err != nil {
			return m, err
		}
		h := sha256.New()
		out := io.MultiWriter(w, h)
		f := ManifestFile{Name: s.Name + ".ndjson"}
		err = s.Rows(func(v any) error {
			if f.Rows >= limit {
				f.Truncated = true
				return errCap
			}
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			if _, err := out.Write(append(b, '\n')); err != nil {
				return err
			}
			f.Rows++
			return nil
		})
		if err != nil && !errors.Is(err, errCap) {
			// A source that fails is said so in the manifest, and the pack says it is not whole.
			m.Errors = append(m.Errors, s.Name+": "+err.Error())
			m.Complete = false
		}
		f.SHA256 = hex.EncodeToString(h.Sum(nil))
		m.Complete = m.Complete && !f.Truncated
		m.Files = append(m.Files, f)
	}
	if p.AuditVerify != nil {
		w, err := put("audit-verify.json")
		if err != nil {
			return m, err
		}
		raw, verr := p.AuditVerify()
		if verr != nil {
			m.Errors, m.Complete = append(m.Errors, "audit-verify: "+verr.Error()), false
			raw, _ = json.Marshal(map[string]string{"error": verr.Error()})
		}
		h := sha256.New()
		b := append(append([]byte(nil), raw...), '\n')
		if _, err := io.MultiWriter(w, h).Write(b); err != nil {
			return m, err
		}
		m.Files = append(m.Files, ManifestFile{Name: "audit-verify.json", Rows: 1, SHA256: hex.EncodeToString(h.Sum(nil))})
	}
	return m, finish()
}

// WriteZip writes the pack as a zip: one NDJSON file per section as the rows are made, then manifest.json.
func (p *Pack) WriteZip(w io.Writer) error {
	zw := zip.NewWriter(w)
	mod := time.UnixMilli(p.GeneratedAt).UTC()
	put := func(name string) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod})
	}
	m, err := p.run(put, func() error { return nil })
	if err != nil {
		return err
	}
	f, err := put("manifest.json")
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return zw.Close()
}

// WriteNDJSON writes the pack as one stream of lines, {"section": ..., "row": ...}, and the manifest as the last line.
func (p *Pack) WriteNDJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	var cur string
	put := func(name string) (io.Writer, error) { cur = name; return &lineWriter{enc: enc, name: &cur}, nil }
	m, err := p.run(put, func() error { return nil })
	if err != nil {
		return err
	}
	return enc.Encode(map[string]any{"section": "manifest", "row": m})
}

// lineWriter turns each line a section writes into {"section", "row"}.
type lineWriter struct {
	enc  *json.Encoder
	name *string
	buf  []byte
}

func (l *lineWriter) Write(b []byte) (int, error) {
	l.buf = append(l.buf, b...)
	for {
		i := -1
		for k, c := range l.buf {
			if c == '\n' {
				i = k
				break
			}
		}
		if i < 0 {
			return len(b), nil
		}
		line := json.RawMessage(append([]byte(nil), l.buf[:i]...))
		l.buf = l.buf[i+1:]
		sec := *l.name
		if n := len(sec); n > len(".ndjson") && sec[n-len(".ndjson"):] == ".ndjson" {
			sec = sec[:n-len(".ndjson")]
		}
		if err := l.enc.Encode(map[string]any{"section": sec, "row": line}); err != nil {
			return 0, err
		}
	}
}

// Filename is the pack's suggested file name.
func (p *Pack) Filename(ext string) string {
	return fmt.Sprintf("evidence-%s-%s-%s.%s", p.Project, time.UnixMilli(p.From).UTC().Format("20060102"), time.UnixMilli(p.To).UTC().Format("20060102"), ext)
}
