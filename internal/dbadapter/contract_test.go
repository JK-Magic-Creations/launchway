package dbadapter

import (
	"strings"
	"testing"
)

func TestErrorKindsMapToExitCodes(t *testing.T) {
	want := map[ErrorKind]int{
		ErrLockTimeout:      1,
		ErrFailed:           1,
		ErrChecksumMismatch: 2,
		ErrMultipleHeads:    2,
		ErrUnknownRevision:  2,
		ErrBusy:             2,
		ErrUnsafeRole:       2,
		ErrNotSupported:     3,
	}
	if len(want) != len(ErrorKinds()) {
		t.Fatalf("table has %d kinds, contract has %d", len(want), len(ErrorKinds()))
	}
	for _, k := range ErrorKinds() {
		if !k.Valid() {
			t.Errorf("%s not valid", k)
		}
		if got := k.ExitCode(); got != want[k] {
			t.Errorf("%s: exit %d, want %d", k, got, want[k])
		}
	}
	if ErrorKind("bogus").Valid() || ErrorKind("bogus").ExitCode() != ExitEngineFailed {
		t.Error("an unknown kind must be invalid and map to exit 1")
	}
}

func TestResultExitCode(t *testing.T) {
	if (Result{OK: true}).ExitCode() != 0 {
		t.Error("ok is exit 0")
	}
	if (Result{Error: &Error{Kind: ErrNotSupported}}).ExitCode() != 3 {
		t.Error("not_supported is exit 3")
	}
	if (Result{}).ExitCode() != 1 {
		t.Error("not ok without an error is exit 1")
	}
}

func TestVerbs(t *testing.T) {
	if len(Verbs()) != 8 || !VerbApply.Valid() || Verb("x").Valid() {
		t.Fatal("verb table")
	}
}

func TestScrubHidesSecretsInEveryTextField(t *testing.T) {
	url := "postgresql://app:s3cret@db.example:5432/shop"
	r := sampleResult()
	r.OK = false
	r.Error = &Error{Kind: ErrFailed, Message: "could not connect to " + url}
	r.EngineMessages = []string{"connecting " + url, "password s3cret"}
	r.Changes[0].File = url
	r.Target = url
	r.SQLFile = url
	out := ScrubResult(r, "s3cret", url, "")
	b, err := Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "s3cret") || strings.Contains(string(b), "db.example") {
		t.Fatalf("secret survived: %s", b)
	}
	if !strings.Contains(r.Error.Message, "s3cret") {
		t.Fatal("ScrubResult changed its input")
	}
	// the longer secret is hidden whole even when a shorter one is given first
	if got := Scrub("x"+url+"y", "s3cret", url); got != "x"+Redacted+"y" {
		t.Fatalf("got %q", got)
	}
}

func TestPreviewErrorIsValidatedAndScrubbed(t *testing.T) {
	r := sampleResult()
	r.PreviewError = &Error{Kind: ErrNotSupported, Message: "offline mode needs s3cret"}
	if _, err := Marshal(r); err != nil {
		t.Fatal(err)
	}
	if got := ScrubResult(r, "s3cret").PreviewError.Message; strings.Contains(got, "s3cret") {
		t.Fatalf("preview message not scrubbed: %q", got)
	}
	r.PreviewError.Kind = "bogus"
	if _, err := Marshal(r); err == nil {
		t.Fatal("a preview error of an unknown kind was written")
	}
}

func TestURLSecretsAndFamily(t *testing.T) {
	got := URLSecrets("postgresql+asyncpg://app:s3cret@db.example:5432/shop?sslpassword=k3y&sslmode=require")
	for _, want := range []string{"s3cret", "app:s3cret", "k3y", "postgresql://app:s3cret@db.example:5432/shop?sslpassword=k3y&sslmode=require"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("%q missing from %q", want, got)
		}
	}
	if URLSecrets("") != nil {
		t.Error("empty address has secrets")
	}
	for in, want := range map[string]string{
		"postgresql+asyncpg://h/d": "postgresql", "postgres://h/d": "postgresql", "mysql+pymysql://h/d": "mysql",
		"sqlite:///x.db": "sqlite", "weird://h": "unknown", "no scheme": "",
	} {
		if got := Family(in); got != want {
			t.Errorf("Family(%q) = %q, want %q", in, got, want)
		}
	}
}
