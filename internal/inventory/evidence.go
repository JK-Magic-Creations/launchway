package inventory

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// Pack is an evidence pack: what an auditor asks of one Squadron over a period. Each section is a list of JSON values.
type Pack struct {
	Project     string                       `json:"project"`
	From        int64                        `json:"from"`
	To          int64                        `json:"to"`
	GeneratedAt int64                        `json:"generated_at"`
	GeneratedBy string                       `json:"generated_by"`
	Sections    map[string][]json.RawMessage `json:"-"`
	// AuditVerify is the result of checking the audit chain when the pack was made.
	AuditVerify json.RawMessage `json:"audit_verify,omitempty"`
}

// The sections of a pack, in the order they are written.
var sectionOrder = []string{"inventory", "launches", "changes", "approvals", "incidents", "access", "audit"}

// Add puts one value in a section.
func (p *Pack) Add(section string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if p.Sections == nil {
		p.Sections = map[string][]json.RawMessage{}
	}
	p.Sections[section] = append(p.Sections[section], b)
	return nil
}

// manifest lists the files of a pack with the SHA-256 of each, so a copy that was changed is seen.
type manifest struct {
	Pack
	Files []manifestFile `json:"files"`
}

type manifestFile struct {
	Name   string `json:"name"`
	Rows   int    `json:"rows"`
	SHA256 string `json:"sha256"`
}

func (p *Pack) files() ([]manifestFile, map[string][]byte) {
	data := map[string][]byte{}
	var list []manifestFile
	names := append([]string(nil), sectionOrder...)
	for s := range p.Sections {
		known := false
		for _, n := range sectionOrder {
			known = known || n == s
		}
		if !known {
			names = append(names, s)
		}
	}
	sort.Strings(names[len(sectionOrder):])
	for _, s := range names {
		var buf bytes.Buffer
		for _, row := range p.Sections[s] {
			buf.Write(row)
			buf.WriteByte('\n')
		}
		name := s + ".ndjson"
		sum := sha256.Sum256(buf.Bytes())
		data[name] = buf.Bytes()
		list = append(list, manifestFile{Name: name, Rows: len(p.Sections[s]), SHA256: hex.EncodeToString(sum[:])})
	}
	if len(p.AuditVerify) > 0 {
		b := append(append([]byte(nil), p.AuditVerify...), '\n')
		sum := sha256.Sum256(b)
		data["audit-verify.json"] = b
		list = append(list, manifestFile{Name: "audit-verify.json", Rows: 1, SHA256: hex.EncodeToString(sum[:])})
	}
	return list, data
}

// WriteZip writes the pack as a zip: manifest.json (with a hash of every file) and one NDJSON file per section.
func (p *Pack) WriteZip(w io.Writer) error {
	list, data := p.files()
	zw := zip.NewWriter(w)
	mf, _ := json.MarshalIndent(manifest{Pack: *p, Files: list}, "", "  ")
	put := func(name string, b []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.UnixMilli(p.GeneratedAt).UTC()})
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		return err
	}
	if err := put("manifest.json", append(mf, '\n')); err != nil {
		return err
	}
	for _, f := range list {
		if err := put(f.Name, data[f.Name]); err != nil {
			return err
		}
	}
	return zw.Close()
}

// WriteNDJSON writes the pack as one stream of lines: {"section": ..., "row": ...}, the manifest first.
func (p *Pack) WriteNDJSON(w io.Writer) error {
	list, _ := p.files()
	enc := json.NewEncoder(w)
	if err := enc.Encode(map[string]any{"section": "manifest", "row": manifest{Pack: *p, Files: list}}); err != nil {
		return err
	}
	for _, f := range list {
		name := f.Name[:len(f.Name)-len(".ndjson")]
		if f.Name == "audit-verify.json" {
			if err := enc.Encode(map[string]any{"section": "audit_verify", "row": p.AuditVerify}); err != nil {
				return err
			}
			continue
		}
		for _, row := range p.Sections[name] {
			if err := enc.Encode(map[string]any{"section": name, "row": row}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Filename is the pack's suggested file name.
func (p *Pack) Filename(ext string) string {
	return fmt.Sprintf("evidence-%s-%s-%s.%s", p.Project, time.UnixMilli(p.From).UTC().Format("20060102"), time.UnixMilli(p.To).UTC().Format("20060102"), ext)
}
