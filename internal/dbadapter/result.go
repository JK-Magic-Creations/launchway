package dbadapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Limits. They bound what the helper writes and what any reader accepts.
const (
	MaxResultBytes    = 1 << 20 // a result file: 1 MiB
	MaxSQLBytes       = 8 << 20 // a SQL file: 8 MiB
	MaxChanges        = 10000
	MaxEngineMessages = 200
	MaxMessageBytes   = 4096 // one engine message or the error message
	MaxRevisions      = 1000 // revisions in one list
	MaxFieldBytes     = 4096 // an id, a file name, a target
)

// Validate checks r against the contract. It returns the first problem found.
func (r Result) Validate() error {
	if r.Format != Format {
		return fmt.Errorf("format is %q, want %q", r.Format, Format)
	}
	if !r.Verb.Valid() {
		return fmt.Errorf("unknown verb %q", r.Verb)
	}
	if r.OK && r.Error != nil {
		return errors.New("a result that is ok has an error")
	}
	if !r.OK {
		if r.Error == nil {
			return errors.New("a result that is not ok has no error")
		}
		if !r.Error.Kind.Valid() {
			return fmt.Errorf("unknown error kind %q", r.Error.Kind)
		}
		if err := checkText("error message", r.Error.Message, MaxMessageBytes); err != nil {
			return err
		}
	}
	if pe := r.PreviewError; pe != nil {
		if !pe.Kind.Valid() {
			return fmt.Errorf("unknown preview error kind %q", pe.Kind)
		}
		if err := checkText("preview error message", pe.Message, MaxMessageBytes); err != nil {
			return err
		}
	}
	if err := checkRevisions("revision_before", r.RevisionBefore); err != nil {
		return err
	}
	if err := checkRevisions("revision_after", r.RevisionAfter); err != nil {
		return err
	}
	if err := checkText("target", r.Target, MaxFieldBytes); err != nil {
		return err
	}
	if err := checkText("sql_file", r.SQLFile, MaxFieldBytes); err != nil {
		return err
	}
	if r.SQLSHA256 != "" && !isSHA256(r.SQLSHA256) {
		return errors.New("sql_sha256 is not 64 lower-case hex digits")
	}
	if len(r.Changes) > MaxChanges {
		return fmt.Errorf("%d changes, at most %d", len(r.Changes), MaxChanges)
	}
	for i, c := range r.Changes {
		if c.ID == "" {
			return fmt.Errorf("change %d has no id", i)
		}
		if err := checkText("change id", c.ID, MaxFieldBytes); err != nil {
			return err
		}
		if err := checkText("change file", c.File, MaxFieldBytes); err != nil {
			return err
		}
		if err := checkRevisions("change parents", c.Parents); err != nil {
			return err
		}
		if c.Checksum != "" && !isSHA256(c.Checksum) {
			return fmt.Errorf("change %q: checksum is not 64 lower-case hex digits", c.ID)
		}
		if c.DurationMS < 0 {
			return fmt.Errorf("change %q: negative duration", c.ID)
		}
	}
	if len(r.EngineMessages) > MaxEngineMessages {
		return fmt.Errorf("%d engine messages, at most %d", len(r.EngineMessages), MaxEngineMessages)
	}
	for _, m := range r.EngineMessages {
		if err := checkText("engine message", m, MaxMessageBytes); err != nil {
			return err
		}
	}
	if d := r.Describe; d != nil {
		for _, v := range d.Verbs {
			if !v.Valid() {
				return fmt.Errorf("describe: unknown verb %q", v)
			}
		}
		for _, s := range []string{d.Engine, d.EngineVersion, d.Family} {
			if err := checkText("describe", s, MaxFieldBytes); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkText(what, s string, max int) error {
	if len(s) > max {
		return fmt.Errorf("%s is longer than %d bytes", what, max)
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s is not valid UTF-8", what)
	}
	return nil
}

func checkRevisions(what string, revs []string) error {
	if len(revs) > MaxRevisions {
		return fmt.Errorf("%s has %d entries, at most %d", what, len(revs), MaxRevisions)
	}
	for _, s := range revs {
		if s == "" {
			return fmt.Errorf("%s has an empty entry", what)
		}
		if err := checkText(what, s, MaxFieldBytes); err != nil {
			return err
		}
	}
	return nil
}

func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Marshal validates r and returns its JSON, with the lists that readers expect
// to be arrays written as [] and never null.
func Marshal(r Result) ([]byte, error) {
	if r.RevisionBefore == nil {
		r.RevisionBefore = []string{}
	}
	if r.RevisionAfter == nil {
		r.RevisionAfter = []string{}
	}
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	if r.EngineMessages == nil {
		r.EngineMessages = []string{}
	}
	for i := range r.Changes {
		if r.Changes[i].Parents == nil {
			r.Changes[i].Parents = []string{}
		}
	}
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("dbadapter: refusing to write an invalid result: %w", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // "->" in a message stays readable
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if len(b) > MaxResultBytes {
		return nil, fmt.Errorf("dbadapter: result is %d bytes, at most %d", len(b), MaxResultBytes)
	}
	return b, nil
}

// WriteResult validates r and writes it to path atomically: a reader sees the
// old file or the whole new one, never half of it.
func WriteResult(path string, r Result) error {
	b, err := Marshal(r)
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// WriteSQL writes the preview SQL to path atomically and returns its sha256 as
// lower-case hex. It refuses more than MaxSQLBytes.
func WriteSQL(path string, sql []byte) (string, error) {
	if len(sql) > MaxSQLBytes {
		return "", fmt.Errorf("dbadapter: SQL is %d bytes, at most %d", len(sql), MaxSQLBytes)
	}
	if err := writeAtomic(path, sql); err != nil {
		return "", err
	}
	sum := sha256.Sum256(sql)
	return hex.EncodeToString(sum[:]), nil
}

// VerifySQL reads the SQL file at path (at most MaxSQLBytes) and reports
// whether its sha256 is want.
func VerifySQL(path, want string) error {
	b, err := readCapped(path, MaxSQLBytes)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != want {
		return errors.New("dbadapter: the SQL file does not match its recorded sha256")
	}
	return nil
}

func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".launchway-db-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readCapped reads a regular file of at most max bytes.
func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("dbadapter: %s is not a regular file", filepath.Base(path))
	}
	if st.Size() > max {
		return nil, fmt.Errorf("dbadapter: %s is %d bytes, at most %d", filepath.Base(path), st.Size(), max)
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("dbadapter: %s is larger than %d bytes", filepath.Base(path), max)
	}
	return b, nil
}

// ReadResult reads and validates a result file. It is strict: unknown fields,
// trailing data, a missing format, an unknown kind or verb, and files over the
// limits are all refused.
func ReadResult(path string) (Result, error) {
	b, err := readCapped(path, MaxResultBytes)
	if err != nil {
		return Result{}, err
	}
	return ParseResult(b)
}

// ParseResult is ReadResult for bytes already in memory.
func ParseResult(b []byte) (Result, error) {
	if len(b) > MaxResultBytes {
		return Result{}, fmt.Errorf("dbadapter: result is %d bytes, at most %d", len(b), MaxResultBytes)
	}
	var r Result
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return Result{}, fmt.Errorf("dbadapter: result is not valid: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Result{}, errors.New("dbadapter: result has data after the document")
	}
	if err := r.Validate(); err != nil {
		return Result{}, fmt.Errorf("dbadapter: result is not valid: %w", err)
	}
	return r, nil
}
